---
schema: 3
id: TKT-01M8M9VMRFCHGG2PTB9T8W8Z8B
title: "read_events: bound one result by bytes, not only by event count"
type: task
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

`read_events` with `limit: 200` on codex session `01M6F54EBG4HCN4AA5YRST7ZSA` returned 1,046,814 bytes of text in one MCP result. That was 194 events, the largest 36 KB. `limit: 5` around a search hit already returned 22.7 KB.

terva caps one MCP result at 50 KiB and spills the rest to a temp file. Claude Code and Codex have similar limits. An agent that asks for a reasonable 200 events therefore gets a file to page through, not context. `copy_excerpt` already stops at `ExcerptBytes` (512 KiB) and says "size limit reached". `read_events` has no equivalent an agent can set.

Seen on lampi.brokkr with build `bace2e1`, 2026-11-29.

## Acceptance criteria

- [ ] read_events accepts a byte budget (or applies a default one suited to agent context) and stops at an event boundary with a cursor to continue
- [ ] The tool description tells an agent to start small and follow next_cursor
