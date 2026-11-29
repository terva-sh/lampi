package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"terva.sh/lampi/internal/config"
	"terva.sh/lampi/internal/recall"
	"terva.sh/lampi/internal/upload"
	"terva.sh/lampi/internal/web"
)

const queryUsage = `terva-lampi query events — read normalized events from a lake with a read token

usage:
  terva-lampi query recommend-bays --policy FILE [--json] [--server URL]
  terva-lampi query bays|projects|sessions [metadata filters] [--limit N --cursor C]
  terva-lampi query session SESSION_UID
                           (terva-lampi query sessions --help lists metadata flags)
  terva-lampi query events [--lake NAME | --server URL] [--token-file FILE]
                           [event filters] [--fields PATH,... | --count-by PATH]
                           [--out FILE]
  terva-lampi query tools  [--lake NAME | --server URL] [--token-file FILE]
                           [tool filters] [--by tool|origin] [--split harness|model]
                           [--bucket hour|day] [--largest N] [--context] [--out FILE]
                           (terva-lampi query tools --help lists them)
  terva-lampi query diagnose [SESSION_UID | --since T --limit N]
                           [--lake NAME | --server URL] [--token-file FILE] [--out FILE]
                           (terva-lampi query diagnose --help says more)

Reads the events a lake's event stream (/api/read/v1/events) selects,
and writes them as JSONL: whole events, the --fields paths, or with
--count-by one {"value":V,"count":N} line per value. The
filters and --fields are export's, with the same names and values, and
select the same events (terva-lampi export --help lists them). At least
one filter is required; --fields alone selects everything.

The read token is one an admin minted on the lake's Read tokens page
with the events:read permission. It is read from --token-file, or from
the file LAMPI_READ_TOKEN_FILE names. There is no default path. The
file must be mode 0600 or tighter: a file that group or others can
reach is refused. The token is never printed.

--bays ID,NAME focuses on any selected bay (at most 20 IDs, names or aliases),
intersected with token scope and other filters. Shared sessions count once.

The lake is --server, or the server of the config.json lake --lake
names, or the only lake config.json lists.

FILE defaults to stdout. --out is written with mode 0600, and only once
the stream is complete: a stream the lake or the network cut short
leaves no file. On stdout, a short stream writes what arrived and exits
nonzero.

Every tool call, with its harness, session and input:
  terva-lampi query events --token-file read-token \
    --event-type tool_call --fields harness,session_id,tool.name,content_text
`

// queryClient has no overall timeout: a stream over a large lake runs
// as long as it has events to send. Connecting and the first byte of
// the answer are bounded, and streamEvents bounds silence after that.
// It follows no redirect: CheckToken vetted the server, not wherever it
// points, and a redirect would carry the token there (review 1686).
var queryClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// queryIdle is the longest silence streamEvents waits through. The lake
// sends at least a blank line every web.ReadEventsKeepalive.
var queryIdle = 2 * time.Minute

