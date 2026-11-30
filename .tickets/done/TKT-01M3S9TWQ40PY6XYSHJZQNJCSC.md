---
schema: 3
id: TKT-01M3S9TWQ40PY6XYSHJZQNJCSC
title: "Recall query: session filter in transcript order"
type: task
status: done
status_reason: null
priority: normal
due_on: null
labels:
  - area/search
assignees: []
milestone: null
parent: TKT-01M3S9TCEE0TKQFGS4DSV15ZAF
origin: null
dependencies:
  - TKT-01M3S9TWGZBF1SCKTKTE976ABH
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-09-30T13:59:59Z
updated_at: 2026-11-30T05:30:59Z
created_by:
  id: agent:claude-code/cb0b017c
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

"Show all N in this session" from the grouped view lands on the events shape filtered to one session. The query layer has no session filter today: `parseSearch` rejects any parameter it does not know (`internal/web/server.go:396-404`). The decisions are in the parent epic, under "Order and count in the events shape".

- Add a `session=` parameter to the query layer. It is shared by the web API, the page and MCP, and composes with the text and the other filters.
- With `session=`, return hits in transcript order, earliest first, walking `docs_session(session_uid,pos)`. The spike must confirm the plan does not sort every match.
- Without it, keep the current order, and label it "most recently indexed first" on the page.
- No total count. The page says "50 shown, more available".

## Acceptance criteria

- [x] The session filter works in the API, the page and the shared layer
- [x] With a session filter, hits come in transcript order without sorting every match

## Implementation plan

Per the spike TKT-01M3S9TWGZBF1SCKTKTE976ABH, this does not walk `docs_session` with a per-row FTS probe, which measured 4–94 s for medium and rare terms.

- **With text,** FTS5 drives. The session is a filter written as `+d.session_uid=?`, so it cannot become an index choice. The query orders by `d.pos` and keyset-pages after a position, which sorts only that session's matches.
- **Without text** (an event filter plus a session), `docs d INDEXED BY docs_session` walks in position order with no sort.
- **Surfaces:** `SearchRequest.Session`, the web parameter `session`, and the MCP `search` argument `session`.
- **Scope:** a session outside the scope is `not_found`.
- **Cursors** gain `After` (a position). The fingerprint binds the session, so a cursor cannot cross sessions or modes.
- **Dashboard:** with a session, it pages forward with no count, shows "More available", labels the order, and offers "Search all sessions". Each hit of an unlimited search links to "More in this session".

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-30T04:24:56Z

Implemented on `feat/search-session`, 2026-11-30.

### Shipped SQL on the live index copy

The query is the generated one, including the `indexed` join and the deadline guard, run on brokkr against `/var/tmp/lampi-spike/search.db` (2.8M events), on the three largest sessions (208k, 154k and 125k events), LIMIT 51.

Plan: `SCAN fts VIRTUAL TABLE INDEX 0:M1; SEARCH d USING INTEGER PRIMARY KEY; SEARCH i USING INDEX sqlite_autoindex_indexed_1; USE TEMP B-TREE FOR ORDER BY`.

| term | time |
|---|---|
| the (725k matches lake-wide) | 943–969 ms best; one cold run at 3.77 s |
| docker | 56–82 ms |
| segfault | 2–4 ms |

All are under the 5 s budget. The cost follows the term's lake-wide match count, not the session's size.

### Tests

- `TestSearchWithinOneSession`: transcript order with paging, event filter only, scope (`not_found`), a bad uid naming `session`, cursors that cannot cross sessions, the plans (FTS-driven with text, `docs_session` with no sort without), zero-hit terms within a session, and the numbered path.
- `TestSearchPageWithinOneSession`: the labels, "More in this session", the forward pager, transcript order on the page, and 404 for an unknown session.
- `go vet`, `gofmt` and `go test ./...` pass except `internal/upload` `TestAttemptRecordsTheLastError` (TKT-01M8MB5BCKS3SSRA96R8WQQXPR, "upload test assumes 127.0.0.1:1 refuses at once; hangs on WSL2").

**agent:claude-code/scoped-search-1** at 2026-11-30T04:33:21Z

Review follow-up (64d6147). The search form carries session as a hidden field. A session search's timeout with text is query_too_broad. The scope check runs before coverage, and coverage counts the one session. session_uid is accepted as an alias for session, but not both at once. The forward pager shows 'N shown, more available' and a First link. Left for later: choosing the plan by term frequency, docs_session for a term so common that 50 hits sit near the start of the session, which measured 10–15 ms for 'the', against FTS-driven for everything else. That needs a cheap frequency estimate, and today's worst case (about 1 s warm, 3.8 s cold) fits the budget.

**agent:claude-code/scoped-search-1** at 2026-11-30T04:54:18Z

This note supersedes the plan's line naming the MCP argument 'session'. The MCP search tool's argument is session_uid, and the tool refuses 'session', so its audit line always names the session. The web route takes 'session' or 'session_uid', not both; an empty value is refused. Fourth review follow-up: a session not ready, or not yet indexed at its published generation, answers an empty first page whose coverage says so, with no cursor. Before, the page offered a Next whose page could only fail. The page reads 'This session is not searchable yet'.

**agent:claude-code/scoped-search-1** at 2026-11-30T05:06:56Z

Fifth review follow-up. If a session moves to a new generation between the coverage check and the hit filter, a session page whose rows were dropped now answers the not-searchable page, or generation_changed if the new generation is already indexed, never a cursor bound to the old generation. That race has no deterministic test; the branch is a few lines and covered by reasoning. The generation_changed hint fits tools without gen. The query_too_broad hint adds 'the lake may be busy: try again shortly'. Keeping the mapping was deliberate: a session search's sort puts its whole cost in the driver's first step, which is interrupted without the guard's marker. The session banner shows only a well-formed ASCII uid, and the changed and unreadable panels key on the parsed request.

**agent:claude-code/scoped-search-1** at 2026-11-30T05:19:57Z

Sixth and seventh review follow-ups. This note supersedes the earlier ones on two points. First, the forward pager's wording is 'N on this page, more available', not 'N shown', because the count is per page and 'shown' read as a running total. Second, a session's coverage counts it indexed when its index matches the published generation, the same test as sessionSearchable and the hit filter, so a head that lags within one generation still searches and is not reported behind. A failed generation reports failed_sessions 1, and the dashboard shows 'not searchable yet' for it as well as for behind. Still declined: reporting query_too_broad for a session search only when the scan guard fires. The sort puts the whole scan in the driver's first step, which the guard cannot mark, so the error would never appear; the hint says a busy lake may be the cause.

**agent:claude-code/scoped-search-1** at 2026-11-30T05:30:59Z

Eighth review: no important findings. It confirmed the plans, cursors, generation guards, scope and MCP handling. Fixed from its minor findings: a first page that loses its rows to a reindex now reads once more when the new generation is already indexed; a next page whose session was purged or left the scope is not_found, not 409; a session still normalizing counts as ready and behind, so behind stays part of ready; the restart and all-sessions links drop limit and the duplicate session alias. Declined, with reasons recorded earlier: narrowing query_too_broad for session searches, and naming session_uid in the shared layer, since parseSearch already reports the name the caller used.

## Summary

session= limits a search to one session in transcript order, shared by the query layer, web API, dashboard and MCP. Text uses an FTS-driven plan that sorts only that session's matches (up to about 1 s, 3.8 s cold worst, on the live copy); without text it walks docs_session. Paging is forward by position with no count.
