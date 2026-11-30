---
schema: 3
id: TKT-01M8NH9K0JKMQE1FNHC6QBNN64
title: "MCP guidance: find a repository's sessions by project, not cwd_prefix"
type: task
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/search
  - area/docs
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T06:11:52Z
updated_at: 2026-11-30T06:11:52Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

Found in the 2026-11-29 MCP exploration against lampi.brokkr.

`list_sessions` with `cwd_prefix` found 5 lampi sessions, while `project` found 34. Agents work in git worktrees under other paths (`.t3/worktrees`, `vuoro/worktrees` and the like). Those sessions share the repository's project id, but not the checkout's directory. An agent that narrows by directory, which is the natural first guess, misses most of a project's history and does not know it.

### Fix

Steer agents in the tool descriptions and the server instructions (`internal/web/mcp.go`):

- `project`, by the `project_id` a hit or session carries, is the way to find one repository's sessions across machines and worktrees;
- `cwd_prefix` is for a directory tree.

Check `docs/reading-the-lake.md` says the same. TKT-01M6F9CM9YTMC0C0F67A51HH1J (Search and Usage: filter by remote, folder and machine) covers adding remote and folder filters to search; this ticket is the guidance only.
