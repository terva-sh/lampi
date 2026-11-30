---
schema: 3
id: TKT-01M8M621EDZ533TXVM6C3F6H3M
title: "Release notes: query and mcp refuse a shared read token file"
type: chore
status: done
status_reason: null
priority: normal
due_on: null
labels:
  - area/docs
assignees: []
milestone: null
parent: null
origin: null
dependencies:
  - TKT-01M8MYN7291F74XV4E68W403XX
blocks_on: none
references:
  - ref: file:internal/cli/query.go
    path: internal/cli/query.go
claim: null
archive: null
created_at: 2026-11-29T17:36:16Z
updated_at: 2026-11-30T02:47:58Z
created_by:
  id: agent:terva/mieli
  name: Mieli
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

PR #265 (`bace2e1`) changed `readReadToken` in `internal/cli/query.go`. Every `terva-lampi query` command and `terva-lampi mcp` now refuse a read token file that group or others can read, outside Windows. The error is `read token: PATH has mode 0644, so other users can reach it; run chmod 600 PATH`.

Release notes in this repo live in the tag annotation and the forge release body, written at release time, so this ticket carries the line until the next release after v0.12.0 is cut.

Suggested line for the upgrade section:

> **Read tokens:** `query` and `mcp` now refuse a read token file that group or others can read. If you saved the token with a default umask, run `chmod 600` on it after upgrading. The agent's device token is unaffected.

## Acceptance criteria

- [x] The next release's notes name the read token mode check and the chmod 600 fix

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-30T01:05:06Z

v0.13.0 (tag on e74e8c2, published 2026-11-30 on both forges) carries the line in its tag annotation and both release bodies, under Upgrade: 'Read tokens: query and mcp now refuse a read token file that group or others can read, outside Windows. If you saved the token with a default umask, run chmod 600 on it after upgrading. The agent's device token is unaffected.' Release ticket: TKT-01M8MYN7291F74XV4E68W403XX.

**agent:claude-code/scoped-search-1** at 2026-11-30T02:36:34Z

The release ticket named in the earlier note is TKT-01M8MYN7291F74XV4E68W403XX (Release v0.13.0: MCP recall fixes, tag and notes).

**agent:claude-code/scoped-search-1** at 2026-11-30T02:47:58Z

History: on 2026-11-30, while closing this ticket, the agent ran status ready, claim, status in-progress, then ac, summary, status done and release. The owner's request to cut v0.13.0 authorized that promotion. All the steps landed in one commit, so the file history shows only the final done state with the claim released.

## Summary

The v0.13.0 release notes, in the tag annotation and both forge release bodies, name the read token mode check and the chmod 600 fix.