func runQuery(env Env, args []string) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(env.stdout(), queryUsage)
		return nil
	}
	switch args[0] {
	case "recommend-bays":
		return runBayDoctor(env, args[1:], true)
	case "bays", "projects", "sessions", "session":
		return runQueryMetadata(env, args[0], args[1:])
	case "tools":
		return runQueryTools(env, args[1:])
	case "diagnose":
		return runQueryDiagnose(env, args[1:])
	}
	if args[0] != "events" {
		fmt.Fprint(env.stdout(), queryUsage)
		return fmt.Errorf("unknown query %q", args[0])
	}
	var lake, server, tokenFile, outPath, bays string
	var ef eventFlags
	rest, err := parseFlags(env, args[1:], queryUsage, func(fs *flag.FlagSet) {
		fs.StringVar(&lake, "lake", "", "the config.json lake to read")
		fs.StringVar(&server, "server", "", "the lake URL")
		fs.StringVar(&tokenFile, "token-file", "", "file holding the read token (or LAMPI_READ_TOKEN_FILE)")
		fs.StringVar(&outPath, "out", "", "JSONL path (default: stdout)")
		fs.StringVar(&bays, "bays", "", "any selected bay IDs, names or aliases, comma-separated")
		ef.register(fs)
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		fmt.Fprint(env.stdout(), queryUsage)
		return fmt.Errorf("unexpected argument %q", rest[0])
	}
	filter, _, err := ef.parse()
	if err != nil {
		return err
	}
	if _, err := ef.counter(); err != nil {
		return err
	}
	if filter.IsZero() {
		return errors.New("query events needs at least one event filter; --fields alone selects every event")
	}
	server, token, err := queryTarget(env, lake, server, tokenFile)
	if err != nil {
		return err
	}

	q := ef.query()
	if bays != "" {
		q.Set("bays", bays)
	}
	if outPath == "" || outPath == "-" {
		_, err := streamEvents(env, server, token, q, env.stdout())
		return err
	}
	// The file appears only when the stream is complete, so a short one
	// never passes for the whole answer.
	tmp, err := os.CreateTemp(filepath.Dir(outPath), "."+filepath.Base(outPath)+".partial-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = streamEvents(env, server, token, q, tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), outPath)
}

// queryTarget resolves the lake to read and the read token to send it.
func queryTarget(env Env, lake, server, tokenFile string) (string, string, error) {
	if lake != "" && server != "" {
		return "", "", errors.New("--lake and --server both name the lake; pass one")
	}
	var err error
	if server == "" {
		if server, err = queryServer(env, lake); err != nil {
			return "", "", err
		}
	}
	if tokenFile == "" {
		tokenFile = env.getenv("LAMPI_READ_TOKEN_FILE")
	}
	if tokenFile == "" {
		return "", "", errors.New("no read token: pass --token-file, or set LAMPI_READ_TOKEN_FILE")
	}
	token, err := readReadToken(tokenFile)
	if err != nil {
		return "", "", err
	}
	if err := upload.CheckToken(server, token); err != nil {
		return "", "", fmt.Errorf("refusing to send the read token over plain http to %s; use an https URL, or http only to a loopback address", server)
	}
	return server, token, nil
}

// queryServer is the server of the named config.json lake, or of the
// only one when no name is given.
func queryServer(env Env, name string) (string, error) {
	file, err := config.LoadFile(env.getenv)
	if err != nil {
		return "", err
	}
	lakes, err := config.ResolveLakes(file, env.getenv, config.LakeFlags{Lake: name})
	if err != nil {
		return "", err
	}
	var withServer []config.Lake
	for _, l := range lakes {
		if l.Server.Value != "" {
			withServer = append(withServer, l)
		}
	}
	switch len(withServer) {
	case 1:
		return withServer[0].Server.Value, nil
	case 0:
		return "", errors.New("no lake to read: pass --server, or --lake with a lake config.json lists")
	default:
		var names []string
		for _, l := range withServer {
			names = append(names, l.Name)
		}
		return "", fmt.Errorf("config.json lists several lakes (%s); pass --lake or --server", strings.Join(names, ", "))
	}
}

// readTokenFileMax caps a read token file. A token is 48 bytes.
const readTokenFileMax = 4096

// readReadToken reads a read token from path. Its value never appears
// in an error. Outside Windows it refuses a file that group or others
// can read or write, as webconfig does for the OIDC client secret: the
// token reads every session in its scope.
func readReadToken(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read token: %w", err)
	}
	defer f.Close()
	// Stat the open file, so the mode checked is the mode of the bytes read.
	st, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("read token: %w", err)
	}
	if perm := st.Mode().Perm(); runtime.GOOS != "windows" && perm&0o077 != 0 {
		return "", fmt.Errorf("read token: %s has mode %04o, so other users can reach it; run chmod 600 %s", path, perm, path)
	}
	b, err := io.ReadAll(io.LimitReader(f, readTokenFileMax+1))
	if err != nil {
		return "", fmt.Errorf("read token: %w", err)
	}
	if len(b) > readTokenFileMax {
		return "", fmt.Errorf("read token: %s is larger than %d bytes", path, readTokenFileMax)
	}
	token := strings.TrimSpace(string(b))
	if !strings.HasPrefix(token, web.ReadTokenPrefix) || strings.ContainsAny(token, " \t\r\n") {
		return "", fmt.Errorf("read token: %s does not hold a read token (one starts with %s)", path, web.ReadTokenPrefix)
	}
	return token, nil
}

// query is the stream's query for the flags given, holding each value
// as typed, so the lake reads a date-only --until as export does.
func (e *eventFlags) query() url.Values {
	q := url.Values{}
	for k, v := range map[string]string{
		"harness": e.harness, "project": e.project, "event_type": e.eventType, "actor": e.actor, "tool": e.tool,
		"tool_error": e.toolError, "raw_type": e.rawType, "since": e.since, "until": e.until, "fields": e.fields, "count_by": e.countBy,
	} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q
}

