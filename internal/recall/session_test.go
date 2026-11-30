package recall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"terva.sh/lampi/internal/catalog"
)

// session= returns one session's hits in transcript order, pages
// forward by position, composes with the other filters, and plans
// without the per-row probe the spike ruled out
// (TKT-01M3S9TWQ40PY6XYSHJZQNJCSC).
func TestSearchWithinOneSession(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "claude", "a", "")
	b := ingestAs(t, s, "claude", "b", "")
	needles := map[int]bool{5: true, 40: true, 80: true, 119: true}
	publish(t, s, a, events(120, func(i int) string {
		if needles[i] {
			return fmt.Sprint("a needle at ", i)
		}
		return fmt.Sprint("filler ", i)
	}))
	publish(t, s, b, events(10, func(i int) string { return "b needle" }))
	x := openIndex(t, s)
	pass(t, x)

	walk := func(req SearchRequest) []int64 {
		t.Helper()
		var got []int64
		for pages := 0; ; pages++ {
			if pages > 50 {
				t.Fatal("too many pages")
			}
			p := search(t, x, req)
			for _, h := range p.Items {
				if h.SessionUID != req.Session {
					t.Fatalf("hit outside the session: %+v", h)
				}
				got = append(got, h.Position)
			}
			if p.NextCursor == "" {
				return got
			}
			req.Cursor = p.NextCursor
		}
	}
	if got := walk(SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 2}); !slices.Equal(got, []int64{5, 40, 80, 119}) {
		t.Fatalf("transcript order: %v", got)
	}
	if got := walk(SearchRequest{Scope: catalog.AllBays(), EventType: "message", Session: a, Limit: 50}); len(got) != 120 || !slices.IsSorted(got) || got[0] != 0 {
		t.Fatalf("event filter only: %d positions, sorted %v", len(got), slices.IsSorted(got))
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 50}); len(p.Items) != 14 {
		t.Fatalf("without session: %d hits", len(p.Items))
	}
	// A session the scope does not read is not found, not an empty page.
	for _, scope := range []catalog.Scope{{}, catalog.AllBays().OnlySessions([]string{b})} {
		if _, err := x.Search(t.Context(), SearchRequest{Scope: scope, Query: "needle", Session: a}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("session outside scope: %v", err)
		}
	}
	var fe *FilterError
	if _, err := x.Search(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: "../x"}); !errors.As(err, &fe) || fe.Param != "session" {
		t.Fatalf("bad session: %v", err)
	}
	// A cursor belongs to its session search.
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 1})
	for _, req := range []SearchRequest{
		{Scope: catalog.AllBays(), Query: "needle", Limit: 1, Cursor: p.NextCursor},
		{Scope: catalog.AllBays(), Query: "needle", Session: b, Limit: 1, Cursor: p.NextCursor},
	} {
		if _, err := x.Search(t.Context(), req); !errors.Is(err, ErrInvalid) {
			t.Fatalf("cursor reused across sessions: %v", err)
		}
	}
	// With text, FTS drives and only the session's matches are sorted;
	// without, docs_session walks in order with no sort.
	if plan := queryPlan(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 5}); !strings.Contains(plan, "SCAN fts") || strings.Contains(plan, "docs_session") {
		t.Fatalf("session with text: %s", plan)
	}
	if plan := queryPlan(t, x, SearchRequest{Scope: catalog.AllBays(), EventType: "tool_call", Session: a, Limit: 5}); !strings.Contains(plan, "docs_session") || strings.Contains(plan, "TEMP B-TREE") {
		t.Fatalf("session without text: %s", plan)
	}
	// The zero-hit report probes within the session.
	p = search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle filler", Session: b})
	if len(p.Items) != 0 || len(p.Terms) != 2 || p.Terms[0].Status != TermMatches || p.Terms[1].Status != TermNoMatch {
		t.Fatalf("zero hits in a session: %+v", p)
	}
	// Coverage is the one session's, for any scope that reads it.
	for _, scope := range []catalog.Scope{catalog.AllBays(), catalog.AllBays().OnlySessions([]string{a, b})} {
		p := search(t, x, SearchRequest{Scope: scope, Query: "needle", Session: a})
		if p.Coverage.Ready != 1 || p.Coverage.Indexed != 1 {
			t.Fatalf("session coverage: %+v", p.Coverage)
		}
	}
	// A session search that runs out of time on a common term says the
	// query is too broad, short term or not; a session search with no
	// text, and an unlimited one, do not.
	terms, _ := parseQuery("needle")
	if err := searchErr(SearchRequest{Session: a, Query: "needle"}, terms, context.DeadlineExceeded); !errors.Is(err, ErrQueryTooBroad) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("session timeout: %v", err)
	}
	if err := searchErr(SearchRequest{Session: a, EventType: "message"}, nil, context.DeadlineExceeded); errors.Is(err, ErrQueryTooBroad) {
		t.Fatalf("session without text: %v", err)
	}
	if err := searchErr(SearchRequest{Query: "needle"}, terms, context.DeadlineExceeded); errors.Is(err, ErrQueryTooBroad) {
		t.Fatalf("unlimited search: %v", err)
	}
	// The dashboard's numbered path pages a session forward, uncounted.
	p, nav, err := x.SearchNumbered(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 2})
	if err != nil || len(nav.Cursors) != 0 || len(p.Items) != 2 || p.Items[0].Position != 5 || p.NextCursor == "" {
		t.Fatalf("numbered with session: %v, %d cursors, %+v", err, len(nav.Cursors), p.Items)
	}
}

