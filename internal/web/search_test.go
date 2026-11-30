package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"terva.sh/lampi/internal/normalize"
	"terva.sh/lampi/internal/recall"
	"terva.sh/lampi/internal/webconfig"
)

func TestSearchAPIIsGuardedValidatedAndCurrent(t *testing.T) {
	lake, idp, h, _ := fixture(t)
	uid := seedSession(t, lake.Catalog, "searchable")
	cookie, _ := signIn(t, idp, h)
	publishEvents(t, lake, uid, 12, func(i int) string {
		if i == 7 {
			return `ran <script>alert(1)</script> git push --force now`
		}
		return fmt.Sprint("ordinary ", i)
	})
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := "/api/web/v1/search?q=" + url.QueryEscape("GIT PUSH --force")
	if get(h, path, nil).Code != 401 {
		t.Fatal("unguarded search")
	}
	r := httptest.NewRequest("GET", "https://lake.example"+path, nil)
	r.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("device token authorizes search", w.Code)
	}
	w = get(h, path, cookie)
	var page recall.SearchPage
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 {
		t.Fatal("search", w.Code, w.Body.String())
	}
	hit := page.Items[0]
	if hit.Position != 7 || hit.NativeID != "searchable" || hit.SessionUID != uid || !strings.Contains(hit.Link, "at=7") || page.Coverage.Indexed != 1 {
		// A viewer is told coverage of the sessions it reads, not the lake.
		t.Fatalf("hit %+v coverage %+v", hit, page.Coverage)
	}
	for _, bad := range []string{"", "?q=", "?q=ab", "?q=abc&since=yesterday", "?q=abc&since=2026-09-03&until=2026-09-02", "?q=abc&x=1", "?q=abc&limit=201", "?q=abc&q=def", "?q=abc&unlinked=maybe", "?q=abc&cursor=nope", "?q=abc&harness=vim"} {
		if w := get(h, "/api/web/v1/search"+bad, cookie); w.Code != 400 {
			t.Fatal("accepted", bad, w.Code)
		}
	}
	// Date-only until covers the whole day; the fixture events are
	// recorded 2026-09-26.
	for q, want := range map[string]int{"&until=2026-09-26": 1, "&until=2026-09-25": 0, "&since=2026-09-26": 1, "&since=2026-09-27T00:00:00Z": 0} {
		w := get(h, "/api/web/v1/search?q=push"+q, cookie)
		var p recall.SearchPage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Items) != want {
			t.Fatal("date filter", q, w.Code, len(p.Items))
		}
	}
	// A newer generation hides the old hit before the index catches up.
	publishEvents(t, lake, uid, 1, func(int) string { return "replaced" })
	w = get(h, path, cookie)
	if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 0 {
		t.Fatal("stale hit served", w.Body.String())
	}
}

func TestSearchPageMarksMatchesAndEscapes(t *testing.T) {
	lake, idp, h, _ := fixture(t)
	uid := seedSession(t, lake.Catalog, `<b>native</b>`)
	cookie, _ := signIn(t, idp, h)
	publishEvents(t, lake, uid, 3, func(i int) string {
		return fmt.Sprintf(`line %d: <img src=x onerror=alert(1)> needle "quoted" end`, i)
	})
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := get(h, "/search", cookie)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `role="search"`) || strings.Contains(w.Body.String(), `class="hits"`) || strings.Contains(w.Body.String(), "Searching ") {
		t.Fatal("empty form", w.Code)
	}
	w = get(h, "/search?q="+url.QueryEscape(`needle "quoted"`)+"&harness=&project=&since=&until=", cookie)
	body := w.Body.String()
	// Two terms: the snippet marks the first one found, and the quotes
	// around the other are escaped text.
	if w.Code != 200 || strings.Count(body, `<li class="hit">`) != 3 || !strings.Contains(body, "<mark>needle</mark> &#34;quoted&#34;") {
		t.Fatal("results", w.Code, body)
	}
	if strings.Contains(body, "<img") || strings.Contains(body, "<b>native") || !strings.Contains(body, "&lt;b&gt;native&lt;/b&gt;") {
		t.Fatal("unescaped content")
	}
	if !strings.Contains(body, `href="/sessions/`+uid+`/transcript?at=2&amp;gen=`) {
		t.Fatal("deep link missing")
	}
	if w := get(h, "/search?q=ab", cookie); w.Code != 400 || !strings.Contains(w.Body.String(), "That search cannot run") {
		t.Fatal("short query", w.Code)
	}
	if w := get(h, "/search?q=&harness=codex", cookie); w.Code != 400 {
		t.Fatal("filters without text", w.Code)
	}
	if w := get(h, "/search?q=absent-text", cookie); !strings.Contains(w.Body.String(), "No matches") || strings.Contains(w.Body.String(), "term-checks") {
		t.Fatal("no matches")
	}
	// With several terms and no hits, the page says which match alone.
	w = get(h, "/search?q="+url.QueryEscape(`needle zebra -"quoted" zz`), cookie)
	body = w.Body.String()
	for _, want := range []string{"No matches", "<code>needle</code> matches on its own", "<code>zebra</code> no match on its own", "<code>-&#34;quoted&#34;</code> excluded, not checked", "<code>zz</code> too short to check alone"} {
		if !strings.Contains(body, want) {
			t.Fatalf("zero-hit terms: missing %q in %s", want, body)
		}
	}
	if !strings.Contains(body, "<code>\"exact phrase\"</code>") {
		t.Fatal("the hint does not show the query syntax")
	}
	w = get(h, "/search?q=needle&limit=1", cookie)
	if !strings.Contains(w.Body.String(), "Next page") {
		t.Fatal("paging link")
	}
}

