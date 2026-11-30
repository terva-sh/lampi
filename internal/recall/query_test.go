package recall

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"terva.sh/lampi/internal/catalog"
)

func TestParseQuery(t *testing.T) {
	w := func(s string) queryTerm { return queryTerm{Text: s} }
	ph := func(s string) queryTerm { return queryTerm{Text: s, Phrase: true} }
	for q, want := range map[string][]queryTerm{
		"web view":             {w("web"), w("view")},
		"  web\tview  ":        {w("web"), w("view")},
		`"web view"`:           {ph("web view")},
		"web -view":            {w("web"), {Text: "view", Exclude: true}},
		"go test -v":           {w("go"), w("test"), w("-v")},
		"git push --force":     {w("git"), w("push"), w("--force")},
		`-"git push" status`:   {{Text: "git push", Phrase: true, Exclude: true}, w("status")},
		`-"ab" status`:         {{Text: "ab", Phrase: true, Exclude: true}, w("status")},
		`"unclosed phrase`:     {ph("unclosed phrase")},
		`"" abc`:               {w("abc")},
		`foo"bar baz`:          {w(`foo"bar`), w("baz")},
		`"foo"bar baz`:         {w(`"foo"bar`), w("baz")},
		`" web view " ok`:      {ph("web view"), w("ok")},
		`-"go test"ing word`:   {{Text: `"go test"ing`, Exclude: true}, w("word")},
		"no\u00a0such file":    {w("no\u00a0such"), w("file")},
		"\"\u00a0foo bar \" x": {ph("\u00a0foo bar"), w("x")},
		"tab\tnew\nline":       {w("tab"), w("new"), w("line")},
		`"go test"ing x`:       {w(`"go test"ing`), w("x")},
		`"   " web`:            {w("web")},
		`a OR b* c:d near`:     {w("a"), w("OR"), w("b*"), w("c:d"), w("near")},
		"ünïcödé":              {w("ünïcödé")},
	} {
		got, err := parseQuery(q)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("parseQuery(%q) = %+v, %v; want %+v", q, got, err, want)
		}
	}
	for _, q := range []string{"", "   ", "ab", "ab cd", "go -v", "-view", `-"abc"`, `"ab"`, strings.Repeat("abc ", QueryMaxTerms+1), "abc\x00", strings.Repeat("a", QueryMaxBytes+1)} {
		var fe *FilterError
		if _, err := parseQuery(q); !errors.As(err, &fe) || fe.Param != "q" {
			t.Errorf("parseQuery(%q) = %v, want a refusal naming q", q, err)
		}
	}
	if got := ftsMatch([]queryTerm{w("web"), w("ui"), {Text: "view", Exclude: true}, {Text: `say "hi"`, Phrase: true}}); got != `("web" AND "say ""hi""") NOT "view"` {
		t.Errorf("ftsMatch = %s", got)
	}
	if got := likePattern(`50%_a\b`); got != `%50\%\_a\\b%` {
		t.Errorf("likePattern = %s", got)
	}
}

// Several terms match within one event in any order, a quoted phrase
// matches only itself, -term excludes, and a term too short for the
// index narrows what the others matched (TKT-01M3S9TWEKE9REXY3E7176JE2F).
func TestSearchTermsPhrasesAndExclusions(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "terms", "")
	texts := []string{
		"the web page has a view",
		"view of the web",
		"web only here",
		"a web view exact",
		"go test -v ./...",
		"go test ./...",
		"run git push --force now",
		"Web UI tweaks",
	}
	publish(t, s, uid, events(len(texts), func(i int) string { return texts[i] }))
	x := openIndex(t, s)
	pass(t, x)
	positions := func(q string) []int64 {
		t.Helper()
		var got []int64
		req := SearchRequest{Scope: catalog.AllBays(), Query: q, Limit: 1}
		for {
			p := search(t, x, req)
			for _, h := range p.Items {
				got = append(got, h.Position)
			}
			if p.NextCursor == "" {
				break
			}
			req.Cursor = p.NextCursor
		}
		slices.Sort(got)
		return got
	}
	for q, want := range map[string][]int64{
		"web view":         {0, 1, 3},
		"VIEW web":         {0, 1, 3},
		`"web view"`:       {3},
		"web -view":        {2, 7},
		`web -"web view"`:  {0, 1, 2, 7},
		"go test -v":       {4},
		"go test":          {4, 5},
		"git push --force": {6},
		"web ui":           {7},
		`"go test -v"`:     {4},
	} {
		if got := positions(q); !slices.Equal(got, want) {
			t.Errorf("%q: positions %v, want %v", q, got, want)
		}
	}
	// The snippet centres on a long term the event holds.
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "zz view"})
	if len(p.Items) != 0 {
		t.Fatalf("zz view: %d hits", len(p.Items))
	}
	p = search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "ui web"})
	if len(p.Items) != 1 || p.Items[0].Snippet[p.Items[0].MatchStart:p.Items[0].MatchStart+p.Items[0].MatchLen] != "Web" {
		t.Fatalf("snippet for ui web: %+v", p.Items)
	}
	if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "go -v"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an all-short query: %v", err)
	}
	// Plans keep walking the index newest first.
	for _, q := range []string{"web view", "web -view", "go test -v", `-"web view" web`} {
		if plan := queryPlan(t, x, SearchRequest{Scope: catalog.AllBays(), Query: q, Limit: 5}); strings.Contains(plan, "TEMP B-TREE") {
			t.Errorf("%q sorts in a temp b-tree: %s", q, plan)
		}
	}
}