// A session cursor holds only within the generation it was read in: a
// session normalized again between pages answers generation_changed
// rather than continuing by a position that may now mean another event.
func TestSessionCursorRefusesANewGeneration(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "claude", "regen", "")
	publish(t, s, a, events(10, func(i int) string { return "needle" }))
	x := openIndex(t, s)
	pass(t, x)
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 3})
	if p.NextCursor == "" {
		t.Fatal("no cursor")
	}
	next := SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 3, Cursor: p.NextCursor}
	search(t, x, next)
	// Published but not yet indexed: the catalog is ahead of the index.
	publish(t, s, a, events(12, func(i int) string { return "needle again" }))
	if _, err := x.Search(t.Context(), next); !errors.Is(err, ErrGenerationChanged) {
		t.Fatalf("cursor while the index is behind: %v", err)
	}
	// And once indexed.
	pass(t, x)
	if _, err := x.Search(t.Context(), next); !errors.Is(err, ErrGenerationChanged) {
		t.Fatalf("cursor across generations: %v", err)
	}
	// The page query itself requires the cursor's generation.
	if plan, _ := searchSQL(SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 3, afterSet: true, afterGen: 1}, -1); !strings.Contains(plan, "i.gen=?") {
		t.Fatalf("page query without the generation: %s", plan)
	}
}

// A session whose index lags its publication answers an empty first
// page whose coverage says so, with no cursor that could only fail.
func TestSessionSearchWhileItsIndexIsBehind(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "claude", "behind", "")
	publish(t, s, a, events(10, func(i int) string { return "needle" }))
	x := openIndex(t, s)
	pass(t, x)
	publish(t, s, a, events(12, func(i int) string { return "needle" }))
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 3})
	if len(p.Items) != 0 || p.NextCursor != "" || p.Coverage.Behind != 1 || p.Coverage.Indexed != 0 || p.Terms != nil {
		t.Fatalf("index behind: %+v", p)
	}
	pass(t, x)
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a, Limit: 3}); len(p.Items) != 3 || p.NextCursor == "" || p.Coverage.Indexed != 1 {
		t.Fatalf("after the pass: %+v", p)
	}
}

// Whether a session searches is decided by its generation alone: a head
// that lags within the same generation still searches and counts as
// indexed, and a session whose new generation failed to index reports
// failed rather than an empty "no matches".
func TestSessionSearchabilityFollowsTheGeneration(t *testing.T) {
	s := lake(t)
	a := ingestAs(t, s, "claude", "states", "")
	publish(t, s, a, events(4, func(i int) string { return "needle" }))
	x := openIndex(t, s)
	pass(t, x)
	if _, err := x.db.Exec(`UPDATE indexed SET head='' WHERE session_uid=?`, a); err != nil {
		t.Fatal(err)
	}
	p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a})
	if len(p.Items) != 4 || p.Coverage.Indexed != 1 || p.Coverage.Behind != 0 {
		t.Fatalf("head lag: %d items, %+v", len(p.Items), p.Coverage)
	}
	if p := search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "absent words", Session: a}); len(p.Items) != 0 || p.Coverage.Indexed != 1 || p.Coverage.Behind != 0 {
		t.Fatalf("head lag, no matches: %+v", p)
	}
	gen := publish(t, s, a, events(5, func(i int) string { return "needle" }))
	x.mu.Lock()
	x.failed[a] = gen
	x.mu.Unlock()
	p = search(t, x, SearchRequest{Scope: catalog.AllBays(), Query: "needle", Session: a})
	if len(p.Items) != 0 || p.NextCursor != "" || p.Coverage.Failed != 1 || p.Coverage.Behind != 0 {
		t.Fatalf("failed generation: %+v", p)
	}
}
