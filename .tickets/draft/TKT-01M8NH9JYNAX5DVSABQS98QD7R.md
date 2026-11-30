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
updated_at: 2026-11-30T06:11:52Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

Found in the 2026-11-29 MCP exploration against lampi.brokkr. The handoff for that run is `~/.local/state/terva/handoffs/2026-11-29-lampi-mcp-findings.md` on the owner's workstation.

`tool_stats` failed with `read_unavailable` after about 4.5 s for a window of about two months. About 30 days succeeded in 4.4 s, so the cost grows with the window and crosses the 5 s read budget somewhere between one and two months.

### Questions

- Where does the time go? The per-tool totals scan `stats` rows and the tool-call rows of every session in range. Measure on the live index copy (the spike's copy in `/var/tmp/lampi-spike` on brokkr, while it exists).
- Is a precomputed daily rollup worth it, or is a clearer error enough? The error could say how far the read got and suggest a shorter range or `bucket`.
- `all: true` reads every recorded time. Does it time out on the live lake today?

### Acceptance

A two-month `tool_stats` either answers within the budget, or fails with a hint that names the window as the cause and suggests a narrower one. It should not fail with a generic `read_unavailable`.
