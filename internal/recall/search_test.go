package recall

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"terva.sh/lampi/internal/api"
	"terva.sh/lampi/internal/catalog"
	"terva.sh/lampi/internal/normalize"
	"terva.sh/lampi/internal/protocol"
)

func ingestAs(t *testing.T, s *api.Server, harness, native, remote string) string {
	t.Helper()
	m := protocol.Manifest{CaptureProtocol: protocol.Version, MachineID: "machine-a", Harness: harness, NativeSessionID: native,
		Project:   protocol.Project{GitRemote: remote, GitRoot: root(remote)},
		Artifacts: []protocol.Artifact{{Kind: protocol.KindTranscriptJSONL, RelPath: "s.jsonl", SHA256: strings.Repeat("c", 64), Size: 12}}}
	ack, err := s.Catalog.Ingest(t.Context(), m, time.Now(), []catalog.Decision{{Relation: protocol.RelationHead, Record: true, Head: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ack.SessionUID
}

// root is a synthetic root commit, empty when there is no remote.
func root(remote string) string {
	if remote == "" {
		return ""
	}
	return strings.Repeat("d", 40)
}

func openIndex(t *testing.T, s *api.Server) *Index {
	t.Helper()
	x, err := OpenIndex(filepath.Join(t.TempDir(), IndexFile), NewReader(s.Catalog, s.Normalized))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { x.Close() })
	return x
}

func pass(t *testing.T, x *Index) {
	t.Helper()
	if err := x.Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func search(t *testing.T, x *Index, req SearchRequest) SearchPage {
	t.Helper()
	p, err := x.Search(t.Context(), req)
	if err != nil {
		t.Fatal(req.Query, err)
	}
	return p
}

// Each term is literal text matched without case: FTS5 operators and
// punctuation inside a term are part of it, never syntax.
func TestSearchIsLiteralAndCaseInsensitive(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "literal")
	texts := []string{
		"Then I ran GIT PUSH --force to origin",
		`she said "hello" OR goodbye NEAR(x) col:value * AND`,
		"Ünïcode Straße",
		"nothing to see",
	}
	publish(t, s, uid, events(len(texts), func(i int) string { return texts[i] }))
	x := openIndex(t, s)
	pass(t, x)
	for q, want := range map[string]struct {
		pos  int64
		mark string
	}{
		"git push --force": {0, "git"}, `"push --for"`: {0, "push --for"}, "hello OR goodbye": {1, "hello"}, `said "hello"`: {1, "said"},
		"NEAR(x)": {1, "NEAR(x)"}, "col:value": {1, "col:value"}, `"* AND"`: {1, "* AND"}, "ünïCODE": {2, "ünïCODE"}, "straße": {2, "straße"},
	} {
		p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: q})
		if len(p.Items) != 1 || p.Items[0].Position != want.pos {
			t.Fatalf("%q: %+v", q, p.Items)
		}
		h := p.Items[0]
		if h.MatchLen == 0 || !strings.EqualFold(h.Snippet[h.MatchStart:h.MatchStart+h.MatchLen], want.mark) {
			t.Fatalf("%q snippet %q [%d,%d)", q, h.Snippet, h.MatchStart, h.MatchLen)
		}
		if h.Link != EventLink(uid, h.Generation, h.Position) {
			t.Fatal("link", h.Link)
		}
	}
	for _, q := range []string{"git AND push", "gi*", "NEAR(git push)", `"hello OR goodbye"`} {
		if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: q}); len(p.Items) != 0 {
			t.Fatalf("%q parsed as syntax: %+v", q, p.Items)
		}
	}
	for _, q := range []string{"", "ab", "  ab  ", strings.Repeat("x", QueryMaxBytes+1), "abc\x00", "\xff\xfe\xfd"} {
		if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: q}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("query %q accepted: %v", q, err)
		}
	}
	for _, req := range []SearchRequest{{Query: "abc", Limit: 201}, {Query: "abc", Limit: -1}, {Query: "abc", Harness: "vim"}, {Query: "abc", Project: "p", Unlinked: true}} {
		if _, err := x.Search(t.Context(), req); !errors.Is(err, ErrInvalid) {
			t.Fatalf("request %+v accepted: %v", req, err)
		}
	}
}

