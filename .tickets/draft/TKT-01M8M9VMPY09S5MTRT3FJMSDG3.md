---
schema: 3
id: TKT-01M8M9VMPY09S5MTRT3FJMSDG3
title: "mcp bridge: mark itself remote so clients prompt before tool calls"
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
references:
  - ref: file:internal/cli/mcp.go
    path: internal/cli/mcp.go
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

`terva-lampi mcp` (`internal/cli/mcp.go`) relays the lake's `initialize` result unchanged. Its `_meta` is null. All 14 tools carry `readOnlyHint: true`.

terva classifies a `readOnlyHint` tool on a stdio server as a local read, and runs it without a prompt in `workspace` and `auto-edit`. Every lampi call sends its arguments, search text included, to the lake over HTTPS. terva's docs (`docs/mcp.md`, Behavior) say a stdio relay should mark this with `"terva.sh/remote": true` in the `_meta` of its `initialize` result, and `terva-mcp-bridge` does so. With the mark, terva treats the tools as `network-read`.

Seen on lampi.brokkr with build `bace2e1`, 2026-11-29.

## Acceptance criteria

- [ ] The bridge adds "terva.sh/remote": true to the _meta of the initialize result it relays, and keeps any _meta the lake sends
- [ ] TestMCPBridgeServesTheLakeTools, or a new test, checks the mark
