package recall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"time"

	"terva.sh/lampi/internal/catalog"
)

type eventNavigationKey struct {
	UID              string
	Gen, Size, MTime int64
	Limit            int
}

// SearchNumbered builds boundaries from lightweight matching keys, excluding
// stale generations and sessions outside scope before counting any pages.
// It reads content only for the selected page; API keyset paging is unchanged.
//
// Counting every match to number every page took about 18 s for a common
// term on a lake of 2.8M events (TKT-01M8NAH68385VBE6FPW3MWY3GG). So it
// counts only the requested page and numberedAhead pages after it, under a
// countBudget deadline enforced inside the query. Page numbers are shown
// only when that is deterministic: the window was counted, or the list
// ended. When the budget runs out first, the page is read by its cursor
// alone and pages forward without numbers, and its next cursor is marked
// deep so later pages skip the count.
func (x *Index) SearchNumbered(ctx context.Context, req SearchRequest) (SearchPage, catalog.PageNavigation, error) {
	var page SearchPage
	// A session search pages forward in transcript order with no count,
	// so it has no numbered pages.
	if req.Session != "" {
		page, err := x.Search(ctx, req)
		return page, catalog.PageNavigation{}, err
	}
	before, err := req.validate(x.reader)
	if err != nil {
		return page, catalog.PageNavigation{}, err
	}
	ids := make([]int64, 0, req.Limit)
	forward := func() (SearchPage, catalog.PageNavigation, error) {
		req.deep = true
		// A page the count already filled keeps the visible hits it
		// collected, rather than re-reading raw rows that may be hidden.
		if len(ids) == req.Limit+1 {
			req.ids = ids
			page, err := x.Search(ctx, req)
			return page, catalog.PageNavigation{}, err
		}
		page, err := x.forwardPage(ctx, req)
		return page, catalog.PageNavigation{}, err
	}
	if req.deep {
		return forward()
	}
	scoped := req
	if err := x.narrow(ctx, &scoped); err != nil {
		return page, catalog.PageNavigation{}, err
	}
	// The count stops short of the request's own deadline by the
	// fallback's margin, so a fallback always has time to read the page.
	countDeadline := time.Now().Add(countBudgetNow())
	if d, ok := ctx.Deadline(); ok && d.Add(-fallbackMargin).Before(countDeadline) {
		countDeadline = d.Add(-fallbackMargin)
	}
	countCtx, cancel := context.WithDeadline(ctx, countDeadline)
	defer cancel()
	scoped.deadline = scanDeadline(countCtx)
	query, args := searchSQL(scoped, -1)
	query = "SELECT d.id,d.session_uid,i.gen" + query[strings.Index(query, "\n\t\tFROM "):]
	query = strings.TrimSuffix(query, " LIMIT ?")
	args = args[:len(args)-1]
	terms, _ := parseQuery(req.Query)
	// outOfBudget is the count's own deadline, not the request's. It is
	// judged from the contexts, not the error, since a lookup the driver
	// interrupts can fail with an error that wraps no deadline, and from
	// the request's deadline itself, since the guard can trip a moment
	// before the request's context is marked done.
	// A fallback needs a little time of its own to read the page.
	parentLeft := func() bool {
		if ctx.Err() != nil {
			return false
		}
		d, ok := ctx.Deadline()
		return !ok || time.Until(d) > fallbackMargin
	}
	// Only a deadline, a cancellation or the driver's interrupt counts as
	// the budget spent; any other error is a real failure and surfaces.
	outOfBudget := func(err error) bool {
		err = scanErr(err)
		timeout := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
			(countCtx.Err() != nil && strings.Contains(err.Error(), "interrupt"))
		return timeout && parentLeft()
	}
	rows, err := x.db.QueryContext(countCtx, query, args...)
	if err != nil {
		if outOfBudget(err) {
			return forward()
		}
		return page, catalog.PageNavigation{}, tooBroadErr(terms, scanErr(err))
	}
	defer rows.Close()
	current := map[string]int64{}
	nav := catalog.PageNavigation{Cursors: []string{""}}
	count, skipped := 0, 0
	previous := int64(0)
	// windowDone is a requested page filled and its window counted: the
	// numbers are known, and only whether more follow is not.
	windowDone := func() bool {
		return len(ids) == req.Limit+1 && count >= skipped+(numberedAhead+1)*req.Limit
	}
	// spentAfterWindow ends the count with its numbers when the budget
	// runs out on hidden rows past a counted window.
	spentAfterWindow := func(err error) bool {
		if outOfBudget(err) && windowDone() {
			nav.More = true
			return true
		}
		return false
	}
	scanFailed := false
	for rows.Next() {
		var id, gen int64
		var uid string
		if err := rows.Scan(&id, &uid, &gen); err != nil {
			if spentAfterWindow(err) {
				scanFailed = true
				break
			}
			if outOfBudget(err) {
				return forward()
			}
			return page, nav, tooBroadErr(terms, scanErr(err))
		}
		live, seen := current[uid]
		if !seen {
			pub, err := x.reader.publication(countCtx, uid)
			if err != nil && !errors.Is(err, ErrNotFound) {
				if spentAfterWindow(err) {
					scanFailed = true
					break
				}
				if outOfBudget(err) {
					return forward()
				}
				return page, nav, err
			}
			live = -1
			if err == nil && pub.State == "ready" {
				ok, err := x.reader.catalog.SessionInScope(countCtx, req.Scope, uid)
				if err != nil {
					if spentAfterWindow(err) {
						scanFailed = true
						break
					}
					if outOfBudget(err) {
						return forward()
					}
					return page, nav, err
				}
				if ok {
					live = pub.Gen
				}
			}
			current[uid] = live
		}
		if live != gen {
			continue
		}
		// A visible hit past the counted window: more pages follow.
		if windowDone() {
			nav.More = true
			break
		}
		if count > 0 && count%req.Limit == 0 {
			nav.Cursors = append(nav.Cursors, x.reader.signBody(searchCursor{V: searchCursorVersion, Filter: req.fingerprint(), Before: previous}))
		}
		if before > 0 && id >= before {
			skipped++
		} else if len(ids) < req.Limit+1 {
			ids = append(ids, id)
		}
		previous = id
		count++
	}
	if err := rows.Err(); err != nil && !scanFailed {
		if !spentAfterWindow(err) {
			if outOfBudget(err) {
				return forward()
			}
			return page, nav, tooBroadErr(terms, scanErr(err))
		}
	}
	rows.Close()
	nav.Current = min(skipped/req.Limit, len(nav.Cursors)-1)
	req.ids = ids
	page, err = x.Search(ctx, req)
	// The ids already hold only visible hits, so Search cannot tell an
	// empty page from no matches; with none at all, report the terms
	// here, under the narrowed scope.
	if err == nil && count == 0 && before < 0 {
		if len(terms) > 1 {
			page.Terms = x.probeTerms(ctx, scoped, terms)
		}
	}
	return page, nav, err
}