// streamEvents copies the event stream to out without its end line, and
// fails unless the stream ended with one saying it is complete.
func streamEvents(env Env, server, token string, q url.Values, out io.Writer) (web.ReadEventsEnd, error) {
	var end web.ReadEventsEnd
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/api/read/v1/events?"+q.Encode(), nil)
	if err != nil {
		return end, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := queryClient.Do(req)
	if err != nil {
		return end, fmt.Errorf("query: lake unreachable: %w", err)
	}
	defer resp.Body.Close()
	// A silence longer than queryIdle cancels the request, which ends
	// any read of the body, an error's included (review 1688), with an
	// error.
	idle := time.AfterFunc(queryIdle, cancel)
	defer idle.Stop()
	body := idleReader{resp.Body, idle}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return end, fmt.Errorf("query: lake answered %d, a redirect to %s; pass that URL as --server if it is the lake", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp.StatusCode != http.StatusOK {
		var refusal struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&refusal)
		return end, fmt.Errorf("query: lake answered %d %s%s", resp.StatusCode, refusal.Error, queryHint(resp.StatusCode, refusal.Error))
	}
	br := bufio.NewReaderSize(body, 64<<10)
	bw := bufio.NewWriterSize(out, 64<<10)
	var rows int64
	ended := false
	endPrefix := []byte(`{"` + web.ReadEventsEndKey + `":`)
	for {
		line, rerr := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) == 0 {
			// A keepalive, or the empty tail of the body.
			line = nil
		}
		if len(line) > 0 {
			if ended {
				return end, errors.New("query: the lake sent events after the end of the stream")
			}
			if bytes.HasPrefix(line, endPrefix) {
				var m map[string]web.ReadEventsEnd
				if err := json.Unmarshal(line, &m); err != nil {
					return end, fmt.Errorf("query: unreadable end of stream: %w", err)
				}
				end, ended = m[web.ReadEventsEndKey], true
			} else {
				if _, err := bw.Write(line); err != nil {
					return end, err
				}
				rows++
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			bw.Flush()
			if ctx.Err() != nil {
				return end, fmt.Errorf("query: the lake sent nothing for %s, after %d events", queryIdle, rows)
			}
			return end, fmt.Errorf("query: the stream stopped after %d events: %w", rows, rerr)
		}
	}
	if err := bw.Flush(); err != nil {
		return end, err
	}
	switch {
	case !ended:
		return end, fmt.Errorf("query: the stream ended early, after %d events, with no end line", rows)
	case end.Error == "too_many_values":
		return end, fmt.Errorf("query: more than %d distinct values, or %d MiB of them, to count; narrow the filters or count by another path", recall.CountMaxValues, recall.CountMaxBytes>>20)
	case !end.Complete:
		return end, fmt.Errorf("query: the lake stopped partway (%s), after %d events", end.Error, rows)
	case end.Rows != rows:
		return end, fmt.Errorf("query: the lake sent %d events but counted %d", rows, end.Rows)
	}
	fmt.Fprintf(env.stderr(), "terva-lampi: %d events from %d sessions\n", end.Rows, end.Sessions)
	if end.Oversized > 0 {
		fmt.Fprintf(env.stderr(), "terva-lampi: %d events were over 16 MiB and could not be checked against the filters; the result may be missing some\n", end.Oversized)
	}
	if end.Skipped > 0 {
		fmt.Fprintf(env.stderr(), "terva-lampi: %d sessions changed while being read and were left out; run again to include them\n", end.Skipped)
	}
	return end, nil
}

// queryHint says what to do about the lake's refusals a user can fix.
func queryHint(status int, code string) string {
	switch {
	case status == http.StatusUnauthorized:
		return ": the token is unknown, expired or revoked; ask an admin for a new one"
	case status == http.StatusNotFound:
		return ": the token lacks events:read, or the lake is older than the event stream"
	case code == "invalid_request":
		return ": the lake refused a filter value"
	}
	return ""
}

// idleReader restarts its timer whenever a read returns bytes.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
}

func (i idleReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	if n > 0 {
		i.timer.Reset(queryIdle)
	}
	return n, err
}
