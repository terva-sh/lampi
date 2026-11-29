---
schema: 3
id: TKT-01M8M9VMRFCHGG2PTB9T8W8Z8B
title: "read_events: bound one result by bytes, not only by event count"
type: task
status: done
status_reason: null
priority: normal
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
created_at: 2026-11-29T18:42:41Z
updated_at: 2026-11-29T21:02:52Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`read_events` with `limit: 200` on codex session `01M6F54EBG4HCN4AA5YRST7ZSA` returned 1,046,814 bytes of text in one MCP result. That was 194 events, the largest 36 KB. `limit: 5` around a search hit already returned 22.7 KB.

terva caps one MCP result at 50 KiB and spills the rest to a temp file. Claude Code and Codex have similar limits. An agent that asks for a reasonable 200 events therefore gets a file to page through, not context. `copy_excerpt` already stops at `ExcerptBytes` (512 KiB) and says "size limit reached". `read_events` has no equivalent an agent can set.

Seen on lampi.brokkr with build `bace2e1`, 2026-11-29.

## Acceptance criteria

- [x] read_events accepts a byte budget (or applies a default one suited to agent context) and stops at an event boundary with a cursor to continue
- [x] The tool description tells an agent to start small and follow next_cursor

## Implementation plan

`recall.Events` already stops a page at an event boundary once its encoded items pass `PageBytes` (1 MiB), with a cursor to continue. Make that budget a per-request setting instead of adding a new mechanism.

- `recall.EventRequest.MaxBytes`: 0 keeps `PageBytes`, and any other value runs from `EventMinBytes` (1 KiB) to `PageBytes`. A page still holds at least one event, so one large event can exceed the budget. That event is bounded by the existing 32 KiB content preview and 16 KiB extra caps.
- `EventPage.ByteLimitReached` (`byte_limit_reached`) is true when the budget, not `limit` or the end, stopped the page.
- The web route `/sessions/{uid}/events` accepts `max_bytes`. The browser and the numbered navigation keep 1 MiB.
- The MCP tool `read_events` defaults `max_bytes` to 32 KiB, below terva's 50 KiB result cap, and advertises `max_bytes` up to 1 MiB. Its description says to start small and follow `next_cursor`.
- Tests: recall paging under a small budget (no event lost or repeated, flag set, at least one event); parser bounds; an MCP read_events call without max_bytes stays under the default.
- Docs: `docs/web-api.md` (route parameter, page field, the MCP default).

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T21:02:52Z

Evidence, 2026-11-29. This note supersedes the plan on three points: the MCP default limit, single-event fitting, and `prev_from`.

- **Default limit:** a code review found the description said "start small" while the schema defaulted to 100. MCP `read_events` now defaults `limit` to 20 as well as `max_bytes` to 32 KiB, and the schema says so.
- **Single events:** the always-one-event rule let a single event far exceed the budget, because escaping can make 32 KiB of text about 6× larger in JSON. `fitItem` now cuts the first event's text to fit, by encoded size, and drops `extra` only when the text alone cannot make room, flagging each.
- **`prev_from`:** it stays `limit` events back, and is now documented that way. A page read from there can stop early under a budget, and its `next_cursor` continues. An exact previous start would need a scan from the session's start.
- **Existing bug fixed:** a page the byte cap stopped just before the session's last event reported `end: true` and lost that event, because the peek for EOF ran after the unfitted line was already read. This was reachable with the 1 MiB cap. `TestEventsStopAtAByteBudget` caught it.
- **Tests:**
  - `TestEventsStopAtAByteBudget` pages 60 events, including a 40 KiB one and an escape-heavy one, under 8 KiB. It checks there are no gaps or repeats, that no page passes the budget, and that cut events are flagged.
  - `TestFitItemCutsTextThenExtra`.
  - `TestMCPReadEventsDefaultsToAContextSizedPage` covers the default size, cursor continuity, a larger budget, MCP and web parity with `max_bytes`, bad values, the web default, and that the transcript page refuses `max_bytes`.
- `go vet`, `gofmt` and `go test ./...` pass except `internal/upload` `TestAttemptRecordsTheLastError`, which fails on main in WSL2 (TKT-01M8MB5BCKS3SSRA96R8WQQXPR).

## Summary

read_events takes max_bytes (1 KiB to 1 MiB; the web route defaults to 1 MiB, MCP to 32 KiB with limit 20) and reports byte_limit_reached. A single event over the budget is cut to fit. Fixed a lost last event when the byte cap stopped a page just before it.