// Numbered search pages: how many pages past the requested one are
// counted and linked, and how long counting may take before the page
// says more follow instead.
const numberedAhead = 10

// countBudgetNS is how long a numbered search may count its pages, in
// nanoseconds; tests pin it with SetCountBudget.
var countBudgetNS atomic.Int64

func init() { countBudgetNS.Store(int64(time.Second)) }

func countBudgetNow() time.Duration { return time.Duration(countBudgetNS.Load()) }

// fallbackMargin is the least request time a page read by cursor needs
// after the count gave up.
const fallbackMargin = 100 * time.Millisecond

// forwardTries bounds how many cursor pages a fallback page reads to fill
// itself with visible hits.
const forwardTries = 3

// SetCountBudget sets how long a numbered search may count its pages and
// returns a function that restores the previous budget. It exists for
// tests outside this package that must not depend on the clock.
func SetCountBudget(d time.Duration) (restore func()) {
	old := countBudgetNS.Swap(int64(d))
	return func() { countBudgetNS.Store(old) }
}

// forwardPage reads a page by cursor alone, as the API does, but keeps
// reading up to forwardTries cursor pages until it holds a full page of
// visible hits, since each read drops hidden rows after its LIMIT.
func (x *Index) forwardPage(ctx context.Context, req SearchRequest) (SearchPage, error) {
	page, err := x.Search(ctx, req)
	for tries := 1; err == nil && tries < forwardTries && len(page.Items) < req.Limit && page.NextCursor != ""; tries++ {
		next := req
		next.Cursor = page.NextCursor
		more, err2 := x.Search(ctx, next)
		if err2 != nil {
			// Out of time, the page already read stands; any other
			// failure is reported, not hidden behind a short page.
			if errors.Is(err2, context.DeadlineExceeded) || errors.Is(err2, ErrQueryTooBroad) {
				break
			}
			return page, err2
		}
		room := req.Limit - len(page.Items)
		if len(more.Items) > room {
			// Taking part of a page would need a cursor at a hit, but a
			// cursor is bound to the page size, so a page that would
			// overflow is left for the next page and this one stays short.
			break
		}
		page.Items = append(page.Items, more.Items...)
		page.NextCursor = more.NextCursor
	}
	return page, err
}

