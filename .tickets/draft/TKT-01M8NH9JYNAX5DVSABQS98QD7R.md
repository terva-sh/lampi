---
schema: 3
id: TKT-01M8NH9JYNAX5DVSABQS98QD7R
title: "tool_stats: a two-month window times out as read_unavailable"
type: bug
status: draft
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
created_at: 2026-11-30T06:11:52Z
updated_at: 2026-11-30T06:14:10Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

Found in the 2026-11-29 MCP exploration against lampi.brokkr.

- About 30 days: the call succeeded in 4.4 s.
- About two months: it failed with `read_unavailable`. The client saw the failure after about 4.5 s.

The cost grows with the window, so somewhere between one and two months it crosses the 5 s read budget (`readTimeout` in `internal/web/server.go`). The client-side 4.5 s is less than that budget, so the server-side duration is not known yet.

### Questions

- **Is it the budget?** Measure the server-side duration, for example from the request log line. Check whether the failure is the read deadline, or another error that `failure()` also maps to `read_unavailable`.
- **Where does the time go?** The per-tool totals scan `stats` rows and the tool-call rows of every session in range. Measure on a copy of the live index, made with SQLite's backup API as in the spike TKT-01M3S9TWGZBF1SCKTKTE976ABH (Spike: time grouped search and the session walk on an index copy).
- **Rollup or hint?** Is a precomputed daily rollup worth it, or is a better error enough?
- **`all: true`.** It reads every recorded time. Does it time out on the live lake today?

The current `read_unavailable` hint says "The read ran out of time. Narrow it with filters, a project or a time range." For `tool_stats` it should name the window that was asked for, and suggest a shorter `since` or a coarser `bucket`.

## Acceptance criteria

- [ ] The server-side duration and cause of the two-month failure are recorded
- [ ] A two-month tool_stats answers within the read budget, or fails with a hint that names the window and suggests a shorter since or a coarser bucket