func TestSearchOffWithoutIndex(t *testing.T) {
	lake, idp, _, _ := fixture(t)
	cfg := webconfig.Config{BaseURL: "https://lake.example", OIDC: webconfig.OIDC{Issuer: idp.URL(), ClientID: "lake", RoleMap: map[string]string{"readers": "viewer"}}}
	web, err := New(cfg, lake.Catalog, recall.NewReader(lake.Catalog, lake.Normalized), nil, nil, nil, idp.Client(), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	lake.Web = web
	h := lake.Handler()
	cookie, _ := signIn(t, idp, h)
	if w := get(h, "/api/web/v1/search?q=abc", cookie); w.Code != 503 || !strings.Contains(w.Body.String(), "search_unavailable") {
		t.Fatal("api", w.Code)
	}
	if w := get(h, "/search", cookie); w.Code != 503 || !strings.Contains(w.Body.String(), "Search is not enabled") {
		t.Fatal("page", w.Code)
	}
}

func TestStructuredSearchThroughAPIAndPage(t *testing.T) {
	lake, idp, h, _ := fixture(t)
	uid := seedSession(t, lake.Catalog, "structured")
	cookie, _ := signIn(t, idp, h)
	gen, err := lake.Catalog.EnqueueNormalize(t.Context(), uid, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bash, yes, no := "Bash", true, false
	evs := make([]normalize.Event, 6)
	for i := range evs {
		txt := fmt.Sprint("output ", i)
		evs[i] = normalize.Event{SchemaVersion: 1, EventID: fmt.Sprint(i), SessionID: "s", Harness: "codex", RecordedAt: "2026-09-26T10:00:00Z", IngestedAt: "2026-09-26T10:00:01Z", Actor: normalize.ActorTool, EventType: normalize.EventToolResult, ContentText: &txt, Tool: normalize.Tool{Name: &bash}, RawType: "function_call_output", Redaction: normalize.Redaction{Status: "none"}}
		switch i {
		case 4:
			evs[i].Tool.IsError = &yes
		case 5:
			// Claude Code records is_error false on a result that succeeded.
			evs[i].Tool.IsError = &no
		}
	}
	if err := lake.StoreEvents(t.Context(), uid, evs, nil); err != nil {
		t.Fatal(err)
	}
	if err := lake.Catalog.DeleteNormalizeJob(t.Context(), uid, gen); err != nil {
		t.Fatal(err)
	}
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]int{
		"event_type=tool_result": 6, "tool_error=true": 1, "tool=Bash&tool_error=true&actor=tool": 1,
		"raw_type=function_call_output": 6, "q=output+4&tool=Bash": 1, "tool=bash": 0, "tool_error=false": 1,
	} {
		w := get(h, "/api/web/v1/search?"+q, cookie)
		var p recall.SearchPage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Items) != want {
			t.Fatal(q, w.Code, len(p.Items), w.Body.String())
		}
	}
	for _, q := range []string{"event_type=nonsense", "actor=robot", "tool_error=maybe", "harness=codex", "tool_error="} {
		if w := get(h, "/api/web/v1/search?"+q, cookie); w.Code != 400 {
			t.Fatal("accepted", q, w.Code)
		}
	}
	w := get(h, "/search?q=&event_type=&actor=&tool=Bash&raw_type=&tool_error=true&harness=&project=&since=&until=", cookie)
	if w.Code != 200 || strings.Count(w.Body.String(), `<li class="hit">`) != 1 || !strings.Contains(w.Body.String(), "tool error") {
		t.Fatal("structured page", w.Code)
	}
	// Only the result that failed is marked, not one recorded as not failing.
	w = get(h, "/search?q=&event_type=tool_result&actor=&tool=Bash&raw_type=&harness=&project=&since=&until=", cookie)
	if w.Code != 200 || strings.Count(w.Body.String(), `<li class="hit">`) != 6 || strings.Count(w.Body.String(), "tool error</span>") != 1 {
		t.Fatal("tool error badges", w.Code, strings.Count(w.Body.String(), "tool error</span>"))
	}
}

