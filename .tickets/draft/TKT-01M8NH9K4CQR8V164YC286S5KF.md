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
updated_at: 2026-11-30T06:14:11Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

The 2026-11-29 MCP exploration against lampi.brokkr worked through the recall tools on real questions. `preview_bay_migration`, `recommend_bays` and `preview_bay_rule` were called at most briefly: `recommend_bays` and `preview_bay_rule` appear in that run's `as_of` comparison (TKT-01M8M3ADK438J1M70T9W1GXWQB, recommend_bays reports as_of in local time, not UTC). None of the three was tried on realistic input through MCP with an agent's read token.

These three are read-only previews. Their unit and handler tests pass.

### Do

- Call each through `terva-lampi mcp` with the owner's read token, on realistic input:
  - a frozen `select_sessions` cohort;
  - a mapping that matches the Vuoro review worktrees;
  - a rule preview for a known prefix.
- Check:
  - results are bounded and an agent can follow them;
  - refusals carry a useful `param` and hint;
  - nothing changes membership.
- File what turns up.

### Constraints

No membership, rule or grant change without the owner's approval. Never paste a preview's session lists into a ticket; record counts.

## Acceptance criteria

- [ ] Each of the three previews is called live on realistic input, and its counts and behaviour are recorded
- [ ] Problems found are filed as tickets, and no membership, rule or grant changes
