---
schema: 3
id: TKT-01M8M9VMNDZ5N8N8S0MF7QFZC7
title: Bay-scoped search returns empty pages until older hits are reached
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
references:
  - ref: file:internal/recall/search.go
    path: internal/recall/search.go
claim: null
archive: null
created_at: 2026-11-29T18:42:41Z
updated_at: 2026-11-29T19:09:43Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

Found in a live MCP test against lampi.brokkr on 2026-11-29 (build `bace2e1`).

`search` with `q: "review", bays: "code-reviews", limit: 50` returned 0 items and a `next_cursor` on each of 20 consecutive pages. The walk then hit the per-token rate limit. The bay holds 1741 sessions, and its transcripts do contain the text. An exact phrase taken from one of them finds that session both with and without `bays=code-reviews`. `event_type: tool_call` with the same bay also returns an empty page with a cursor.

### Cause

`searchSQL` (`internal/recall/search.go`) applies `LIMIT req.Limit+1` to every indexed doc that matches the text and filters. `Search` only drops hits outside `req.Scope` after that, through `DashboardSession(ctx, req.Scope, uid)`. When the newest N matches all sit in other bays, the page is empty but `more` is true. An agent sees "no hits, more pages" and has no way to tell how far away the first real hit is. The `SearchRequest.Scope` comment already allows "fewer hits than Limit". This is the extreme case of that, and it is the common case for a minority bay, or for any token scoped to a few bays.

Coverage makes it worse. `Search` zeroes `Coverage` for any scope that is not all bays, so the empty page also reports `indexed_sessions: 0`. That reads as "nothing indexed".

### Effect

- Every bay-scoped token, including the agent tokens `docs/reading-the-lake.md` recommends, gets this on text that is common elsewhere in the lake.
- At burst 30 then 2 calls a second, paging through costs real time.

## Acceptance criteria

- [x] A scoped search whose LIMIT window holds no visible hit keeps reading, or filters by scope in SQL, so a page holds visible hits whenever a later visible hit exists
- [x] A test with a minority bay under many newer matches in another bay returns that bay's hits on the first page
- [ ] A scoped page says whether it is complete, without exposing whole-lake counts

## Implementation plan

1. Resolve a scope narrower than the lake to session uids with the existing `Index.scopeFilter` (catalog `ScopeSessionUIDs`), and add `d.session_uid IN (SELECT value FROM json_each(?))` to `searchSQL`, so `LIMIT` counts only sessions the caller reads. `SearchNumbered` gets the same filter. Keep the per-session `DashboardSession` recheck after the query, so a membership change between the two reads still drops the hit.
2. Report coverage for a scoped search with `scopeCoverage(uids)`, as `Totals` does: counts over the caller's own sessions only, never the lake's. Today it is zeroed, which reads as "nothing indexed".
3. Regression test `TestScopedSearchFindsAMinorityBay`: 3 older hits in a bay under 300 newer hits elsewhere; for bay, selected-bay and named-session scopes, text and event-type searches, the first page holds visible hits, no page is empty with a cursor, paging returns exactly the bay's hits, coverage counts one session, the plan has no temp b-tree, and the zero scope reads nothing.
4. Update docs/web-api.md where it says scoped coverage is zero.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T19:06:19Z

Evidence, 2026-11-29, on `fix/scoped-search-pages`:

- `TestScopedSearchFindsAMinorityBay` failed before the fix (`named: page 0 is empty but continues`) and passes after it.
- `EXPLAIN QUERY PLAN` for scoped text and event-type searches still walks `fts` or `docs_type` newest first, with scope as a `LIST SUBQUERY` filter and no temp b-tree.
- Three web tests asserted scoped coverage was zero: `TestMCPReadsWithinTheTokenScope`, `TestMCPReadsWithinABayScopedToken` and `TestSearchAPIIsGuardedValidatedAndCurrent`. They now assert it counts exactly the sessions the caller reads. The bay test still proves session b, outside the bay, is never counted.
- `go vet`, `gofmt`, `make build` and `go test ./internal/recall ./internal/web` pass. Under `just ci`, every package passes except `internal/upload` `TestAttemptRecordsTheLastError`. That test fails on main too in this environment; filed as TKT-01M8MB5BCKS3SSRA96R8WQQXPR (upload test assumes 127.0.0.1:1 refuses at once; hangs on WSL2).
- Cost: a scoped search now makes one `ScopeSessionUIDs` read and one `PublishedSessions` read (for coverage), as scoped stats already do. Admin, all-bay searches are unchanged.
- Remaining limit: a hit can still drop out after the query if its generation goes stale or its session leaves the scope between the two reads. That case is rare and transient, and the `SearchRequest.Scope` comment says so.
- The web dashboard still shows coverage only to an admin. Only the JSON APIs (web API and MCP) report scoped coverage.

**agent:claude-code/scoped-search-1** at 2026-11-29T19:09:43Z

Review follow-up. This note supersedes the earlier note's plan claim and its tick of criterion 3.

- The review found that a scoped search filtered only by `actor` or `raw_type` let SQLite drive from `docs_session` and sort every event in the scope in a temp b-tree. The scope predicate is now `+d.session_uid IN (...)`, a filter that cannot pick the index. The plan test now covers scoped text, event_type, actor, tool_name, tool_error and raw_type. Without the `+` it fails, and with it it passes.
- Numbered browser pages no longer resolve the scope twice or compute coverage nobody sees: `Search` skips both when `ids` is set.
- An error path no longer returns lake-wide or partial coverage to a scoped caller.
- Criterion 3 is unticked. A scoped page now reports index coverage of the caller's own sessions, and an empty `next_cursor` means nothing visible is left. A page can still come back short when a hit's generation goes stale, or its session leaves the scope, between the query and the recheck, and nothing on the page says so. Meeting the criterion in full needs a per-page signal, such as a count of dropped hits. That is a person's call.

## Summary

Scoped search now filters by the caller's session uids in SQL, before LIMIT, so a minority bay's hits fill the first page and no page is empty while a cursor continues. Scoped pages report coverage of the caller's own sessions instead of zeros. Regression test TestScopedSearchFindsAMinorityBay; docs/web-api.md updated.