// A read that fails with an error the page does not recognise is a 500
// named only read_failed, and the lake's access log line for it carries
// the error, so the cause can be found (TKT-01M3MHBT5).
func TestReadFailureIsLogged(t *testing.T) {
	lake, idp, h, logs := fixture(t)
	cookie, _ := signIn(t, idp, h)
	if err := indexes[lake].Close(); err != nil {
		t.Fatal(err)
	}
	w := get(h, "/search?q=anything", cookie)
	if w.Code != 500 || !strings.Contains(w.Body.String(), "read_failed") || strings.Contains(w.Body.String(), "closed") {
		t.Fatal("page", w.Code, w.Body.String())
	}
	var line string
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, "path=/search") && strings.Contains(l, "status=500") {
			line = l
		}
	}
	if !strings.Contains(line, "err=") || !strings.Contains(line, "closed") {
		t.Fatalf("access log line %q", line)
	}
}

// A short term that ran out of time is its own code, with a hint that
// says how to narrow the query, not a plain read timeout.
func TestQueryTooBroadIsNotATimeout(t *testing.T) {
	status, body := failure(recall.ErrQueryTooBroad)
	if status != 503 || body["error"] != "query_too_broad" || !strings.Contains(mcpHints["query_too_broad"], "phrase") {
		t.Fatalf("too broad: %d %v", status, body)
	}
	if _, body := failure(context.DeadlineExceeded); body["error"] != "read_unavailable" {
		t.Fatalf("timeout: %v", body)
	}
}