func TestSearchShowsOnlyCurrentGenerations(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "generations")
	other := ingest(t, s, "other")
	publish(t, s, uid, events(3, func(int) string { return "alpha-old text" }))
	publish(t, s, other, events(1, func(int) string { return "alpha-old in another session" }))
	x := openIndex(t, s)
	pass(t, x)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "alpha-old"}); len(p.Items) != 4 {
		t.Fatal("before", len(p.Items))
	}
	// A new generation hides the old rows before the index catches up.
	publish(t, s, uid, events(2, func(int) string { return "beta-new text" }))
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "alpha-old"})
	if len(p.Items) != 1 || p.Items[0].SessionUID != other {
		t.Fatal("stale generation searchable", p.Items)
	}
	if cov := x.Coverage(); cov.Ready != 2 || cov.Indexed != 2 {
		t.Fatal("coverage before pass", cov)
	}
	pass(t, x)
	if cov := x.Coverage(); cov.Ready != 2 || cov.Indexed != 2 || cov.Behind != 0 {
		t.Fatal("coverage after pass", cov)
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "beta-new"}); len(p.Items) != 2 {
		t.Fatal("new generation", len(p.Items))
	}
	var rows int
	if err := x.db.QueryRow(`SELECT COUNT(*) FROM docs WHERE session_uid=?`, uid).Scan(&rows); err != nil || rows != 2 {
		t.Fatal("old rows kept", rows, err)
	}
	// Pending: hidden at once, and its rows are kept for the next generation.
	if _, err := s.Catalog.EnqueueNormalize(t.Context(), uid, time.Now()); err != nil {
		t.Fatal(err)
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "beta-new"}); len(p.Items) != 0 {
		t.Fatal("pending session searchable")
	}
	// Failed: hidden, then removed by a pass. The worker clears the job
	// row after recording the failure.
	gen, _, _, _ := s.Catalog.NormalizeVersion(t.Context(), uid)
	if err := s.StoreEvents(t.Context(), uid, nil, errors.New("synthetic")); err != nil {
		t.Fatal(err)
	}
	if err := s.Catalog.DeleteNormalizeJob(t.Context(), uid, gen); err != nil {
		t.Fatal(err)
	}
	pass(t, x)
	if err := x.db.QueryRow(`SELECT COUNT(*) FROM docs WHERE session_uid=?`, uid).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("failed session rows kept", rows, err)
	}
	// Purge removes rows directly, and a pass cleans up a vanished session.
	path := filepath.Join(t.TempDir(), IndexFile)
	y, err := OpenIndex(path, NewReader(s.Catalog, s.Normalized))
	if err != nil {
		t.Fatal(err)
	}
	pass(t, y)
	y.Close()
	if err := RemoveFromIndex(t.Context(), path, other); err != nil {
		t.Fatal(err)
	}
	y, _ = OpenIndex(path, NewReader(s.Catalog, s.Normalized))
	defer y.Close()
	if p := search(t, y, SearchRequest{Scope: catalog.AllBays(), Query: "alpha-old"}); len(p.Items) != 0 {
		t.Fatal("purged session searchable")
	}
	if err := RemoveFromIndex(t.Context(), filepath.Join(t.TempDir(), "absent.db"), other); err != nil {
		t.Fatal("no index to purge", err)
	}
	plan, _, _ := s.PlanPurge(t.Context(), other)
	if err := s.Purge(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	pass(t, x)
	if err := x.db.QueryRow(`SELECT COUNT(*) FROM indexed`).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("vanished session still indexed", rows, err)
	}
}

