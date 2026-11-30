---
schema: 3
id: TKT-01M8NAH68385VBE6FPW3MWY3GG
title: "Search page: numbered paging counts every match, ~18 s on a big lake"
type: bug
status: done
status_reason: null
priority: high
due_on: null
labels:
  - area/search
  - area/server
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T04:13:42Z
updated_at: 2026-11-30T06:33:03Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

The dashboard's numbered search pages (`Index.SearchNumbered`, `internal/recall/navigation.go`) count every match to build page links. On the live lake's index copy (2.8M events), that scan took 18.1–19.0 s for `the ui` (264,268 rows) and 17.6–18.0 s for `the zq` (5,668 rows). The API's keyset first page for the same queries took 0–32 ms.

Those figures come from the spike TKT-01M3S9TWGZBF1SCKTKTE976ABH (Spike: time grouped search and the session walk on an index copy). An unfiltered common term likely needs several seconds too, but that was not measured.

The read budget is 5 s. Since #274, the deadline guard ends the scan, so the page answers `query_too_broad` (with a short term) or `read_unavailable` instead of hanging. Either way a common search on the dashboard fails where the API answers at once.

### Approach

Bound the count. Walk at most a cap of matches, such as 10 pages' worth, build links for those, and say "more available" past them, as the search epic TKT-01M3S9TCEE0TKQFGS4DSV15ZAF ("Search: a page built for recall") already asks: no total count. Keep the visibility checks per counted row.

## Implementation plan

SearchNumbered counts visible hits newest first only until the requested page is filled and numberedAhead (10) more pages are counted, or for countBudget (1 s), then sets PageNavigation.More. The pager shows 'Page N of M+, more available' with no Last link. A page deeper than the count reaches in time is read by its cursor alone, with no numbers and a forward pager.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-30T05:51:37Z

Implemented on fix/numbered-search-count. TestNumberedSearchCountsABoundedWindow covers: first page with 11 cursors and More; page 6 moving the window; a short list counted whole; the deep page read by cursor when the budget is spent. TestSearchPageSaysMorePagesFollow covers the label and the missing Last link. Not measured on the live index copy, because the count's per-session checks need the catalog, which the copy lacks. The scan now stops after about 550 visible hits at limit 50, or after 1 s, instead of reading every match: about 18 s for 'the ui' before.

**agent:claude-code/scoped-search-1** at 2026-11-30T05:59:03Z

Review follow-up. This supersedes the earlier plan's 'count for countBudget, then set More'. The count now runs under its own 1 s deadline, enforced inside the query by the per-row scan guard, so one long SQLite step cannot overrun it, and a sparse page that never fills cannot scan every match. Page numbers appear only when they are deterministic: the window was counted, or the list ended. More is set only after a further visible hit. When the budget runs out first, the page is read by its cursor with a forward pager (First and Next only), and its next cursor is marked deep, so later pages skip the count instead of paying the second again. Tests use a fixed large budget, except the fallback test.

**agent:claude-code/scoped-search-1** at 2026-11-30T06:04:47Z

Second review follow-up. First, validation no longer clears a request's deep mark, so a page from a numbered link whose count runs out of time hands on a deep cursor; TestNumberedCursorPageStaysDeep covers it. Second, a budget that runs out on hidden rows after the window was counted keeps the numbers and sets More, instead of falling back. Third, whether the count's budget is spent is judged from its own context and the request's deadline, not from the error, so a lookup the driver interrupts with a non-deadline error still falls back. The case of hidden rows past a counted window has no deterministic test; it needs the budget to expire between two rows.

**agent:claude-code/scoped-search-1** at 2026-11-30T06:11:25Z

Third review: nothing blocking. Fixed from its minor findings: a page the count already filled keeps its collected visible hits when the budget runs out, instead of re-reading raw rows that may be hidden; the fallback runs only with more than half the count's budget left on the request, otherwise the original error is reported; when more pages follow, the pager no longer pins the last counted page as the end and puts a gap after it; recall.SetCountBudget lets the web test pin the budget. Kept on purpose: 'more available' when the budget runs out on hidden rows after a counted window, since more may follow and the count cannot tell. Pre-existing and left for later: page numbers drift by the number of hits indexed between two requests, because Current is derived from the skipped count.

**agent:claude-code/scoped-search-1** at 2026-11-30T06:22:00Z

Fourth review follow-up. A page read by cursor after the count gives up now keeps reading up to three cursor pages until it holds a full page of visible hits (forwardPage; TestForwardPageFillsPastHiddenRows), so stale rows do not leave it short or empty. Only a deadline, a cancellation or the driver's interrupt counts as the budget spent, so other errors surface. The fallback needs 100 ms of request time left, not half the budget. The budget is atomic, so SetCountBudget cannot race a request. By design: a deep mark persists until First. Pre-existing and noted for later: page numbers drift when hits are indexed between requests, and narrow() runs on the request's own budget.

**agent:claude-code/scoped-search-1** at 2026-11-30T06:33:03Z

Fifth review: nothing blocking. Fixed: the count's deadline stops short of the request's deadline by the fallback margin, so the fallback always has its time; a real error from a later cursor read in forwardPage is returned, not hidden behind a short page; the pager links the last counted page again, with a gap after it when more follow. Kept on purpose: a fallback page can stay short when the next cursor page would overflow it, since a cursor is bound to the page size; 'more available' after a counted window when the budget ran out; and no partial page numbers on fallback, which an earlier review asked for, to keep totals deterministic.

## Summary

The dashboard's numbered search pages count only the requested page and the ten after it, for about a second at most, then say 'N+, more available' with no last link. A deeper page is read by its cursor. This replaces an unbounded count that took about 18 s for a common term.
