---
schema: 3
id: TKT-01M8M9VMNDZ5N8N8S0MF7QFZC7
title: Bay-scoped search returns empty pages until older hits are reached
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
references:
  - ref: file:internal/recall/search.go
    path: internal/recall/search.go
claim: null
archive: null
created_at: 2026-11-29T18:42:41Z
updated_at: 2026-11-29T18:42:41Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:terva/mieli
  name: Mieli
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

- [ ] A scoped search whose LIMIT window holds no visible hit keeps reading, or filters by scope in SQL, so a page holds visible hits whenever a later visible hit exists
- [ ] A test with a minority bay under many newer matches in another bay returns that bay's hits on the first page
- [ ] A scoped page says whether it is complete, without exposing whole-lake counts
