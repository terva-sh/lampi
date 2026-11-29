---
schema: 3
id: TKT-01M8M3ADPK1MVQBP0F1QAE137P
title: Revisit structuredContent and outputSchema for MCP tools
type: spike
status: done
status_reason: null
priority: low
due_on: null
labels:
  - area/protocol
  - question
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
updated_at: 2026-11-29T23:15:56Z
created_by:
  id: agent:terva/fa417de2
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

The lake's MCP tools return their JSON only inside a text content block. No tool declares an `outputSchema`, and no result carries `structuredContent`. A client that reads typed results gets nothing typed.

This was a deliberate choice. TKT-01M3FPWCF (MCP: serve recall tools over the shared query layer) rejected `structuredContent` and `outputSchema` because the spec asks a server that sends structured content to send the same JSON in a text block as well, which doubles what reaches the agent's context. Claude Code and Codex read the text block, and the 2026-11-29 run against lampi.brokkr.local.sothr.com worked through it with all 14 tools.

### Question to answer

Is there now a client, or a planned use, that needs typed results? Things to check:

- Whether the current spec revision (2026-07-28) and the Go SDK still expect the duplicate text block, or allow `structuredContent` alone.
- Whether any client the owner uses drops or truncates a large text block that `structuredContent` would carry intact.
- What an `outputSchema` per tool would cost to keep in step with the recall result shapes, which grow fields over time.

The decision stands unless this finds a reason to change it. Record the answer on this ticket either way.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T23:15:56Z

### Answer, 2026-11-29: keep the decision

Keep returning each tool's JSON as one text block, with no `structuredContent` and no `outputSchema`. Nothing found here outweighs the cost.

### Spec and SDK

- The current spec revision, 2026-07-28 (server/tools, Structured Content), still says: "For backwards compatibility, a tool that returns structured content SHOULD also return the serialized JSON in a TextContent block." It now allows any JSON value, per SEP-2106, but it does not drop the duplicate.
- The Go SDK lampi uses, `github.com/modelcontextprotocol/go-sdk` v1.8.0, fills `Content` with the JSON text whenever a typed handler sets `StructuredContent` and leaves `Content` empty (`mcp/server.go`). Its docs describe both blocks as always going together.
- So structured results still mean two copies of every result on the wire.

### Clients

- **terva** (the owner's client) passes only the text blocks to the model. It keeps `structuredContent`, up to 1 MiB, for the scripting tool's `callResult()` (`packages/agent/mcp/manager.go`, behind `terva_scripting`, which release builds include). It caps text at 50 KiB (`resultcap.MaxBytes`) and spills the rest to a file, and scripts read that capped text.
- So in terva, structured content would not double the model's context. It would let a script read a lampi result over 50 KiB intact. That is the one concrete benefit found.
- Since #269, `read_events` defaults to 32 KiB per page, so that benefit now applies mainly to a large `search` page or `tool_stats`.
- **Claude Code and Codex:** not checked in this spike. Whether they show both blocks to the model, and so double the context, is unknown. That uncertainty is the reason to keep the decision.

### Cost of `outputSchema`

- Schemas inferred from the Go result types with `jsonschema.For` (`google/jsonschema-go`, already an indirect dependency) would track new fields automatically, so keeping them in step costs little.
- But they add size to every `tools/list`. The 14 tools are 24,696 bytes today. Bare inferred schemas for six of them add 12,692 bytes (+51%):

  | Tool | Bytes |
  |---|---|
  | `search` | 1,368 |
  | `read_events` | 3,029 |
  | `copy_excerpt` | 371 |
  | `tool_stats` | 5,643 |
  | `diagnose_lake` | 1,064 |
  | `diagnose_session` | 1,217 |

- Those schemas carry no descriptions, and the normalized event's `extra` is open-ended, so they would type little of what matters.
- A client that puts tool definitions in the model's context pays that cost in every session.

### Revisit when

- An agent workflow in terva scripts over lampi results larger than 50 KiB. Then add `structuredContent` alone to those tools, without `outputSchema`.
- Or Claude Code or Codex is confirmed to show the model only one of the two blocks.

## Summary

Decision kept: no structuredContent or outputSchema. Spec 2026-07-28 and go-sdk v1.8.0 still duplicate structured results as text. terva shows only the text to the model and would gain only script access to results over 50 KiB. Inferred output schemas would add about 51% to tools/list for six tools. Revisit if terva scripts over large lampi results, or if Claude Code or Codex are shown to send one block.
