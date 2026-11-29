---
schema: 3
id: TKT-01M8M9VMPY09S5MTRT3FJMSDG3
title: "mcp bridge: mark itself remote so clients prompt before tool calls"
type: task
status: done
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
updated_at: 2026-11-29T20:02:44Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`terva-lampi mcp` (`internal/cli/mcp.go`) relays the lake's `initialize` result unchanged. Its `_meta` is null. All 14 tools carry `readOnlyHint: true`.

terva classifies a `readOnlyHint` tool on a stdio server as a local read, and runs it without a prompt in `workspace` and `auto-edit`. Every lampi call sends its arguments, search text included, to the lake over HTTPS. terva's docs (`docs/mcp.md`, Behavior) say a stdio relay should mark this with `"terva.sh/remote": true` in the `_meta` of its `initialize` result, and `terva-mcp-bridge` does so. With the mark, terva treats the tools as `network-read`.

Seen on lampi.brokkr with build `bace2e1`, 2026-11-29.

## Acceptance criteria

- [x] The bridge adds "terva.sh/remote": true to the _meta of the initialize result it relays, and keeps any _meta the lake sends
- [x] TestMCPBridgeServesTheLakeTools, or a new test, checks the mark

## Implementation plan

`markRemote` in `internal/cli/mcp.go` runs on the reply to `initialize` and to `server/discover`, because a per-request-metadata client never sends `initialize`. It mirrors terva-mcp-bridge's `markRemote`.

- It keeps every top-level, result and `_meta` key the lake sent.
- It drops `_meta` keys that differ from `terva.sh/remote` only in case, then sets the exact key to `true`. A `_meta` that is not an object is replaced.
- An error reply passes through unchanged, including one that carries `result: null`.
- It refuses, with a JSON-RPC error to the client, a result that is not an object, and any `result` or `error` member spelled in another case. A Go client would read such a member as the result, and relaying it unmarked would fail open.
- Re-encoding leaves `<`, `>` and `&` unescaped.

Tests: `TestMCPBridgeServesTheLakeTools` checks the `initialize` mark, and that `tools/list` has none. `TestMCPBridgeMirrorsPerRequestMetadata` checks the `server/discover` mark. `TestMarkRemote` covers key preservation, look-alikes, error pass-through, refusals and escaping. Docs: `docs/cli.md`.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T20:02:44Z

Evidence 2026-11-29: the initialize and server/discover mark checks fail with the markRemote call disabled and pass with it. A code review found that a case-variant "Result" member could slip the mark past a Go client; such replies are now refused, and TestMarkRemote covers it. go vet, gofmt and go test ./... pass except internal/upload TestAttemptRecordsTheLastError, which fails on main in WSL2 (TKT-01M8MB5BCKS3SSRA96R8WQQXPR).

## Summary

terva-lampi mcp marks its initialize and server/discover results with _meta "terva.sh/remote": true, keeping the lake's other _meta keys, so terva asks before running lampi's read-only tools. Replies that cannot be marked safely are refused.
