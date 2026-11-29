---
schema: 3
id: TKT-01M8M3ADPK1MVQBP0F1QAE137P
title: Revisit structuredContent and outputSchema for MCP tools
type: spike
status: draft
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

The lake's MCP tools return their JSON only inside a text content block. No tool declares an `outputSchema`, and no result carries `structuredContent`. A client that reads typed results gets nothing typed.

This was a deliberate choice. TKT-01M3FPWCF (MCP: serve recall tools over the shared query layer) rejected `structuredContent` and `outputSchema` because the spec asks a server that sends structured content to send the same JSON in a text block as well, which doubles what reaches the agent's context. Claude Code and Codex read the text block, and the 2026-11-29 run against lampi.brokkr.local.sothr.com worked through it with all 14 tools.

### Question to answer

Is there now a client, or a planned use, that needs typed results? Things to check:

- Whether the current spec revision (2026-07-28) and the Go SDK still expect the duplicate text block, or allow `structuredContent` alone.
- Whether any client the owner uses drops or truncates a large text block that `structuredContent` would carry intact.
- What an `outputSchema` per tool would cost to keep in step with the recall result shapes, which grow fields over time.

The decision stands unless this finds a reason to change it. Record the answer on this ticket either way.
