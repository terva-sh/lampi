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
	// Forward is a list with only a next link and no count.
	Forward bool
}

type pageLink struct {
	Number       int
	URL          string
	Current, Gap bool
}

// forwardPager is a pager with only a next link, for a list that pages
// forward with no count, such as a search limited to one session.
func forwardPager(r *http.Request, nextCursor string) pagerView {
	if nextCursor == "" {
		return pagerView{}
	}
	q := r.URL.Query()
	q.Set("cursor", nextCursor)
	return pagerView{Next: r.URL.Path + "?" + q.Encode(), Forward: true}
}

func pager(r *http.Request, nav catalog.PageNavigation, generation *int64, nextCursor string) pagerView {
	if len(nav.Cursors) == 0 {
		return pagerView{}
	}
	p := pagerView{Current: nav.Current + 1, Total: len(nav.Cursors)}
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
	if nav.Current < p.Total-1 {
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
		if i != 0 && i != p.Total-1 && (i < nav.Current-2 || i > nav.Current+2) {
			continue
		}
		if previous >= 0 && i > previous+1 {
			p.Pages = append(p.Pages, pageLink{Gap: true})
		}
		p.Pages = append(p.Pages, pageLink{Number: i + 1, URL: link(i), Current: i == nav.Current})
		previous = i
	}
	return p
}
