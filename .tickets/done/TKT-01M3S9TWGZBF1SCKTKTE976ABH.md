---
schema: 3
id: TKT-01M3S9TWGZBF1SCKTKTE976ABH
title: "Spike: time grouped search and the session walk on an index copy"
type: spike
status: done
status_reason: null
priority: normal
due_on: null
labels:
  - area/search
assignees: []
milestone: null
parent: TKT-01M3S9TCEE0TKQFGS4DSV15ZAF
origin: null
dependencies:
  - TKT-01M3S9TWEKE9REXY3E7176JE2F
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-09-30T13:59:59Z
updated_at: 2026-11-30T04:13:33Z
created_by:
  id: agent:claude-code/cb0b017c
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: Claude Code local agent
extensions: {}
---

## Description

The sessions shape and the `session=` walk both bend a rule TKT-01M3F2PGH set on purpose: query plans must not sort every match. Measure before building either. The decisions are in the parent epic, under "Two result shapes".

Measure these on a copy of the live `search.db`, never against the live lake on the dev host:

1. **Grouped query.** For a common term, a medium term and a rare term, measure the time to produce 20 sessions ordered by their latest matching event, each with up to 3 hits in transcript order and a hit count capped at 50. Try both candidates: aggregate over the FTS matches, and walk sessions newest first with a per-session probe through `docs_session(session_uid,pos)`.
2. **Session walk.** Measure the time for `session=` plus text in transcript order, and check that SQLite tests the match per row instead of sorting.
3. **Short-term post-filter.** Measure the time for a common long term plus a short term (for example "the ui").

Record the timings, query plans, index size and SQLite version in a note. Recommend whether the sessions shape can stay well under 5 s, or whether the fallback applies: grouping each page in the template.

## Acceptance criteria

- [x] Timings and plans for all three measurements are recorded in a note
- [x] A go or fallback recommendation for the sessions shape is recorded

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-30T04:13:32Z

Measured 2026-11-30 on brokkr, against a private read-only copy of the live `search.db`: `/var/tmp/lampi-spike`, made by the owner with SQLite's backup API. The lake was untouched, and no transcript text left the host. The tool used the lake's driver (modernc sqlite) and printed only timings, counts, plans and hashed session uids. Each figure is the best and worst of 3 runs; the worst includes cold page cache.

### Index

SQLite 3.53.4. The copy is 8.1 GB, with 2,796,198 docs and 2,912 sessions; the largest sessions hold 208k, 154k and 125k events.

Terms, by match count: `the` 725,358 (common), `docker` 12,734 (medium), `segfault` 45 (rare). Also counted: error 168,730, function 66,178, lampi 24,520, traceback 4,425, kubernetes 201.

### Plans

- **Per-row probe:** `SEARCH d USING COVERING INDEX docs_session (session_uid=?); SCAN fts VIRTUAL TABLE INDEX 0:=M1`. SQLite does test the match per row, through FTS5's rowid=+MATCH, rather than sorting.
- **FTS-driven:** `SCAN fts VIRTUAL TABLE INDEX 0:M1; SEARCH d USING INTEGER PRIMARY KEY (rowid=?); USE TEMP B-TREE FOR ORDER BY`. It sorts only the rows that pass the session filter.
- **Newest-first walk:** `SCAN fts VIRTUAL TABLE INDEX 192:M1; SEARCH d USING INTEGER PRIMARY KEY`, with no sort.

### 2. Session walk (`session=` plus text, transcript order, LIMIT 50), on the three largest sessions

| term | per-row probe via docs_session | FTS-driven + session filter + sort |
|---|---|---|
| the | 10–15 ms | 816 ms – 2.18 s |
| docker | 4.1 s, 30.6 s, 44.8 s | 61–182 ms |
| segfault (0 hits) | 61 s, 86 s, 93 s | 3–11 ms |

A per-row rowid=+MATCH probe costs about as much as walking the term's whole doclist, every time. So the walk is fast only when the term is so common that 50 hits arrive within a few rows. It is unusable for medium and rare terms.

The FTS-driven plan scans the term's lake-wide matches and sorts only the session's. Its worst case is 2.2 s, on the most common term measured.

### 1. Grouped (20 sessions by latest matching event, up to 3 hits each in transcript order, count capped at 50)

| term | A: aggregate GROUP BY + per-session probes | B: newest-first walk + per-session probes |
|---|---|---|
| the | 1.6 s / 31.1 s | 393–417 ms (20 sessions after 9,707 rows) |
| docker | 2 m 2 s / 2 m 5 s | 2 m 1 s (after 369 rows) |
| segfault | 1 m 13 s (16 sessions) | 1 m 12 s (after 45 rows) |

In both candidates the per-session probes, the same per-row plan as above, dominate. The newest-first walk alone, finding the 20 sessions, needs 45 to 9,707 rows.

The tool did not time the aggregate apart from its probes.

### 3. Short-term post-filter (the + ui / zq)

- **The API's keyset first page,** LIMIT 51 with the deadline guard's plan: 0–32 ms.
- **A count of every match,** which is what the dashboard's numbered pages scan: 18.1–19.0 s for `the ui` (264,268 rows) and 17.6–18.0 s for `the zq` (5,668 rows).

So the numbered page cannot count a common term within the 5 s budget. Since #274 that answers `query_too_broad` rather than hanging. Filed separately.

### Recommendation

- **`session=` (TKT-01M3S9TWQ40PY6XYSHJZQNJCSC): go,** with the FTS-driven plan: MATCH plus `d.session_uid=?` plus `ORDER BY d.pos` and a keyset cursor on pos. This sorts only one session's matches, not every match. It was 2.2 s worst on the copy, for a term in 26% of events, and tens of ms for medium and rare terms.
  - Do not use the docs_session per-row probe.
  - The epic's "no sort of every match" rule holds in spirit: the sort is bounded by the session's matches.
- **Sessions shape: fallback.** Per-session lookups cost minutes for medium and rare terms in either candidate. Build groups from the newest-first walk itself: walk at most N rows, such as a few thousand, and group the hits by session in the query layer, with hits per session taken from the walk. Do not group a 50-row page in the template; the walk already yields the 20 sessions within 45–9,707 rows for these terms.
- **Numbered page count: bound it.** Count up to a cap, and say "more available". The current unbounded count takes about 18 s for a common term on this lake.

## Summary

On the live index copy (2.8M events): the docs_session per-row FTS probe is unusable (4 to 94 s for medium and rare terms); the FTS-driven plan with a session filter and a sort of one session's matches stays at or under 2.2 s, so session= is a go on that plan. The sessions shape takes the fallback: build groups from a bounded newest-first walk, because per-session probes cost minutes. The numbered page's unbounded count (about 18 s for a common term) needs a cap.
