---
schema: 3
id: TKT-01M8NAH68385VBE6FPW3MWY3GG
title: "Search page: numbered paging counts every match, ~18 s on a big lake"
type: bug
status: draft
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
updated_at: 2026-11-30T04:13:42Z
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