// EventNavigation finds actual page boundaries, including the byte limit.
// It splits at PageBytes, so it matches pages read with the default
// budget only; the browser transcript, its one caller, takes no other.
// Cached boundaries hold no content and are tied to the opened snapshot.
func (r *Reader) EventNavigation(ctx context.Context, scope catalog.Scope, page EventPage, limit int) (catalog.PageNavigation, error) {
	if err := r.inScope(ctx, scope, page.SessionUID); err != nil {
		return catalog.PageNavigation{}, err
	}
	if limit == 0 {
		limit = DefaultLimit
	}
	if limit < 1 || limit > MaxLimit {
		return catalog.PageNavigation{}, ErrInvalid
	}
	snap, err := r.open(ctx, page.SessionUID)
	if err != nil {
		return catalog.PageNavigation{}, err
	}
	defer snap.Close()
	if snap.pub.Gen != page.Generation || snap.pub.Head != page.Head {
		return catalog.PageNavigation{}, ErrGenerationChanged
	}
	key := eventNavigationKey{page.SessionUID, snap.pub.Gen, snap.size, snap.mtime, limit}
	r.navMu.Lock()
	starts := r.navCache[key]
	r.navMu.Unlock()
	if starts == nil {
		br, _, _, err := snap.lines(ctx, 0, 0)
		if err != nil {
			return catalog.PageNavigation{}, err
		}
		base := cursor{V: 1, UID: page.SessionUID, Gen: snap.pub.Gen, Head: snap.pub.Head, Size: snap.size, MTime: snap.mtime}
		starts = []cursor{base}
		pos, off := int64(0), int64(0)
		count, used := 0, 0
		for {
			if err := ctx.Err(); err != nil {
				return catalog.PageNavigation{}, err
			}
			line, n, err := readLine(br, MaxLine)
			if err == io.EOF && n == 0 {
				break
			}
			if err != nil && err != io.EOF {
				return catalog.PageNavigation{}, err
			}
			item := decodeItem(page.SessionUID, snap.pub.Gen, pos, line)
			b, _ := json.Marshal(item)
			if count == limit || count > 0 && used+len(b) > PageBytes {
				start := base
				start.Pos, start.Off = pos, off
				starts = append(starts, start)
				count, used = 0, 0
			}
			count++
			used += len(b)
			pos++
			if !snap.ev.Compressed {
				off += n
			}
			if err == io.EOF {
				break
			}
		}
		r.navMu.Lock()
		// Bound retained transcripts, and discard obsolete snapshots.
		if len(r.navCache) >= 8 {
			clear(r.navCache)
		}
		if r.navCache == nil {
			r.navCache = make(map[eventNavigationKey][]cursor)
		}
		r.navCache[key] = starts
		r.navMu.Unlock()
	}
	nav := catalog.PageNavigation{Cursors: make([]string, len(starts))}
	for i, start := range starts {
		start.Scope = scope.Fingerprint()
		nav.Cursors[i] = r.sign(start)
		if start.Pos <= page.From {
			nav.Current = i
		}
	}
	return nav, nil
}