func TestIndexRecoversFromPartialWritesAndBadFiles(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "partial")
	publish(t, s, uid, events(5, func(i int) string { return fmt.Sprint("recover me ", i) }))
	x := openIndex(t, s)
	// An attempt stopped part way writes nothing: a session is written
	// in one transaction.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := x.Pass(ctx); err == nil {
		t.Fatal("a stopped pass reported no error")
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "recover me"}); len(p.Items) != 0 {
		t.Fatal("rows of a stopped pass visible")
	}
	pass(t, x)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "recover me"}); len(p.Items) != 5 {
		t.Fatal("after recovery", len(p.Items))
	}
	// A ready session whose file is gone is reported and not retried.
	broken := ingest(t, s, "broken")
	publish(t, s, broken, events(1, func(int) string { return "x" }))
	if err := removeFile(s, broken); err != nil {
		t.Fatal(err)
	}
	pass(t, x)
	if cov := x.Coverage(); cov.Failed != 1 || cov.Indexed != 1 || cov.Ready != 2 {
		t.Fatal("failed coverage", cov)
	}
	pass(t, x)
	if cov := x.Coverage(); cov.Failed != 1 || cov.Behind != 0 {
		t.Fatal("failure retried", cov)
	}
	publish(t, s, broken, events(1, func(int) string { return "fixed now" }))
	pass(t, x)
	if cov := x.Coverage(); cov.Failed != 0 || cov.Indexed != 2 {
		t.Fatal("new generation after failure", cov)
	}
}

func TestIndexRebuildsUnknownVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), IndexFile)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE junk(x); PRAGMA user_version=99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s := lake(t)
	x, err := OpenIndex(path, NewReader(s.Catalog, s.Normalized))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var v int
	if err := x.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != indexVersion {
		t.Fatal("version", v, err)
	}
}

