---
schema: 3
id: TKT-01M8MZQNA5EW2EAJQ0FH5E5RDM
title: "Flaky in CI: grok TestDiscoverAndWatch/poll sees an append as replace"
type: bug
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/adapter
  - area/ci
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T01:04:59Z
updated_at: 2026-11-30T01:04:59Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`TestDiscoverAndWatch/poll` (`internal/adapter/grok/grok_test.go:128`) failed in the GitHub release run for v0.13.0 (run 46331316771, attempt 1). The append it expected was reported as a replace:

    grok_test.go:128: append {...updates.jsonl ... Offset:0 Size:214 ... Op:replace}

The package is unchanged since v0.12.0. The test passed 20 of 20 with `-count=20` on a workstation, and the rerun of the failed job passed. The poll watcher probably compares size or mtime at a coarser granularity than the test's write, so an append within one tick can look like a rewrite.

Found while releasing v0.13.0 (TKT-01M8MYN7291F74XV4E68W403XX, "Release v0.13.0: MCP recall fixes, tag and notes"). The failure stopped the release before anything was published.
