package recall

import (
	"fmt"
	"testing"
	"time"

	"terva.sh/lampi/internal/catalog"
)

// Numbered search pages count only the requested page and numberedAhead
// more, and say more follow, rather than counting every match
// (TKT-01M8NAH68385VBE6FPW3MWY3GG).
func TestNumberedSearchCountsABoundedWindow(t *testing.T) {
	s := lake(t)
	uid := ingestAs(t, s, "claude", "many", "")
	publish(t, s, uid, events(400, func(i int) string { return fmt.Sprint("needle ", i) }))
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
	// A short list is counted whole, with no more.
	_, nav, err = x.SearchNumbered(t.Context(), SearchRequest{Scope: catalog.AllBays(), Query: "needle 39", Limit: 10})
	if err != nil || nav.More || len(nav.Cursors) != 2 {
		t.Fatalf("short list: %v, %d cursors, more %v", err, len(nav.Cursors), nav.More)
	}
	// A page deeper than the count reaches in time is read by its cursor
	// alone, with no page numbers.
	old := countBudget
	countBudget = -time.Second
	defer func() { countBudget = old }()
	p, nav, err = x.SearchNumbered(t.Context(), req)
	if err != nil || len(p.Items) != 10 || len(nav.Cursors) != 0 || p.NextCursor == "" {
		t.Fatalf("deep page: %v, %d items, %d cursors", err, len(p.Items), len(nav.Cursors))
	}
}
