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
references:
  - ref: ticket:TKT-01M8MYN7291F74XV4E68W403XX
    path: null
claim: null
archive: null
created_at: 2026-11-30T01:04:59Z
updated_at: 2026-11-30T02:47:58Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

`TestDiscoverAndWatch/poll` (`internal/adapter/grok/grok_test.go:128`) failed in the GitHub release run for v0.13.0 (run 46331316771, attempt 1). The test expected an append and got a replace:

    grok_test.go:128: append {...updates.jsonl ... Offset:0 Size:214 ... Op:replace}

The package is unchanged since v0.12.0. The test passed 20 of 20 with `-count=20` on a workstation, and the rerun of the failed job passed.

### Where a replace comes from

In `observeLocked` (`internal/watch/watch.go`, around line 600), a change is reported as `OpReplace` in two ways.

- **`replaced` is true.** That happens when `reset` is set, or when the file's device or inode changed. `reset` is set by the debounce note when it saw a smaller size than the cursor (`n.minSize < cur.size`, around line 533), or by `markReset`.
- **The size equals the cursor's and only the mtime differs.**

A grown file whose size is larger than the cursor's is an append unless `replaced` is true. So the failure means one of three things, and this ticket has not checked which:

- the poll debounce recorded a smaller size, or called `markReset`, during the test's write;
- the file's identity changed;
- the cursor already held the appended size of 214 when the poll compared it. That would mean the first poll observed the file after the append, racing `waitTracked`, and then reported an mtime-only difference.

Every replace reports offset 0, so the offset does not tell these apart.

Found while releasing v0.13.0 (TKT-01M8MYN7291F74XV4E68W403XX, "Release v0.13.0: MCP recall fixes, tag and notes"). The failure stopped the release before anything was published.
