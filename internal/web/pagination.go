package web

import (
	"net/http"
	"strconv"

	"terva.sh/lampi/internal/catalog"
)

type pagerView struct {
	Current, Total              int
	First, Previous, Next, Last string
	Pages                       []pageLink
	// More is a numbered list that goes on past its last number.
	More bool
	// Forward is a list that pages forward with no count; Shown is how
	// many items this page holds.
	Forward bool
	Shown   int
}

type pageLink struct {
	Number       int
	URL          string
	Current, Gap bool
}

// forwardPager is a pager for a list that pages forward with no count,
// such as a search limited to one session: the number shown, a link to
// the next page, and, past the first, a link back to it.
func forwardPager(r *http.Request, nextCursor string, shown int) pagerView {
	q := r.URL.Query()
	p := pagerView{Forward: true, Shown: shown}
	if q.Has("cursor") {
		q.Del("cursor")
		p.First = r.URL.Path + "?" + q.Encode()
	}
	if nextCursor != "" {
		q.Set("cursor", nextCursor)
		p.Next = r.URL.Path + "?" + q.Encode()
	}
	if p.First == "" && p.Next == "" && shown == 0 {
		return pagerView{}
	}
	return p
}

func pager(r *http.Request, nav catalog.PageNavigation, generation *int64, nextCursor string) pagerView {
	if len(nav.Cursors) == 0 {
		return pagerView{}
	}
	p := pagerView{Current: nav.Current + 1, Total: len(nav.Cursors), More: nav.More}
	linkCursor := func(cursor string) string {
		q := r.URL.Query()
		q.Del("cursor")
		if generation != nil {
			q.Del("from")
			q.Del("at")
			q.Set("gen", strconv.FormatInt(*generation, 10))
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		if len(q) == 0 {
			return r.URL.Path
		}
		return r.URL.Path + "?" + q.Encode()
	}
	link := func(i int) string { return linkCursor(nav.Cursors[i]) }
	if nav.Current > 0 {
		p.First, p.Previous = link(0), link(nav.Current-1)
	}
	// With more pages past the counted ones there is no last page.
	if nav.Current < p.Total-1 && !nav.More {
		p.Last = link(p.Total - 1)
	}
	// Continue after the displayed records even if ordering changed between
	// the page read and the navigation read, or a transcript deep link starts
	// between numbered boundaries.
	if nextCursor != "" {
		p.Next = linkCursor(nextCursor)
	}
	previous := -1
	for i := 0; i < p.Total; i++ {
		// The last counted page stays linked, with a gap after it when
		// more follow, so the whole counted window is reachable.
		end := i == p.Total-1
		if i != 0 && !end && (i < nav.Current-2 || i > nav.Current+2) {
			continue
		}
		if previous >= 0 && i > previous+1 {
			p.Pages = append(p.Pages, pageLink{Gap: true})
		}
		p.Pages = append(p.Pages, pageLink{Number: i + 1, URL: link(i), Current: i == nav.Current})
		previous = i
	}
	if nav.More {
		p.Pages = append(p.Pages, pageLink{Gap: true})
	}
	return p
}