// A search limited to one session lists its hits in transcript order,
// pages forward with no count, and links back to every session; each
// hit of an unlimited search links its own session's search.
func TestSearchPageWithinOneSession(t *testing.T) {
	lake, idp, h, _ := fixture(t)
	uid := seedSession(t, lake.Catalog, "walked")
	cookie, _ := signIn(t, idp, h)
	publishEvents(t, lake, uid, 6, func(i int) string { return fmt.Sprintf("needle %d", i) })
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := get(h, "/search?q=needle&limit=2", cookie)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Most recently indexed first.") || !strings.Contains(body, "More in this session") || !strings.Contains(body, "session="+uid) {
		t.Fatalf("unlimited search: %d %s", w.Code, body)
	}
	w = get(h, "/search?q=needle&limit=2&session="+uid, cookie)
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "in transcript order") || strings.Contains(body, "More in this session") || !strings.Contains(body, "2 on this page, more available") || !strings.Contains(body, "Search all sessions") || strings.Contains(body, "First page") {
		t.Fatalf("session search: %d %s", w.Code, body)
	}
	// The form keeps the session, so changing the text stays within it.
	if !strings.Contains(body, `<input type="hidden" name="session" value="`+uid+`">`) {
		t.Fatalf("the form drops the session: %s", body)
	}
	// The next page links back to the first.
	next := regexp.MustCompile(`href="(/search\?[^"]*cursor=[^"]*)" aria-label="Next page"`).FindStringSubmatch(body)
	if next == nil {
		t.Fatalf("no next link: %s", body)
	}
	w = get(h, html.UnescapeString(next[1]), cookie)
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, `aria-label="First page"`) || !strings.Contains(body, "2 on this page, more available") {
		t.Fatalf("second page: %d %s", w.Code, body)
	}
	// session_uid is accepted as the parameter's name, but not with session.
	if w := get(h, "/api/web/v1/search?q=needle&session_uid="+uid, cookie); w.Code != 200 {
		t.Fatalf("session_uid alias: %d", w.Code)
	}
	if w := get(h, "/api/web/v1/search?q=needle&session_uid="+uid+"&session="+uid, cookie); w.Code != 400 || !strings.Contains(w.Body.String(), `"param":"session_uid"`) {
		t.Fatalf("both names: %d %s", w.Code, w.Body.String())
	}
	if i, j := strings.Index(body, "#0<"), strings.Index(body, "#1<"); i < 0 || j < 0 || i > j {
		t.Fatalf("not in transcript order: %s", body)
	}
	// Opened with session_uid, the page leaves the session the same way.
	w = get(h, "/search?q=needle&session_uid="+uid, cookie)
	body = w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `<input type="hidden" name="session" value="`+uid+`">`) || !strings.Contains(body, `href="/search?q=needle">Search all sessions`) {
		t.Fatalf("session_uid page: %d %s", w.Code, body)
	}
	// Everything on one page still says how many hits it holds.
	if body := get(h, "/search?q=needle&session="+uid, cookie).Body.String(); !strings.Contains(body, "6 on this page") || strings.Contains(body, "more available") {
		t.Fatalf("one page: %s", body)
	}
	// A refused session search keeps the session and says so.
	w = get(h, "/search?q=ab&session="+uid, cookie)
	body = w.Body.String()
	if w.Code != 400 || !strings.Contains(body, "This search is within session") || !strings.Contains(body, `name="session" value="`+uid+`"`) {
		t.Fatalf("refused session search: %d %s", w.Code, body)
	}
	// An empty session is refused, not read as every session.
	for _, name := range []string{"session", "session_uid"} {
		if w := get(h, "/api/web/v1/search?q=needle&"+name+"=", cookie); w.Code != 400 || !strings.Contains(w.Body.String(), `"param":"`+name+`"`) {
			t.Fatalf("empty %s: %d %s", name, w.Code, w.Body.String())
		}
	}
	// A malformed session is refused and never shown as one.
	if w := get(h, "/search?q=needle&session="+url.QueryEscape("éééééé"), cookie); w.Code != 400 || strings.Contains(w.Body.String(), "This search is within session") {
		t.Fatalf("malformed session banner: %d %s", w.Code, w.Body.String())
	}
	// A bad uid names the parameter it came in.
	if w := get(h, "/api/web/v1/search?q=needle&session_uid=..%2Fx", cookie); w.Code != 400 || !strings.Contains(w.Body.String(), `"param":"session_uid"`) {
		t.Fatalf("bad session_uid: %d %s", w.Code, w.Body.String())
	}
	// A session normalized again between pages says so on the page.
	first := get(h, "/search?q=needle&limit=2&session="+uid, cookie).Body.String()
	nextLink := regexp.MustCompile(`href="(/search\?[^"]*cursor=[^"]*)" aria-label="Next page"`).FindStringSubmatch(first)
	if nextLink == nil {
		t.Fatal("no next link")
	}
	publishEvents(t, lake, uid, 8, func(i int) string { return fmt.Sprintf("needle again %d", i) })
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Published but not indexed yet: a fresh session search says so,
	// with no Next link and no lake-wide coverage.
	publishEvents(t, lake, uid, 7, func(i int) string { return fmt.Sprintf("needle once more %d", i) })
	if body := get(h, "/search?q=needle&session="+uid, cookie).Body.String(); !strings.Contains(body, "This session is not searchable yet") || strings.Contains(body, `aria-label="Next page"`) || strings.Contains(body, "Searching ") {
		t.Fatalf("index behind: %s", body)
	}
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	w = get(h, html.UnescapeString(nextLink[1]), cookie)
	if body := w.Body.String(); w.Code != 409 || !strings.Contains(body, "The session changed while you paged") || !strings.Contains(body, "Start this search again") {
		t.Fatalf("moved session: %d %s", w.Code, body)
	}
	if w := get(h, "/search?q=needle&session=no-such-session", cookie); w.Code != 404 || !strings.Contains(w.Body.String(), "That session is not readable") {
		t.Fatalf("unknown session: %d", w.Code)
	}
}

// A search with more pages than are counted says so, and links no last
// page it does not know.
func TestSearchPageSaysMorePagesFollow(t *testing.T) {
	defer recall.SetCountBudget(time.Minute)() // the window, not the clock
	lake, idp, h, _ := fixture(t)
	uid := seedSession(t, lake.Catalog, "many")
	cookie, _ := signIn(t, idp, h)
	publishEvents(t, lake, uid, 200, func(i int) string { return fmt.Sprintf("needle %d", i) })
	if err := indexes[lake].Pass(t.Context()); err != nil {
		t.Fatal(err)
	}
	body := get(h, "/search?q=needle&limit=5", cookie).Body.String()
	if !strings.Contains(body, "Page 1 of 11+, more available") || strings.Contains(body, `aria-label="Last page"`) || !strings.Contains(body, `aria-label="Next page"`) {
		t.Fatalf("more pages: %s", body)
	}
	if w := get(h, "/search?q=needle&limit=200", cookie); w.Code != 200 || strings.Contains(w.Body.String(), "more available") || !strings.Contains(w.Body.String(), "Page 1 of 1<") {
		t.Fatalf("a single page: %d %s", w.Code, w.Body.String())
	}
}
