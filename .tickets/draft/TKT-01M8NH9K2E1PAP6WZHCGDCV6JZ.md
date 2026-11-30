---
schema: 3
id: TKT-01M8NH9K2E1PAP6WZHCGDCV6JZ
title: MCP tool definitions cost ~25 KB of context per session; trim them
type: task
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/protocol
  - area/search
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T06:11:53Z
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

Measured 2026-11-30: the 14 MCP tool definitions encode to 24,696 bytes (`json.Marshal(mcpTools)` in `internal/web`). A client puts them into the model's context in every session where the lampi server is enabled, before any call. That is roughly 6,000 tokens per session.

### Questions

- **What can go?** Which descriptions repeat what the schema already says, or explain details an agent rarely needs? The bay tools (`select_sessions`, `preview_bay_migration`, `preview_bay_rule`, `recommend_bays`) are long and rarely used.
- **Where can detail move?** Can rarely used detail go into the `instructions` text, or into the `hint` of the error an agent sees when it gets something wrong?
- **Opt-in bay tools?** Would splitting the bay tools into a separate, opt-in set help? For example, a server flag, or a second token permission.

## Acceptance criteria

- [ ] The encoded tool definitions shrink, against a target set after the audit
- [ ] A test pins the encoded size so it does not creep back
- [ ] The recall calls from the 2026-11-29 exploration still succeed with the trimmed definitions