// A version 4 file has no tool usage columns. It is rebuilt, not
// migrated, so every row is written once with them (TKT-01M61MZMT).
func TestIndexRebuildsVersion4(t *testing.T) {
	path := filepath.Join(t.TempDir(), IndexFile)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE docs (id INTEGER PRIMARY KEY, session_uid TEXT NOT NULL, pos INTEGER NOT NULL, sig INTEGER NOT NULL, content TEXT);
		INSERT INTO docs(session_uid,pos,sig,content) VALUES('old',0,0,'old row');
		PRAGMA user_version=4`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s := lake(t)
	x, err := OpenIndex(path, NewReader(s.Catalog, s.Normalized))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var rows int
	if err := x.db.QueryRow(`SELECT COUNT(*) FROM docs WHERE content_bytes IS NULL AND call_id IS NULL AND model_id IS NULL AND input_tokens IS NULL`).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("version 4 file kept", rows, err)
	}
}

func TestSearchFiltersAndPaging(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "codex", "a", "git@example.com:org/one.git")
	b := ingestAs(t, s, "claude", "b", "")
	stamp := func(evs []normalize.Event, at func(i int) string) []normalize.Event {
		for i := range evs {
			evs[i].RecordedAt = at(i)
		}
		return evs
	}
	publish(t, s, a, stamp(events(120, func(i int) string { return fmt.Sprint("needle a ", i) }), func(i int) string {
		return time.Date(2026, 9, 1, 0, 0, i, 0, time.UTC).Format(time.RFC3339)
	}))
	publish(t, s, b, stamp(events(30, func(i int) string { return fmt.Sprint("needle b ", i) }), func(i int) string {
		if i%2 == 0 {
			return ""
		}
		return time.Date(2026, 9, 2, 0, 0, i, 0, time.UTC).Format(time.RFC3339)
	}))
	x := openIndex(t, s)
	pass(t, x)
	project := protocol.ProjectLinkID("git@example.com:org/one.git", root("x"))
	count := func(req SearchRequest) int {
		n := 0
		seen := map[string]bool{}
		for {
			p := search(t, x, req)
			for _, h := range p.Items {
				key := fmt.Sprint(h.SessionUID, h.Position)
				if seen[key] {
					t.Fatal("duplicate hit across pages", key)
				}
				seen[key] = true
				n++
			}
			if p.NextCursor == "" {
				return n
			}
			req.Cursor = p.NextCursor
		}
	}
	since := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 9, 1, 0, 1, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		req  SearchRequest
		want int
	}{
		"all":        {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 7}, 150},
		"harness":    {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Harness: "claude"}, 30},
		"project":    {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Project: project}, 120},
		"unlinked":   {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Unlinked: true}, 30},
		"since":      {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Since: &since}, 15},
		"until":      {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Until: &until}, 60},
		"no project": {SearchRequest{Scope: catalog.AllBays(), Query: "needle", Project: "missing"}, 0},
	} {
		if got := count(c.req); got != c.want {
			t.Errorf("%s: %d hits, want %d", name, got, c.want)
		}
	}
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 5})
	if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 5, Harness: "codex", Cursor: p.NextCursor}); !errors.Is(err, ErrInvalid) {
		t.Fatal("cursor reused with other filters", err)
	}
	if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 5, Cursor: p.NextCursor + "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("tampered cursor", err)
	}
	backwards := until.Add(-time.Hour)
	if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle", Since: &until, Until: &backwards}); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty range accepted", err)
	}
	if plan := queryPlan(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 5}); strings.Contains(plan, "TEMP B-TREE") {
		t.Fatal("search sorts in a temp b-tree:", plan)
	}
}

// queryPlan explains the query Search would run for req.
func queryPlan(t *testing.T, x *Index, req SearchRequest) string {
	t.Helper()
	if req.Limit == 0 {
		req.Limit = SearchDefaultLimit
	}
	q, args := searchSQL(req, 0)
	rows, err := x.db.Query("EXPLAIN QUERY PLAN "+q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "; "
	}
	return plan
}

func TestRunNotifiesAndStops(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "run")
	x := openIndex(t, s)
	x.Interval = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { x.Run(ctx); close(done) }()
	x.waitPasses(1)
	publish(t, s, uid, events(1, func(int) string { return "arrives later" }))
	x.Notify(uid)
	x.waitPasses(2)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "arrives"}); len(p.Items) != 1 {
		t.Fatal("notify did not index")
	}
	cancel()
	<-done
}

func TestSnippetOffsets(t *testing.T) {
	long := strings.Repeat("ab\n", 200) + "Ünïcode MATCH" + strings.Repeat("\tz", 200)
	s, at, n := snippet(long, "ünïcode match")
	if !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "…") || s[at:at+n] != "Ünïcode MATCH" || strings.ContainsAny(s, "\n\t") {
		t.Fatalf("%q %d %d", s, at, n)
	}
	if s, _, n := snippet("short", "absent"); s != "short" || n != 0 {
		t.Fatal("unplaced", s, n)
	}
}

func removeFile(s *api.Server, uid string) error {
	return os.Remove(filepath.Join(s.Normalized, uid+normalize.EventsExt))
}

func TestStructuredFilters(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "codex", "a", "git@example.com:org/one.git")
	b := ingestAs(t, s, "claude", "b", "")
	str := func(v string) *string { return &v }
	yes, no := true, false
	build := func(prefix string) []normalize.Event {
		evs := events(40, func(i int) string { return fmt.Sprint(prefix, " event ", i) })
		for i := range evs {
			switch i % 4 {
			case 1:
				evs[i].Actor, evs[i].EventType = normalize.ActorAssistant, normalize.EventToolCall
				evs[i].Tool = normalize.Tool{Name: str("Bash")}
				evs[i].RawType = "function_call"
			case 2:
				evs[i].Actor, evs[i].EventType = normalize.ActorTool, normalize.EventToolResult
				evs[i].Tool = normalize.Tool{Name: str("Bash"), IsError: map[bool]*bool{true: &yes, false: &no}[i%8 == 2]}
			case 3:
				evs[i].Actor, evs[i].EventType, evs[i].ContentText = normalize.ActorHarness, normalize.EventUsage, nil
			}
		}
		return evs
	}
	publish(t, s, a, build("alpha git push"))
	publish(t, s, b, build("beta"))
	x := openIndex(t, s)
	pass(t, x)
	yesErr := true
	project := protocol.ProjectLinkID("git@example.com:org/one.git", root("x"))
	count := func(req SearchRequest) int {
		t.Helper()
		n := 0
		for {
			p := search(t, x, req)
			n += len(p.Items)
			if p.NextCursor == "" {
				return n
			}
			req.Cursor = p.NextCursor
		}
	}
	for name, c := range map[string]struct {
		req  SearchRequest
		want int
	}{
		"type only":           {SearchRequest{Scope: catalog.AllBays(), EventType: "tool_call", Limit: 3}, 20},
		"usage has no text":   {SearchRequest{Scope: catalog.AllBays(), EventType: "usage"}, 20},
		"actor":               {SearchRequest{Scope: catalog.AllBays(), Actor: "user"}, 20},
		"tool":                {SearchRequest{Scope: catalog.AllBays(), ToolName: "Bash"}, 40},
		"tool is exact":       {SearchRequest{Scope: catalog.AllBays(), ToolName: "bash"}, 0},
		"errors":              {SearchRequest{Scope: catalog.AllBays(), ToolError: &yesErr}, 10},
		"errors in project":   {SearchRequest{Scope: catalog.AllBays(), ToolError: &yesErr, Project: project}, 5},
		"raw type":            {SearchRequest{Scope: catalog.AllBays(), RawType: "function_call", Harness: "claude"}, 10},
		"text and type":       {SearchRequest{Scope: catalog.AllBays(), Query: "git push", EventType: "tool_call"}, 10},
		"text, type, project": {SearchRequest{Scope: catalog.AllBays(), Query: "event", ToolError: &yesErr, Unlinked: true}, 5},
		"combined none":       {SearchRequest{Scope: catalog.AllBays(), Query: "beta", Project: project}, 0},
	} {
		if got := count(c.req); got != c.want {
			t.Errorf("%s: %d hits, want %d", name, got, c.want)
		}
	}
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), EventType: "tool_call", Limit: 1})
	if h := p.Items[0]; h.MatchLen != 0 || !strings.Contains(h.Snippet, "event") || h.ToolName == nil || *h.ToolName != "Bash" {
		t.Fatalf("structured hit %+v", h)
	}
	for _, req := range []SearchRequest{
		{}, {Harness: "codex"}, {Project: project}, {EventType: "nonsense"}, {Actor: "robot"},
		{ToolName: strings.Repeat("x", 257)}, {RawType: "\xff\xfe"}, {Query: "ab", EventType: "message"},
	} {
		if _, err := x.Search(t.Context(), req); !errors.Is(err, ErrInvalid) {
			t.Errorf("accepted %+v: %v", req, err)
		}
	}
	for _, req := range []SearchRequest{{EventType: "tool_call"}, {ToolName: "Bash"}, {ToolError: &yesErr}, {Query: "needle", ToolName: "Bash"}} {
		if plan := queryPlan(t, x, req); strings.Contains(plan, "TEMP B-TREE") || strings.Contains(plan, "SCAN d") && !strings.Contains(plan, "USING") {
			t.Errorf("%+v plan: %s", req, plan)
		}
	}
}

// A bay whose hits are older than many hits elsewhere still fills the
// first page: scope is applied before the page limit, not after it
// (TKT-01M8M9VMNDZ5N8N8S0MF7QFZC7).
func TestScopedSearchFindsAMinorityBay(t *testing.T) {
	s := lake(t)
	ctx := t.Context()
	minor := ingestAs(t, s, "claude", "minor", "")
	other := ingestAs(t, s, "claude", "other", "")
	bay, err := s.Catalog.CreateBay(ctx, "minor", "admin", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Catalog.AddToBay(ctx, catalog.Membership{SessionUID: minor, Bay: "minor", Actor: "admin", Via: catalog.ViaCLI}, time.Now()); err != nil {
		t.Fatal(err)
	}
	x := openIndex(t, s)
	publish(t, s, minor, events(3, func(i int) string { return fmt.Sprint("review minor ", i) }))
	pass(t, x)
	// Indexed after, so every one of these is newer than the bay's hits.
	publish(t, s, other, events(300, func(i int) string { return fmt.Sprint("review other ", i) }))
	pass(t, x)

	for name, scope := range map[string]catalog.Scope{
		"bay":      catalog.InBays([]string{bay.ID}),
		"selected": catalog.AllBays().SelectBays([]string{bay.ID}),
		"named":    catalog.AllBays().OnlySessions([]string{minor}),
	} {
		for _, req := range []SearchRequest{
			{Scope: scope, Query: "review", Limit: 2},
			{Scope: scope, EventType: normalize.EventMessage, Limit: 2},
		} {
			var got []Hit
			for page := 0; ; page++ {
				p := search(t, x, req)
				if len(p.Items) == 0 && p.NextCursor != "" {
					t.Fatalf("%s: page %d is empty but continues", name, page)
				}
				got = append(got, p.Items...)
				if page == 0 {
					if len(p.Items) != 2 {
						t.Fatalf("%s: first page has %d hits, want 2", name, len(p.Items))
					}
					if c := p.Coverage; c.Ready != 1 || c.Indexed != 1 {
						t.Fatalf("%s: coverage %+v, want the one session the scope reads", name, c)
					}
				}
				if p.NextCursor == "" {
					break
				}
				req.Cursor = p.NextCursor
			}
			if len(got) != 3 {
				t.Fatalf("%s: %d hits across pages, want 3", name, len(got))
			}
			for _, h := range got {
				if h.SessionUID != minor {
					t.Fatalf("%s: hit outside scope: %+v", name, h)
				}
			}
		}
		yes := true
		for _, req := range []SearchRequest{
			{Query: "review"}, {EventType: normalize.EventMessage}, {Actor: normalize.ActorUser},
			{ToolName: "Bash"}, {ToolError: &yes}, {RawType: "function_call"},
		} {
			req.Scope, req.Limit = scope, 5
			if plan := queryPlan(t, x, x.mustNarrow(t, req)); strings.Contains(plan, "TEMP B-TREE") {
				t.Fatalf("%s: scoped search %+v sorts in a temp b-tree: %s", name, req, plan)
			}
		}
		p, nav, err := x.SearchNumbered(ctx, SearchRequest{Scope: scope, Query: "review", Limit: 2})
		if err != nil || len(p.Items) != 2 || len(nav.Cursors) != 2 {
			t.Fatalf("%s: numbered search: %d hits, %d pages, %v", name, len(p.Items), len(nav.Cursors), err)
		}
	}
	if p := search(t, x, SearchRequest{Scope: catalog.Scope{}, Query: "review"}); len(p.Items) != 0 || p.NextCursor != "" || p.Coverage.Ready != 0 {
		t.Fatalf("the zero scope reads something: %+v", p)
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "review"}); p.Coverage.Ready != 2 {
		t.Fatalf("whole-lake coverage: %+v", p.Coverage)
	}
}

func (x *Index) mustNarrow(t *testing.T, req SearchRequest) SearchRequest {
	t.Helper()
	if err := x.narrow(t.Context(), &req); err != nil {
		t.Fatal(err)
	}
	return req
}
