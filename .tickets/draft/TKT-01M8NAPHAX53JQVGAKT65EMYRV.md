---
schema: 3
id: TKT-01M8NAPHAX53JQVGAKT65EMYRV
title: "Transcript viewer: keep the reader's place in a live, growing session"
type: task
status: draft
status_reason: null
priority: normal
due_on: null
labels:
  - area/server
  - area/normalize
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-11-30T04:16:37Z
updated_at: 2026-11-30T04:16:37Z
created_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

The owner asked on 2026-11-30 for a better experience reading the transcript of a live session, one that is still receiving updates.

### How it behaves today

- `/sessions/{uid}/transcript` shows 100 events a page, pinned to the generation that was published when the page opened. Its paging links and event links carry that generation (`internal/web/pages.go` `transcriptPage`; `docs/web-dashboard.md`, Transcripts and Pagination).
- The transcript view does not poll. Its refresh bar says "This page stays still while you read." Overview, Sessions, Activity and Usage poll every 25 seconds.
- A live session keeps uploading. Each accepted head update queues normalization, which publishes a new generation. From then on, the reader's next page, earlier page, or a reload of an event link answers `409` "a newer generation replaced it", with a link back to the current view. The reader loses their place and has to find it again.
- Nothing tells the reader that the session grew while they read. The only way to see new events is to reload and page to the end.
- A tail-following reader, such as someone watching an agent work or an agent reading its own past session, gets the stale answer on every page turn.

### What a better experience needs

These are the outcomes. The design is open.

- **Keep the reader's place.** When the session grows, the next and earlier pages continue from where the reader was, as long as the events they were reading are unchanged in the new generation. This is the common case: the session only appended.
- **Say that it grew.** The page says something like "N new events since you opened this", and offers a way to see them without losing the current position.
- **Follow mode.** An opt-in way to stay at the end of a live session and see new events arrive. It is polite: paused when the tab is hidden, like the other polling views, and cheap on the lake.
- **Still say when content changed.** Generation pinning is a safety property: a link never shows different content at the same position. When the new generation changed or dropped events the reader was looking at (a rewrite, compaction, or a Cursor or OpenCode export rewritten), the page must still say so plainly, not slide silently to new content.
- **Live is visible.** A session that is still receiving updates is marked live in the header, for example with its last update time, so the reader knows to expect growth.
- **Same behaviour in the API and MCP.** The same continuity applies to the events API and to `read_events`, whose cursors today fail with `generation_changed` when a session grows mid-read.

### Constraints and related work

- **Continuity needs append identity.** Whether an event in generation N+1 is the same event at the same position as in generation N is what TKT-01M56M4CD83MDCQ14FGHB7MNBR (Normalize: define durable append identity and checkpoint contract) defines. That contract, or a narrower check such as an unchanged prefix with a matching head hash at the reader's position, is the likely basis for keeping the place.
- **The search index already keeps rows** across generations for unchanged events (TKT-01M3NENNN8). The same evidence may serve the viewer.
- **Nothing may mix generations within one page.** The rule that "every page holds one generation" stays.
- **JavaScript-free reading must keep working.** Follow mode can need JavaScript, but keeping the place and the "it grew" notice should work on plain reloads.

## Acceptance criteria

- [ ] Paging through a session that grows by appending continues from the reader's position instead of answering stale
- [ ] The page says how many events arrived since it opened and how to see them
- [ ] An opt-in follow mode shows new events at the end, paused while the tab is hidden
- [ ] A generation that changed events the reader was viewing is still reported plainly
- [ ] The events API and read_events continue across appended generations the same way