// With no hits, a query of several terms says which match on their own,
// under the same filters and scope; a short or excluded term is not
// probed.
func TestSearchZeroHitsReportTerms(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "zero", "")
	publish(t, s, uid, events(3, func(i int) string { return []string{"web page", "zebra crossing", "web view"}[i] }))
	x := openIndex(t, s)
	pass(t, x)
	check := func(req SearchRequest, want []TermCheck) {
		t.Helper()
		p := search(t, x, req)
		if len(p.Items) != 0 || !reflect.DeepEqual(p.Terms, want) {
			t.Errorf("%q: items %d, terms %+v; want %+v", req.Query, len(p.Items), p.Terms, want)
		}
	}
	check(SearchRequest{Scope: catalog.AllBays(), Query: "web zebra"}, []TermCheck{{Term: "web", Status: TermMatches}, {Term: "zebra", Status: TermMatches}})
	check(SearchRequest{Scope: catalog.AllBays(), Query: `web "no such" -view zz`}, []TermCheck{{Term: "web", Status: TermMatches}, {Term: "no such", Phrase: true, Status: TermNoMatch}, {Term: "view", Excluded: true, Status: TermExcluded}, {Term: "zz", Status: TermShort}})
	check(SearchRequest{Scope: catalog.AllBays(), Query: "web zebra", EventType: "tool_call"}, []TermCheck{{Term: "web", Status: TermNoMatch}, {Term: "zebra", Status: TermNoMatch}})
	check(SearchRequest{Scope: catalog.Scope{}, Query: "web zebra"}, []TermCheck{{Term: "web", Status: TermNoMatch}, {Term: "zebra", Status: TermNoMatch}})
	// A probe out of budget is unknown, never a guess.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := x.probeTerms(ctx, SearchRequest{Scope: catalog.AllBays()}, []queryTerm{{Text: "web"}}); got[0].Status != TermUnknown {
		t.Errorf("a probe without time: %+v", got)
	}
	// One term needs no report, and a query with hits gets none.
	check(SearchRequest{Scope: catalog.AllBays(), Query: "nothing"}, nil)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "web view"}); len(p.Items) != 1 || p.Terms != nil {
		t.Errorf("a query with hits: %+v", p)
	}
}

// A short term that runs out of time says the query is too broad; the
// same timeout without one is the plain deadline.
func TestSearchShortTermTimeoutIsTooBroad(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "slow", "")
	publish(t, s, uid, events(2, func(i int) string { return "go test -v" }))
	x := openIndex(t, s)
	pass(t, x)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := x.Search(ctx, SearchRequest{Scope: catalog.AllBays(), Query: "go test -v"}); !errors.Is(err, ErrQueryTooBroad) {
		t.Errorf("short term: %v", err)
	}
	if _, err := x.Search(ctx, SearchRequest{Scope: catalog.AllBays(), Query: "test"}); errors.Is(err, ErrQueryTooBroad) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("long term: %v", err)
	}
	// So can an excluded short phrase that rejects most rows.
	if _, err := x.Search(ctx, SearchRequest{Scope: catalog.AllBays(), Query: `test -"xy"`}); !errors.Is(err, ErrQueryTooBroad) {
		t.Errorf("excluded short phrase: %v", err)
	}
}

