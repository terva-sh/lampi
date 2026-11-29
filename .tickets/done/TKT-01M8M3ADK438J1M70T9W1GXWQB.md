---
schema: 3
id: TKT-01M8M3ADK438J1M70T9W1GXWQB
title: recommend_bays reports as_of in local time, not UTC
type: bug
status: done
status_reason: null
priority: low
due_on: null
labels:
  - area/server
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
updated_at: 2026-11-29T22:56:15Z
created_by:
  id: agent:terva/fa417de2
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`recommend_bays` reports `as_of` in the lake host's local time. Every other MCP tool and read route reports UTC with a `Z` suffix.

Seen on lampi.brokkr.local.sothr.com on 2026-11-29: `recommend_bays` returned `"as_of":"2026-11-29T08:23:06.650308757-06:00"` while `list_bays`, `search` and `preview_bay_rule` in the same run returned `...Z`.

### Cause

`internal/web/bay_doctor.go:37` passes `s.now()` to `baydoctor.Recommend`, which stores it unchanged as `Report.AsOf` (`internal/baydoctor/doctor.go:211`). The other tools convert to UTC before they encode. The same report goes to `POST /api/read/v1/recommend-bays` and `terva-lampi query recommend-bays`, so all three show the offset.

### Fix

Convert to UTC where the report takes the time, so every caller of `baydoctor.Recommend` gets it. Check whether the report's ignore-entry expiry comparison depends on the location; it should not.

## Implementation plan

Set Report.AsOf to now.UTC() in baydoctor.Evaluate, which Recommend and every caller (web, read API, CLI, organize page) go through. Ignore expiry compares instants with After, so location does not matter; a test proves a UTC Until still applies to and expires against a local now.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-29T22:56:15Z

TestReportTimeIsUTC failed before the change (as_of 2026-11-29T08:23:06-06:00) and passes after it (2026-11-29T14:23:06Z). The ignore expiry checks pass with a UTC Until and a CST now. go test ./internal/baydoctor passes.

## Summary

baydoctor.Evaluate reports as_of in UTC, so recommend_bays, POST /api/read/v1/recommend-bays and terva-lampi query recommend-bays match every other read.
