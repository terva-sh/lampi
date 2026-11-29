---
schema: 3
id: TKT-01M8MB5BCKS3SSRA96R8WQQXPR
title: upload test assumes 127.0.0.1:1 refuses at once; hangs on WSL2
type: bug
status: draft
status_reason: null
priority: low
due_on: null
labels:
  - area/agent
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
created_at: 2026-11-29T19:05:28Z
updated_at: 2026-11-29T19:05:28Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`TestAttemptRecordsTheLastError` (`internal/upload/quarantine_test.go:128`) fails on main (`bace2e1`) on a WSL2 workstation, alone and under `just ci`:

    error does not name the lake: upload: POST /v1/hello: no bytes moved for 1s

The test dials `http://127.0.0.1:1` and expects a connection refused error that names the address. In this environment the dial does not get refused. It hangs until the 1s stall guard fires, and the stall error names the route but not the host. The test therefore depends on the host refusing port 1 quickly.

Found while running `just ci` for TKT-01M8M9VMNDZ5N8N8S0MF7QFZC7 (Bay-scoped search returns empty pages until older hits are reached), which does not touch `internal/upload`.

### Options

- Point the failing step at a listener the test opens and then closes, so the refusal is local and certain.
- Or make the stall error name the lake host as well, which would also help an operator reading `LastError`.
