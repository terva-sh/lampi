package recall

import (
	"fmt"
	"testing"
	"time"

	"terva.sh/lampi/internal/catalog"
)

// withCountBudget sets the count budget for one test.
func withCountBudget(t *testing.T, d time.Duration) {
	t.Helper()
	t.Cleanup(SetCountBudget(d))
}

// Numbered search pages count only the requested page and numberedAhead
// more, and say more follow, rather than counting every match
// (TKT-01M8NAH68385VBE6FPW3MWY3GG).
func TestNumberedSearchCountsABoundedWindow(t *testing.T) {
	withCountBudget(t, time.Minute) // deterministic: the window, not the clock
	s := lake(t)
	uid := ingestAs(t, s, "claude", "many", "")
	publish(t, s, uid, events(400, func(i int) string { return fmt.Sprint("needle ", i) }))
	exact := ingestAs(t, s, "claude", "exact", "")
	publish(t, s, exact, events(110, func(i int) string { return fmt.Sprint("exactly ", i) }))
	x := openIndex(t, s)
	pass(t, x)
	req := SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 10}
	p, nav, err := x.SearchNumbered(t.Context(), req)
	if err != nil || len(p.Items) != 10 || len(nav.Cursors) != numberedAhead+1 || !nav.More || nav.Current != 0 {
		t.Fatalf("first page: %v, %d items, %d cursors, more %v", err, len(p.Items), len(nav.Cursors), nav.More)
	}
	// From page 6, the window moves on with it.
	req.Cursor = nav.Cursors[5]
	p, nav, err = x.SearchNumbered(t.Context(), req)
	if err != nil || len(p.Items) != 10 || nav.Current != 5 || len(nav.Cursors) != 5+numberedAhead+1 || !nav.More {
		t.Fatalf("page 6: %v, %d items, current %d, %d cursors, more %v", err, len(p.Items), nav.Current, len(nav.Cursors), nav.More)
	}
	// Exactly the window's worth of hits: counted whole, no more.
	_, nav, err = x.SearchNumbered(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "exactly", Limit: 10})
	if err != nil || nav.More || len(nav.Cursors) != numberedAhead+1 {
		t.Fatalf("exact window: %v, %d cursors, more %v", err, len(nav.Cursors), nav.More)
	}
}

// When the count runs out of its budget, the page is read by its cursor
// alone, with no page numbers, and its next cursor skips the count.
func TestNumberedSearchFallsBackToForwardPaging(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "deep", "")
	publish(t, s, uid, events(60, func(i int) string { return fmt.Sprint("needle ", i) }))
	x := openIndex(t, s)
	pass(t, x)
	withCountBudget(t, time.Nanosecond)
	req := SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 10}
	p, nav, err := x.SearchNumbered(t.Context(), req)
	if err != nil || len(p.Items) != 10 || len(nav.Cursors) != 0 || p.NextCursor == "" {
		t.Fatalf("budget spent: %v, %d items, %d cursors", err, len(p.Items), len(nav.Cursors))
	}
	// With time to count again, a deep cursor still pages forward.
	SetCountBudget(time.Minute)
	req.Cursor = p.NextCursor
	p2, nav, err := x.SearchNumbered(t.Context(), req)
	if err != nil || len(p2.Items) != 10 || len(nav.Cursors) != 0 || p2.Items[0].Position == p.Items[0].Position {
		t.Fatalf("deep cursor: %v, %d items, %d cursors", err, len(p2.Items), len(nav.Cursors))
	}
}

// A page opened from a numbered link whose count then runs out of time
// is marked deep too, so the page after it skips the count.
func TestNumberedCursorPageStaysDeep(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "deep-cursor", "")
	publish(t, s, uid, events(80, func(i int) string { return fmt.Sprint("needle ", i) }))
	x := openIndex(t, s)
	pass(t, x)
	withCountBudget(t, time.Minute)
	req := SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 10}
	_, nav, err := x.SearchNumbered(t.Context(), req)
	if err != nil || len(nav.Cursors) < 3 {
		t.Fatalf("numbered: %v, %d cursors", err, len(nav.Cursors))
	}
	SetCountBudget(time.Nanosecond)
	req.Cursor = nav.Cursors[1]
	p, nav, err := x.SearchNumbered(t.Context(), req)
	if err != nil || len(nav.Cursors) != 0 || p.NextCursor == "" {
		t.Fatalf("page 2 out of budget: %v, %d cursors", err, len(nav.Cursors))
	}
	SetCountBudget(time.Minute)
	req.Cursor = p.NextCursor
	if _, nav, err := x.SearchNumbered(t.Context(), req); err != nil || len(nav.Cursors) != 0 {
		t.Fatalf("page 3 counted again: %v, %d cursors", err, len(nav.Cursors))
	}
}

// A page read by cursor keeps reading past rows a search drops, up to
// forwardTries pages, so stale rows do not leave it empty.
func TestForwardPageFillsPastHiddenRows(t *testing.T) {
	s := lake(t)
	visible := ingestAs(t, s, "claude", "visible", "")
	stale := ingestAs(t, s, "claude", "stale", "")
	publish(t, s, visible, events(8, func(i int) string { return "needle" }))
	x := openIndex(t, s)
	pass(t, x)
	publish(t, s, stale, events(15, func(i int) string { return "needle" }))
	pass(t, x)
	// A new generation, not indexed: its 15 newer rows are all dropped.
	publish(t, s, stale, events(1, func(i int) string { return "other" }))
	req := SearchRequest{Scope: catalog.AllBays(), Query: "needle", Limit: 10}
	if p := search(t, x, req); len(p.Items) != 0 || p.NextCursor == "" {
		t.Fatalf("one raw page: %d items", len(p.Items))
	}
	p, err := x.forwardPage(t.Context(), req)
	if err != nil || len(p.Items) != 8 || p.NextCursor != "" {
		t.Fatalf("filled page: %v, %d items, cursor %q", err, len(p.Items), p.NextCursor)
	}
	for _, h := range p.Items {
		if h.SessionUID != visible {
			t.Fatalf("a hidden hit: %+v", h)
		}
	}
}
