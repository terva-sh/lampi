---
schema: 3
id: TKT-01M3S9TWEKE9REXY3E7176JE2F
title: "Recall query: multiple terms, quoted phrases and exclusions"
type: task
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
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-09-30T13:59:59Z
updated_at: 2026-11-30T02:47:31Z
created_by:
  id: agent:claude-code/cb0b017c
  name: ""
updated_by:
  id: agent:claude-code/scoped-search-1
  name: ""
extensions: {}
---

## Description

`ftsLiteral` (`internal/recall/search.go:142-146`) quotes the whole query as one FTS5 string, so "web view" matches only those bytes in that order. The owner said rigid matching hurts. The decisions are in the parent epic, under "Matching", "Short terms" and "Zero hits".

- Split the query into terms. Every term must match within the same event (FTS5 AND of quoted strings on the trigram index). A term in `"quotes"` is matched as an exact phrase, and `-term` excludes it.
- A term under 3 characters is checked with a substring test (`instr`) on the events that the 3+ character terms matched. A query whose every term is short is refused.
- If the short-term path runs out of the 5 s read budget, the error names the cause and the fix (quote the phrase or add a term). It must not be a generic timeout.
- With zero hits, report for each term whether it matches on its own, using one `LIMIT 1` probe per term that runs only on zero hits. Return that in the result shape so the web page and MCP can both show it.
- Keep the no-temp-b-tree query plans, and update the plan assertions.
- Keep the cursor fingerprint valid across the new syntax.
- Document the syntax in `docs/web-api.md`.
- Replace the search form's one-line hint with the new syntax (`words · "exact phrase" · -exclude`) in the same PR, so the page never advertises syntax the query does not support.

Out of scope: wildcards (a later ticket if still needed), fuzzy matching, and matching a whole session.

## Acceptance criteria

- [x] web view matches an event holding both words in any order
- [x] A quoted phrase matches only the phrase, and a minus term excludes
- [x] A short term is post-filtered and an all-short query is refused
- [x] Zero hits report per-term matches in the result shape
- [x] Query plans still show no temp b-tree
- [x] The form hint shows the new syntax only once this ticket's query change ships

## Implementation plan

### Syntax (`parseQuery`, new `internal/recall/query.go`)

- Whitespace separates terms. `"…"` at the start of a term is an exact phrase that may hold spaces. An unclosed quote runs to the end, and an empty phrase is ignored.
- `-term` excludes when `term` is 3 or more characters, or is a quoted phrase (`-"exact phrase"`). A shorter `-x` (such as `-v`) and anything starting with `--` (such as `--force`) are literal terms. That keeps flags searchable, and it reconciles the epic's `go test -v` example with `-term`.
- A query needs at least one positive term of 3 or more characters; otherwise it is refused with `param: q`. At most 16 terms are allowed.

### SQL (`searchSQL`)

- Positive terms of 3 or more characters become one FTS5 expression, `("a" AND "b") NOT "c" …`. Exclusions of 3 or more characters add `NOT`. Each term goes through the existing `ftsLiteral` quoting.
- Short terms become `d.content LIKE ? ESCAPE '\'` (ASCII case-insensitive) on the rows FTS matched. Short excluded phrases become `NOT LIKE`.
- The FTS rowid walk is unchanged, so plans keep no temp b-tree, and the plan assertions cover the new forms.
- The cursor fingerprint is unchanged, since `Query` stays the raw string.

### Budget

When a query with a short term runs out of the read budget, `Search` returns `ErrQueryTooBroad`. The web layer maps it to 503 `query_too_broad`, with a hint to quote the words as one phrase or add a longer term. It is not reported as `read_unavailable`.

### Zero hits

On a first page whose SQL returned no rows and whose query has 2 or more terms, `Search` runs one `LIMIT 1` probe per positive term of 3 or more characters, with the same filters and scope. It reports `terms: [{term, phrase, excluded, matches}]` in `SearchPage`. Short and excluded terms are listed with `matches` null, meaning not probed.

### Snippet

The snippet centres on the first positive term found, long terms before short ones.

### Surfaces

- The form hint becomes `words · "exact phrase" · -exclude`, with the rules.
- The MCP search description and the `q` schema text.
- `docs/web-api.md` gets the syntax, `terms` and `query_too_broad`.