// The zero-hit report counts only rows a search would show: a term
// found only in a stale generation does not match on its own, and rows
// that the generation check drops still leave the page reporting terms.
func TestZeroHitTermsIgnoreStaleRows(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "stale")
	publish(t, s, uid, events(2, func(int) string { return "alpha beta together" }))
	x := openIndex(t, s)
	pass(t, x)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "alpha beta"}); len(p.Items) != 2 || p.Terms != nil {
		t.Fatalf("before: %+v", p)
	}
	// A new generation, not yet indexed: the index still holds the old
	// rows, which every read drops.
	publish(t, s, uid, events(1, func(int) string { return "gamma only" }))
	want := []TermCheck{{Term: "alpha", Status: TermNoMatch}, {Term: "beta", Status: TermNoMatch}}
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "alpha beta"})
	if len(p.Items) != 0 || p.NextCursor != "" || !reflect.DeepEqual(p.Terms, want) {
		t.Fatalf("stale rows: items %d, terms %+v", len(p.Items), p.Terms)
	}
	p, _, err := x.SearchNumbered(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "alpha beta"})
	if err != nil || len(p.Items) != 0 || !reflect.DeepEqual(p.Terms, want) {
		t.Fatalf("numbered, stale rows: %v, items %d, terms %+v", err, len(p.Items), p.Terms)
	}
}

// The numbered page's count is the query most likely to time out on a
// short term, and it says so too.
func TestNumberedShortTermTimeoutIsTooBroad(t *testing.T) {
	s := lake(t)
	uid := ingest(t, s, "numbered-slow")
	publish(t, s, uid, events(2, func(int) string { return "go test -v" }))
	x := openIndex(t, s)
	pass(t, x)
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, _, err := x.SearchNumbered(ctx, SearchRequest{Scope: catalog.AllBays(), Query: "test -v"}); !errors.Is(err, ErrQueryTooBroad) {
		t.Errorf("numbered short term: %v", err)
	}
}

// The per-row guard ends a scan once its deadline passes, which the
// driver alone does only on a query's first step.
func TestScanDeadlineGuardEndsAScan(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "guard", "")
	publish(t, s, uid, events(50, func(i int) string { return "common words here" }))
	x := openIndex(t, s)
	pass(t, x)
	terms, _ := parseQuery("common zz")
	past, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	req := SearchRequest{Scope: catalog.AllBays(), Query: "common zz", Limit: 10, deadline: scanDeadline(past)}
	q, args := searchSQLTerms(req, terms, -1)
	rows, err := x.db.Query(q, args...)
	if err == nil {
		for rows.Next() {
		}
		err = rows.Err()
		rows.Close()
	}
	if !errors.Is(scanErr(err), context.DeadlineExceeded) || !errors.Is(tooBroadErr(terms, scanErr(err)), ErrQueryTooBroad) {
		t.Fatalf("a scan past its deadline: %v", err)
	}
	// Without a deadline the guard is left out and the scan finishes.
	req.deadline = 0
	q, args = searchSQLTerms(req, terms, -1)
	if strings.Contains(q, scanDeadlineFunc) {
		t.Fatal("a guard with no deadline")
	}
	rows, err = x.db.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	// An excluded short phrase can make a scan as long as a positive one.
	excl, _ := parseQuery(`common -"zz"`)
	if !errors.Is(tooBroadErr(excl, context.DeadlineExceeded), ErrQueryTooBroad) {
		t.Fatal("excluded short phrase mapping")
	}
}

// A cursor from before queries became terms is refused, not continued
// under different matching.
func TestOldSearchCursorIsRefused(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "cursor", "")
	publish(t, s, uid, events(3, func(i int) string { return "cursor text" }))
	x := openIndex(t, s)
	pass(t, x)
	req := SearchRequest{Scope: catalog.AllBays(), Query: "cursor text", Limit: 1}
	fp := req
	fp.Limit = 1
	old := x.reader.signBody(searchCursor{V: 1, Filter: fp.fingerprint(), Before: 1 << 40})
	req.Cursor = old
	if _, err := x.Search(t.Context(), req); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a version 1 cursor: %v", err)
	}
	req.Cursor = ""
	p := search(t, x, req)
	req.Cursor = p.NextCursor
	if p.NextCursor == "" {
		t.Fatal("no next cursor")
	}
	search(t, x, req)
}
