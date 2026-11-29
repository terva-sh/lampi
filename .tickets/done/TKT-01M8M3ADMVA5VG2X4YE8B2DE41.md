---
schema: 3
id: TKT-01M8M3ADMVA5VG2X4YE8B2DE41
title: MCP invalid_request should name the argument that was wrong
type: task
status: done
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
updated_at: 2026-11-29T23:11:07Z
created_by:
  id: agent:terva/fa417de2
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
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

## Implementation plan

Return recall.FilterError naming the parameter from the recall validators, the web route parsers, the bays selector and MCP argument decoding, so failure() sets param. Never name an argument the tool does not take. Test through MCP and the web API.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T23:11:07Z

Done 2026-11-29 on `fix/mcp-invalid-param`.

- **Where `param` comes from:** `recall` validation (search, events, excerpt, the session uid check), the web parsers (`parseSearch`, `parseEvents`, `parseExcerpt`, via a shared `checkParams`), the `bays` selector, and MCP argument decoding (a wrong type, or a missing `session_uid`) now return `FilterError` naming the parameter. `failure` already turns that into `param`.
- **What is never named:** an argument the tool does not take, since it could be anything. That precedent comes from `parseToolStats`. An unknown name is reported before anything else, and the rest go in sorted order, so a request always gets the same answer.
- **Existing gap fixed:** `SearchRequest.validate` threw away the `FilterError` from `EventFilter.Validate`, so a bad `event_type`, `harness` or `actor` had no `param` even though the code set one.
- **Code review follow-ups:** malformed `session_uid` and an empty `bays` are now named. Map-order nondeterminism is fixed. The hint and docs no longer claim that a missing `param` proves an unknown name.
- **Not changed:** a valid cursor sent with a different session's uid still names `cursor`, since either could be wrong. Bay-tool refusals (selection, migration, rule) still carry no `param`; they come from catalog errors without a field. A follow-up can name them if agents trip on them.
- **Tests:** `TestMCPInvalidRequestNamesTheArgument` has 22 cases plus 2 web API cases. 15 of the original 17 fail before the change. It also checks that no value or unknown name is echoed.
- `go vet`, `gofmt` and `go test ./...` pass except `internal/upload` `TestAttemptRecordsTheLastError` (TKT-01M8MB5BCKS3SSRA96R8WQQXPR).

## Summary

invalid_request now carries param naming the wrong, missing or repeated argument for search, read_events, copy_excerpt, the bays selector and MCP argument types, never the value or an unknown name. Bay-tool catalog refusals remain unnamed.