### Tests

- The parser.
- `web view` in any order, a phrase, an exclusion, the short post-filter, `-v` and `--force` as literals, and all-short refused.
- Zero-hit `terms`, scoped probes, and the too-broad mapping.
- Plans with no temp b-tree, and cursor paging under the new syntax.

## Notes

**agent:claude-code/scoped-search-1** at 2026-11-30T02:29:12Z

Implemented on `feat/search-terms`, 2026-11-30.

### Rule decided here

The epic lists both `-term` excludes and `go test -v` as a common query. A minus therefore excludes only a word of 3 or more characters, or a quoted phrase. A shorter `-x` and anything starting with `--` are literal terms. The owner can change this if they prefer a minus to always exclude.

### Code review follow-ups

- Zero-hit probes are best effort: each reads at most 20 rows within 300 ms. A probe that fails or times out leaves `matches` null and never fails the search.
- A probe counts only rows whose session is ready at that generation, as hits are.
- `Search` decides whether to probe from the filtered page, so rows dropped as stale still get a report.
- The numbered page's count query maps a short-term timeout to `query_too_broad`.
- Probe timeouts are never reported as `query_too_broad`.
- `"foo"bar` is one literal word, phrases are trimmed, and a blank phrase is ignored.
- The error panel says what a query now needs.

### Known limit

Short terms use SQLite LIKE, which folds ASCII case only. This is documented in `docs/web-api.md`. Folding in Go would break the SQL `LIMIT`.

### Behaviour change for the release notes

A query of several words used to match the exact string. It now matches the words anywhere within one event. Three existing tests quote what they meant as a phrase.

### Tests

- New: `TestParseQuery`, `TestSearchTermsPhrasesAndExclusions`, `TestSearchZeroHitsReportTerms`, `TestZeroHitTermsIgnoreStaleRows`, `TestSearchShortTermTimeoutIsTooBroad`, `TestNumberedShortTermTimeoutIsTooBroad` and `TestQueryTooBroadIsNotATimeout`.
- The page test covers the per-term list and the hint.
- Plan assertions cover the new forms.
- `go vet`, `gofmt` and `go test ./...` pass except `internal/upload` `TestAttemptRecordsTheLastError` (TKT-01M8MB5BCKS3SSRA96R8WQQXPR).

**agent:claude-code/scoped-search-1** at 2026-11-30T02:35:49Z

Second review follow-up. This supersedes the earlier note's description of 'matches null'. TermCheck now has a status field: matches, no_match, excluded, short, or unknown, where unknown means the probe did not finish. Probes also apply the DashboardSession visibility check that hits pass, and share a 1 s total budget, with each probe still limited to 20 rows within 300 ms. Other fixes: '"go test"ing' parses as one literal word; query_too_broad wraps the original error and applies only to positive short terms; the dashboard renders query_too_broad as a panel.

**agent:claude-code/scoped-search-1** at 2026-11-30T02:47:31Z

Third review follow-up. (1) The modernc SQLite driver interrupts a query on context end only during its first step (stmt.go query defers interruptOnDone), so a later rows.Next could scan past the read deadline. That was pre-existing for every search scan and is worse with LIKE. A non-deterministic SQL function, lampi_before(deadline, d.id), now runs first in WHERE whenever the context has a deadline, and fails the scan once the deadline passes; scanErr maps that to DeadlineExceeded, so query_too_broad surfaces. Each probe uses its own 300 ms deadline. (2) The count scan treats any short term, excluded ones included, as possibly too broad. (3) -"foo"bar excludes the literal word, as documented. (4) Terms split on ASCII whitespace only. (5) Search cursors are version 2, so a pre-upgrade cursor is refused. (6) An unknown term reads 'could not be checked'. Tests: TestScanDeadlineGuardEndsAScan, TestOldSearchCursorIsRefused, and new parser cases.

## Summary

Search queries are terms that all match within one event: words in any order, "exact phrases", and -exclusions of 3+ characters or quoted phrases. Short terms narrow what the long ones matched; an all-short query is refused, and a short-term timeout is query_too_broad. With no hits, terms reports which words match alone. The syntax is in the form hint, the MCP description and docs/web-api.md.
