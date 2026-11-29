---
schema: 3
id: TKT-01M8M3ADMVA5VG2X4YE8B2DE41
title: MCP invalid_request should name the argument that was wrong
type: task
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/server
  - area/protocol
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-29T16:48:25Z
updated_at: 2026-11-29T16:48:25Z
created_by:
  id: agent:terva/fa417de2
  name: ""
updated_by:
  id: agent:terva/fa417de2
  name: ""
extensions: {}
---

## Description

An MCP tool call with a bad argument answers `invalid_request` with one fixed hint covering text length, limits, dates and cursors. Most of the time the body does not say which argument was wrong, so an agent has to guess.

Seen on lampi.brokkr.local.sothr.com on 2026-11-29: `search` with `q: "ab"` and `search` with no arguments both returned only `{"error":"invalid_request","hint":"An argument is missing, unknown, out of range or of the wrong type. Text needs at least 3 characters unless a filter is given; ..."}`. Neither carried a `param` field.

### Where it comes from

`failure` (`internal/web/server.go:140`) adds `param` only for a `*recall.FilterError`. Everything that returns plain `recall.ErrInvalid`, `catalog.ErrSelection`, `catalog.ErrMigrationInput`, `catalog.ErrBayName` or `catalog.ErrRuleEmpty` maps to `invalid_request` with no `param`. `toolError` (`internal/web/mcp.go`) copies that body and adds the single `mcpHints["invalid_request"]` string.

### Approach

Wrap the argument errors the route parsers return in `recall.FilterError`, or a sibling that carries the parameter name, so the body names the argument and never its value. The fixed hint can stay as the general rule. A search with no text and no filter should name `q`. The web API gains the same field, because both answer with the same body.
