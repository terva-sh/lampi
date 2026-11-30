---
schema: 3
id: TKT-01M8NH9K4CQR8V164YC286S5KF
title: Exercise the bay preview MCP tools live with an agent read token
type: task
status: draft
status_reason: null
priority: low
due_on: null
labels:
  - area/catalog
  - area/search
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T06:11:53Z
updated_at: 2026-11-30T06:11:53Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

The 2026-11-29 MCP exploration exercised 12 of the then 14 tools against lampi.brokkr, but not `preview_bay_migration`, `recommend_bays` or `preview_bay_rule`. These are read-only previews. Their unit and handler tests pass, but nobody has called them through MCP on the live lake with an agent's read token.

### Do

- Call each through `terva-lampi mcp` with the owner's read token, on realistic input: a frozen `select_sessions` cohort, a mapping that matches the Vuoro review worktrees, and a rule preview for a known prefix.
- Check that the results are bounded and understandable to an agent, that refusals carry a useful `param` and hint, and that nothing changes membership. All three are previews.
- File what turns up.

### Constraints

No membership, rule or grant change without the owner's approval. Never paste a preview's session lists into a ticket; record counts.
