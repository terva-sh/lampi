---
schema: 3
id: TKT-01M8M621EDZ533TXVM6C3F6H3M
title: "Release notes: query and mcp refuse a shared read token file"
type: chore
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/docs
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references:
  - ref: file:internal/cli/query.go
    path: internal/cli/query.go
claim: null
archive: null
created_at: 2026-11-29T17:36:16Z
updated_at: 2026-11-29T17:36:16Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:terva/mieli
  name: Mieli
extensions: {}
---

## Description

PR #265 (`bace2e1`) changed `readReadToken` in `internal/cli/query.go`. Every `terva-lampi query` command and `terva-lampi mcp` now refuse a read token file that group or others can read, outside Windows. The error is `read token: PATH has mode 0644, so other users can reach it; run chmod 600 PATH`.

Release notes in this repo live in the tag annotation and the forge release body, written at release time, so this ticket carries the line until the next release after v0.12.0 is cut.

Suggested line for the upgrade section:

> **Read tokens:** `query` and `mcp` now refuse a read token file that group or others can read. If you saved the token with a default umask, run `chmod 600` on it after upgrading. The agent's device token is unaffected.

## Acceptance criteria

- [ ] The next release's notes name the read token mode check and the chmod 600 fix
