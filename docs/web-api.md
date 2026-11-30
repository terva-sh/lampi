# Browser API

Reference for the routes behind the browser dashboard. To turn the dashboard on,
see [web-dashboard.md](web-dashboard.md). Back to the
[documentation index](README.md).

The optional browser interface is enabled by `serve --web-config PATH`. It
requires OIDC viewer membership and a browser session. Device bearer tokens
cannot authorize it; browser cookies cannot authorize `/v1`. Without web config,
these routes do not exist. `/v1` and `/healthz` retain their original contracts.

All reads are GET, return JSON and `Cache-Control: no-store`, and have a five-second
catalog-query budget. Unauthenticated reads return `401 not_authenticated`,
unmapped session identities `403 not_authorized`, unknown sessions `404 not_found`,
bad input `400 invalid_filters_or_cursor`, and unavailable reads `503 read_unavailable`.
Every read is limited to the [bays](policy.md#bays) the signed-in user reads:
every bay for an admin, and otherwise the bays its IdP groups are granted. A
session outside them is `404 not_found`, the same answer as one that is not
stored, and lists, counts and search hits leave it out. The search `coverage`
object counts the whole lake for an admin, and otherwise only the sessions
the caller reads.
Other catalog failures are `500 read_failed`. Detailed normalization errors and
raw manifests never appear in these responses.

| Route under `/api/web/v1` | Result |
|---|---|
| `/overview` | Sessions, artifact rows, contributing machines, unresolved divergent artifacts, harness counts, normalization counts, `as_of` |
| `/sessions` | Session summary page |
| `/sessions/{uid}` | One session summary |
| `/sessions/{uid}/artifacts` | Artifact metadata page; `current=true` selects current artifacts |
| `/sessions/{uid}/provenance` | Machine/digest/path observation page |
| `/sessions/{uid}/conflicts` | Unresolved divergent artifact page; `resolved=true` adds resolved ones |
| `/conflicts` | Unresolved divergent artifacts across sessions; `resolved=true` adds resolved ones |
| `/sessions/{uid}/events` | One page of the session's published normalized events; see below |
| `/search` | Literal text search over indexed events; see below |
| `/sessions/{uid}/excerpt` | A span of events as paste-ready text; see below |
| `/activity` | Accepted head updates per UTC hour or day; see below |
| `/tools` | Tool usage statistics per tool or origin; see below |
| `/operations` | Disk use, growth, queues, the serve process and machine freshness; see below |

Lists use `{items: [], next_cursor: "", as_of: "UTC timestamp"}`. Empty lists are
arrays. `limit` defaults to 50 and accepts 1–200. `cursor` is opaque, bound to the
collection, session and filters including page size; never construct or edit it.
An empty next cursor means the final page. Session ordering is latest head update
first, then session UID descending. These are live views: concurrent ingestion
can move rows, so restart pagination to refresh the list.

Session filters are exact `harness`, exact `project`, `unlinked=true` (mutually
exclusive with project), and `state=pending|failed|ready|unknown`, and these
narrowing ones:

- `remote` is a git remote or a prefix of one, in any form: `github.com/acme`,
  `git@github.com:acme` and `https://github.com/acme` are the same owner. It
  matches sessions whose remote is that value or lies under it, segment by
  segment, as an allow rule's `git_remote_prefix` does: `github.com/acme`
  does not match `github.com/acmex`.
- `folder` is an absolute folder other than `/`. It matches sessions started
  in it or under it, as an allow rule's `cwd_prefix` does.
- `match` is the dashboard's Project box: a value starting with `/` is a
  `folder`, and anything else a `remote`. A non-empty `match` replaces any
  `remote` and `folder` sent with it.
- `machine` is a machine ID. It matches sessions that machine posted.

These only narrow the sessions in `/sessions`; `/search` and the other routes
do not take them. Unknown or
repeated parameters, invalid limits/cursors and unsupported filter values are
refused. Other collections accept only limit/cursor, the artifact current
selector and the conflict resolved selector. Detail and overview accept no
query parameters. A resolved conflict carries `resolution`: `kept_head`,
`made_head`, `superseded` or `not_a_conflict`. Resolving keeps the bytes and
leaves `relation` as it was.

A session summary contains `session_uid`, `native_session_id`, `harness`,
`project_id`, `project_label`, `head_sha256`, `last_head_update`,
`normalization_state`, `machines` and `machine_count`. Machines are a sorted
preview of at most five identifiers; provenance pages contain the rest.
Native IDs, paths and project labels are display previews capped at 512
characters; project IDs at 4096 and machine identifiers at 128. Full source
metadata is retained in the lake; these display limits do not rewrite it.

A queued job (including running/retrying) is pending. A recorded terminal error
is failed. Ready means a successful publication recorded both the current
normalization generation and current head digest. Otherwise status is unknown;
legacy rows are not assumed ready. This is publication metadata, not a filesystem
integrity probe. Later content readers must still detect missing files.

The overview counts catalog artifact versions, not unique blobs or disk bytes.
Contributing machines are not online machines. Head update timestamps do not
measure upload throughput. Only the events, search, excerpt and raw artifact
routes below return transcript text.
No endpoint initiates normalization, export, deletion, merge, or ingestion.
The registration routes below are the only writes, and only operators reach them.

## Registration codes

Operators can mint, list and cancel registration codes, the same codes
`serve register` makes on the lake host. These routes need the
`operator` role (see [web-dashboard.md](web-dashboard.md)). Anyone else,
viewers included, gets `404 not_found`, so a viewer learns nothing about
them. Writes are POST and carry the session's CSRF token in the
`X-Lampi-CSRF` header. A write from another origin, or without the
token, is `403 csrf_failed`.

| Route under `/api/web/v1` | Result |
|---|---|
| `GET /registrations` | Every code, newest first, as `{items: [], as_of}`. No query parameters. |
| `POST /registrations` | Mints a code. `201` with the code, once. |
| `POST /registrations/{id}/revoke` | Cancels a pending code by its `reg_` id. |

A listed code has `id`, `name`, `state` (`pending`, `used`, `expired` or
`revoked`), `profile`, `created`, `expires` and `created_by`, then
`revoked` and `revoked_by` once cancelled, and `used`, `device_id` and
`device_name` once redeemed. `created_by` is `cli` for `serve register`,
`web:SUBJECT (DISPLAY NAME)` for the dashboard, and empty for a code
minted before it was recorded. The list never holds a code's secret.
Listing writes the expiries since the last look to `audit.jsonl`, as
`serve register --list` does.

A mint takes a JSON body `{name, profile, expires, bays}`. `name` is the
device name: lowercase letters, digits, `.`, `-` and `_`. `profile`
defaults to `default`. `expires` is a duration such as `1h` or `72h`,
default `1h`, at most 30 days. `bays` lists the
[bays](policy.md#bays) the device may upload into, by id, name or
alias; empty is the default bay. An operator may name only bays its
groups hold write on, and an empty list needs the default bay in that
scope; otherwise the mint is `403 bay_not_allowed`. An admin may name
any bay. A bay that does not exist is `400 unknown_bay`. Minting also needs a sign-in at the IdP
in the last 10 minutes; otherwise it is `403 fresh_login_required` with
a `login` URL that signs in again. The response holds the code in
`code`, the lake's `lake_id` and key `fingerprint`, and
`install_command`, a line that installs terva-lampi and registers the
machine:

```sh
 curl -fsSL https://raw.githubusercontent.com/terva-sh/lampi/TAG/install.sh | TERVA_LAMPI_CODE='CODE' sh -s -- --version TAG --register --fingerprint SHA256:…
```

`TAG` is the release the lake was built from, so the machine installs
the lake's version, and `install_pinned` is true. A lake built from no
release tag gives a line that fetches `install.sh` from `main` and
installs the latest release, and `install_pinned` is false. The line
begins with a space so shells that skip such lines leave it out of
history. The code is not shown again: only its hash is stored.

The dashboard attempts at most 5 mints at once and one more every 12
seconds. Past that a mint is `429 rate_limited`. A request refused for
its input (name, expiry, profile) does not count; one that reaches the
public URL check does, whether or not it ends in a code.

| Refusal | Status and `error` |
|---|---|
| A name that is not a device name | `400 invalid_name` |
| An expiry that does not parse, or is over 30 days | `400 invalid_expiry` |
| A profile the lake does not hold | `400 unknown_profile` |
| A body that is not one JSON object of these fields, `make-head` without a 64-character `head`, or `head` on another action | `400 invalid_request` |
| A device, or a pending code, already has the name | `409 name_taken` |
| No identity, no public URL, or a public URL that does not reach this lake | `503 lake_not_ready` |
| Cancelling a code that does not exist | `404 not_found` |
| Cancelling a code that was used | `409 already_used` |
| Cancelling a code that was already cancelled | `409 already_revoked`, with the code |

Each mint and each cancel goes to `audit.jsonl` with the operator as
actor, and to the catalog as `created_by` or `revoked_by`. A cancel whose
audit line fails still stands, and answers `500 audit_failed` with the
code.

## Raw artifacts

Admins can download the bytes an agent uploaded for a session. The
browser routes need the `admin` role (see [web-dashboard.md](web-dashboard.md)).
Operators and viewers get `404`. They are browser routes, not under
`/api/web/v1`, and they exist only when serve wires in the blob store.

| Route | Result |
|---|---|
| `GET /sessions/{uid}/raw` | An HTML page listing the session's current artifacts with download links. No query parameters. |
| `GET /sessions/{uid}/raw/{sha256}` | One artifact's bytes. No query parameters. |

A download names a digest the session links to, current or earlier. Any
other digest is `404 not_found`, the same answer as a session that is not
there, so the route cannot probe the blob store.

The response is `application/octet-stream` with `Content-Disposition:
attachment`, `Accept-Ranges: bytes`, `Cache-Control: no-store` and
`X-Content-Type-Options: nosniff`. It carries at most 8 MiB:

- With no `Range` header, an artifact up to 8 MiB is a `200`. A larger
  one is a `206` with its first 8 MiB, a `Content-Range`, and a
  `Lampi-Raw-Truncated` header holding the full size.
- One `Range` of `bytes=a-b`, `bytes=a-` or `bytes=-n` is a `206`. A range
  longer than 8 MiB stops there and carries `Lampi-Raw-Truncated`.
- Several ranges, in one `Range` field or in several, another unit, or a
  range past the end is `416 invalid_range` with `Content-Range: bytes */SIZE`.
- `HEAD` answers with the same headers and no body.

The lake reads the whole response from the blob store first, then queues
an `artifact.read` audit event naming the admin, the session, the digest
and the byte range, then sends it. A read that fails is
`500 read_failed` and records nothing. A read whose event cannot be queued
is `500 audit_failed` and sends nothing. `HEAD` sends no bytes and records
nothing.

### Read tokens

A tool with no browser session reads the same artifacts with a read token
holding `raw:read` that an admin minted (see
[web-dashboard.md](web-dashboard.md#read-tokens)):

```sh
curl -fsS -H "Authorization: Bearer $(cat token-file)" -o artifact \
  https://lake.example/api/raw/v1/sessions/SESSION_UID/artifacts/SHA256
```

| Route | Result |
|---|---|
| `GET /api/raw/v1/sessions/{uid}/artifacts/{sha256}` | One artifact's bytes, exactly as the browser route above answers, cap, `Range` and `HEAD` included. |

The token goes in `Authorization: Bearer`. A missing, unknown, expired or
revoked token is `401 not_authenticated` with a `WWW-Authenticate: Bearer`
header. A session outside the token's scope is `404 not_found`, the same as
a session that is not there. A lake that cannot look the token up answers
`500 read_failed`, so a tool does not drop a token that is still good. The audit event's actor is `token:ID (LABEL)`.

A token without `raw:read`, such as one holding only `events:read`, is
`404 not_found` here, the same answer as a session outside its scope.
Every route a read token reaches checks its own permission this way:
`raw:read` for this route, and `events:read` for the routes that serve
normalized events to agents.

A read token authenticates those routes and nothing else. A browser
session cookie does not reach them, a read token does not reach any other
route, including `/api/web/v1` and `/v1`, and a device token does not
reach them.

### Event stream

An agent with no browser session reads normalized events with a read
token holding `events:read`:

```sh
curl -fsS -H "Authorization: Bearer $(cat token-file)" \
  'https://lake.example/api/read/v1/events?event_type=tool_call&fields=harness,session_id,tool.name,content_text'
```

`GET /api/read/v1/events` answers NDJSON, one line per matching event,
from every published session in the token's scope. The parameters are
the [search](#search) filters under the same names (`harness`,
`project`, `event_type`, `actor`, `tool`, `tool_error`, `raw_type`,
`since`, `until`), plus `fields` or `count_by`. They select what
[`terva-lampi export`](cli.md#select-events-and-fields) selects for the
same flags, and `fields` takes the paths `--fields` takes.

- `count_by` sends counts instead of events, as
  [`--count-by`](cli.md#select-events-and-fields) writes them, and refuses
  the same free-text paths. It cannot be combined with `fields`. Past
  100,000 distinct values, or 32 MiB of them, the stream ends with
  `complete` false and `error` `too_many_values`, and no counts.
- A request needs at least one filter. Without one it is
  `400 filter_required`, so one call cannot dump a token's whole scope by
  accident; `fields` alone does not count.
- An unknown or repeated parameter, an empty value, or a value the
  filter refuses is `400 invalid_request`.
- A session outside the token's scope is skipped, as are sessions with
  no published generation. Each session is read from one pinned
  generation, so its lines never mix generations.
- The stream reads only published normalized files. It never starts
  normalization and never reads raw blobs.

The stream is never silent for more than 15 seconds. While the lake reads
sessions with nothing to send, it writes a blank line. Skip blank lines;
`jq` and the `query events` command already do. A client can treat a
longer silence as a dead connection.

The last line is the only one with the key `lampi:end`:

```json
{"lampi:end":{"complete":true,"rows":3,"sessions":2,"skipped":0,"oversized":0}}
```

A stream that ends without that line was cut short. `complete` is false,
with `error` set, when the lake stopped reading partway: the rows before
it are real but are not all of them. `skipped` counts sessions left out
because their generation changed or went away while they were opened.
`oversized` counts lines over 16 MiB in the sessions read. A filter
cannot see inside such a line, so it matches only what search matches it
by: `event_type=unreadable`, or filters on harness, project or nothing
else. A matching one is written with every field null under `fields`,
and left out of whole-event output. When `oversized` is above zero, that
many events could not be checked against the filters, and the result may
be missing some.

Each request is written to `audit.jsonl` as one `events.read` event before
any line is sent, naming the token as actor and the query as detail:
filters and paths, never content. A request whose event cannot be queued
is `500 audit_failed` and sends nothing.

The token errors are those of the raw route: a missing, unknown, expired
or revoked token is `401 not_authenticated` with a
`WWW-Authenticate: Bearer realm="lampi-events"` header, and a token
without `events:read` is `404 not_found`.

### Session metadata discovery

Read-token metadata discovery requires `events:read` and intersects the
token's current bay and fixed-session scope. It returns catalog metadata
without raw artifacts, manifests, grant principals or device configuration.
It works independently of transcript normalization and index readiness.

| GET route | Result |
|---|---|
| `/api/read/v1/bays` | Visible bay IDs, names, default marker and reachable-session counts |
| `/api/read/v1/projects` | Linked project IDs, display labels and reachable-session counts |
| `/api/read/v1/sessions` | Stored session metadata with explicit routing evidence |
| `/api/read/v1/sessions/{uid}` | Metadata for one reachable session |

Listings return `{items,next_cursor,as_of}`. `limit` defaults to 50, range
1–200; pass `cursor` with exactly the same filters and limit to continue.
Cursors are bound to the current scope. Pages are not snapshots across
requests: sessions can update between pages; freeze exact IDs when a
complete selection has been reviewed. Projects and sessions accept
`harness`, `project`, `cwd_prefix`, `cwd_hash` and `machine`, combined with
AND. `cwd_prefix` is an absolute directory and its descendants on a path
boundary, including Unicode paths. Sessions also accepts `unlinked=true`.
Bays accepts only paging parameters. Session/project discovery also
accepts the `bays` selector below, including the single-session route. Unknown, repeated or invalid parameters are refused.

Session metadata includes `session_uid`, native ID, harness, project ID
and label, last head update, normalization state, `cwd`, `cwd_hash`,
`git_remote`, `machines`, `machine_count`, visible `bays` and `workflow`.
Unknown workflow is null; directory/remote values are empty when absent.
Directory and remote fields are bounded to 4096 characters, directory
hash to 128; `metadata_truncated` identifies clipping. At most five
provenance machine IDs appear, with `machines_truncated` when more exist.
No hidden co-membership is disclosed. Bay/project counts include only
reachable sessions; session-scoped tokens enumerate only bays containing
their sessions. Unknown and inaccessible sessions both return 404
`not_found`. Invalid discovery filters or continuations return 400
`invalid_filters_or_cursor`; malformed query arguments return 400
`invalid_request`. Responses are `no-store` and every call is audited.

Project discovery returns `project_id`, `id_truncated`, `label` and `sessions`.
An ID over 4096 bytes is a 512-character preview with `id_truncated=true`;
use session discovery and exact UIDs rather than a preview as a project filter.
Project pages seek by an opaque representative session UID, so even oversized
or multibyte project IDs have bounded continuations. Labels are capped at 512
characters. As with session discovery, pages reflect current catalog state.

MCP `list_bays`, `list_projects`, `list_sessions` and `get_session` use the
same query functions and schemas. `get_session` takes `session_uid`.
See [agent discovery](reading-the-lake.md#discover-before-searching).

### Bay selection in reads

Search, event pages, excerpts, tool statistics, diagnosis, the read-token
event stream and project/session metadata discovery accept `bays`:
one comma-separated string containing up to 20 authorized bay IDs, names
or aliases (maximum 4096 bytes, no empty references). `list_bays` has no
selector. Unknown and inaccessible references both return 400
`invalid_bay_selection` without echoing a name. Repeated/empty `bays`
parameters are 400 `invalid_request`.

Multiple selected bays mean any-of, intersected with current access and
other filters. Membership checks deduplicate sessions before counts and
aggregates. Single-session reads return 404 `not_found` outside selected
bays. Search, event and discovery continuations bind the resolved selection
and access scope; a changed context requires restarting. Current membership
is rechecked even with an unchanged cursor. Omitting `bays` preserves the
full authorized scope. Whole-lake index coverage is replaced by coverage of
the selected sessions, while search cursors and diagnosis truncation retain
their existing meaning. This selector changes neither membership nor authorization.

Example: `/api/read/v1/tools?bays=code-reviews,shared&all=true`.
MCP uses the same `bays` string; CLI uses `--bays code-reviews,shared`.

### Read-only selection and migration previews

These authenticated POST endpoints require `events:read` and use the same
scope and implementations as their corresponding MCP tools:

| POST route | MCP tool | JSON body |
|---|---|---|
| `/api/read/v1/select-sessions` | `select_sessions` | `session_uids` or `filter`, optional `exclude`, `bays` |
| `/api/read/v1/preview-bay-migration` | `preview_bay_migration` | `session_uids`, `add`, optional `remove`, `exclude`, `proposed_bays`, `reason`, `bays` |
| `/api/read/v1/preview-bay-rule` | `preview_bay_rule` | `match`, `action`, `bay`, optional `harness`, `proposed_bay`, `bays` |

UID/exclusion fields are arrays of strings, at most 500 inputs per selection;
bay arrays have at most 20 references. Metadata `filter` fields are `harness`,
`project`, `unlinked`, `cwd_prefix`, `cwd_hash` and `machine`, combined with
AND. A selector must be deliberate, with IDs, a metadata field or selected
bays. `filter` cannot be combined with exact candidate IDs. The complete
bounded metadata snapshot is frozen before migration; there is no silent
sample or continuation to accidentally omit. Larger catchments return 400
`selection_too_large`; use narrower explicit batches. Every preview includes
the full bounded rows/UIDs, not a page of examples.

Migration bodies use uniform add/remove edits for an exact cohort. IDs,
names and aliases resolve before conflicting add/remove references are
refused. Hypothetical names also appear in `add`; advisory name availability is
left unresolved to avoid probing hidden bays. `reason` is bounded to 1024
bytes and is evidence prose only. Future-rule `match` supports `cwd_prefix`,
`cwd_hash`, `cwd_glob`, `git_remote` and `git_remote_prefix`; actions are
`add`, `deny`, `hold`. The historical cohort never defines rule catchment.

Bodies are limited to 64 KiB; malformed/unknown fields and query parameters
are refused with 400 `invalid_request`. Invalid catalog filters return
`invalid_filters_or_cursor`; unknown/inaccessible bay refs conflate as
`invalid_bay_selection`. Plans over 8 MiB are `selection_too_large`.
All read-token migration previews, including unrestricted tokens, return
generic readership without grant principals or a lake-wide policy fingerprint.
They set `complete_memberships` to false and require a fresh independently
authorized administrator preview before apply. Removing every visible
membership reports `needs_admin_review`: hidden memberships cannot determine
observable status, default fallback deltas or session-state fingerprints.
Responses are no-store, audited and annotated read-only in MCP. Audit records
operation/counts/lengths, without copying nested filters or free-text reasons.
No MCP/API mutation endpoint, grant, profile or routing write is introduced.

Plan artifacts follow [the migration schema and lifecycle](bay-migrations.md).
They are untrusted portable data with a checksum and 24-hour expiry, stored
only by the caller until an independently authorized apply creates a receipt.
Every read-token plan requires a complete administrator re-preview. Applying a full
plan rechecks the exact reviewed request and current state inside one atomic
transaction; generating a plan supplies no authority. Unknown/inaccessible
UIDs are reported identically, and hidden co-memberships/policy remain hidden.

### MCP recall tools

`POST /api/read/v1/mcp` is a Model Context Protocol server over the
Streamable HTTP transport. It serves an agent that holds a read token
with `events:read`. Each tool answers what one browser route answers,
read in the token's scope:

| Tool | Browser route | Arguments |
|---|---|---|
| `search` | [`GET /api/web/v1/search`](#search) | The route's parameters: `q`, `harness`, `project`, `unlinked`, `since`, `until`, `event_type`, `actor`, `tool`, `tool_error`, `raw_type`, `session_uid` (the route's `session`), `limit`, `cursor`. |
| `read_events` | [`GET /api/web/v1/sessions/{uid}/events`](#transcript-events) | `session_uid`, then the route's `from`, `limit`, `max_bytes`, `cursor`, `gen`. Here `limit` defaults to 20 and `max_bytes` to 32 KiB, not the route's 100 and 1 MiB. |
| `copy_excerpt` | [`GET /api/web/v1/sessions/{uid}/excerpt`](#excerpts) | `session_uid`, then the route's `from`, `count`, `gen`. |
| `tool_stats` | [`GET /api/web/v1/tools`](#tool-usage) | The route's parameters: `harness`, `project`, `unlinked`, `model`, `tool`, `origin`, `origin_name`, `since`, `until`, `all`, `group_by`, `split`, `bucket`, `largest`, `context`. |
| `diagnose_session` | [`GET /api/web/v1/sessions/{uid}/diagnosis`](#session-diagnosis) | `session_uid` only. |
| `diagnose_lake` | [`GET /api/web/v1/diagnosis`](#session-diagnosis) | The route's parameters: `since`, `limit`, `harness`, `project`. |

- The arguments go through the route's own parser: a string as it is, an
  integer in decimal, and a boolean as `true` or `false`. A null argument
  is left out. The limits, defaults and cursors are the route's.
- The result is one text content block that holds the route's JSON body.
  The one difference is that `link` and `links` values are absolute:
  the lake's `base_url` comes before the path, so an agent can give the
  link to a person.
- A refused argument or a failed read is a tool result with `isError`
  true. Its text is the route's error body, such as
  `{"error":"invalid_request","param":"limit"}`, with a `hint` that says
  what to change. `param` names the argument that was wrong, missing or
  repeated, when the lake can tell which one. It never carries the
  value, and never names an argument the tool does not take, since such
  a name could be anything. A body without `param` can mean an unknown
  name, or a refusal not tied to one argument, such as some by the bay
  tools.
- An unknown tool is JSON-RPC error `-32602`.
- Each read token gets a burst of 30 tool calls, then 2 a second. A call
  over that is a tool result with `isError` true, the body
  `{"error":"rate_limited"}` and a hint to wait. The limit is per token,
  held in memory, and starts full when the lake starts.
- The scope is the token's: its bays, or every bay for a token from
  before bays, narrowed to its sessions when it names any. A session
  outside the scope is `not_found`, the same as one that is not there.
  Search leaves out hits outside the scope before it fills a page, so a
  page is not emptied by newer hits in other bays. `coverage` counts the
  whole lake only for a token that reads every session, and otherwise
  only the sessions the token reads.

The protocol is served by the official Go SDK,
[`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk).
lampi keeps the token, the Origin check, the audit and the tools. The
server keeps no state and answers every request with one JSON body. It
serves two protocol eras on the same path:

| Era | Versions | How a request is recognized |
|---|---|---|
| Initialize | `2025-11-25`, `2025-06-18`, `2025-03-26`, `2024-11-05` | No version in `_meta`. `initialize` gets the requested version when it is in this list, and `2025-11-25` otherwise. A missing `MCP-Protocol-Version` header means `2025-03-26`. |
| Per-request metadata | `2026-07-28` | `params._meta` names the version in `io.modelcontextprotocol/protocolVersion` and carries `io.modelcontextprotocol/clientCapabilities`. The `MCP-Protocol-Version`, `Mcp-Method` and, for `tools/call`, `Mcp-Name` headers must repeat the body's values. `Mcp-Name` may be in the base64 form `=?base64?…?=`. `ping` is gone in this era, and `server/discover` lists every served version. |

Capabilities are `tools` only. A result in the per-request era carries
`resultType` and the server's identity in `_meta`, and `tools/list` adds
`ttlMs` and `cacheScope`. Tools are listed by name.

| Request | Answer |
|---|---|
| A notification | `202` with no body. |
| A header that does not match the body, or a required one missing | `400`, JSON-RPC error `-32020`. |
| Per-request `_meta` without `clientCapabilities` | `400`, JSON-RPC error `-32602`. |
| A per-request version not served | `400`, JSON-RPC error `-32022`, with `data.supported` and `data.requested`. |
| An initialize-era version header not served | `400` with a plain-text body. |
| An unknown method | `404`, JSON-RPC error `-32601`, in the per-request era. A `400` with a plain-text body in the initialize era. |
| A batch | Refused with `400` from `2025-06-18` on. A request with no version header is `2025-03-26`, which allowed batches. |
| A body that is not JSON-RPC 2.0, or an id that is neither a string nor a number | `400` with a plain-text body. |
| A body over 64 KiB | `413`. |
| An `Origin` header other than the lake's `base_url` | `403`, JSON-RPC error `-32600` with no id. |
| `GET` or `DELETE` | `405` with `Allow: POST`. |

Every answer carries `Cache-Control: no-store`.

Each `tools/call` is written to `audit.jsonl` as one `events.read` event
before the SDK looks up the tool, so a refused call is included, and so
is a call to an unknown tool. The actor is the token. The detail names
the tool, the session and the filters, as in
`mcp tool=search q=8B event_type=tool_call`. Search text is given by its
length only, and a cursor by its presence. Only the arguments the tool
names are written. Others are counted as `unknown_args=N`, an unknown
tool is `mcp tool=unknown`, and a session uid that does not look like one
is `session=invalid`. A call whose event cannot be queued is JSON-RPC
error `-32603` with the message `audit_failed`, and reads nothing. A
call over its token's limit is refused before the audit and writes no
event: the limit is what bounds these synced writes, as on the open
routes. A
`tools/call` without `params` is not audited: the SDK refuses it before
that, and it names no tool and reads nothing.

The token errors are those of the event stream, with
`WWW-Authenticate: Bearer realm="lampi-mcp"`.

#### Where lampi departs from the SDK and the specification

These are deliberate. TKT-01M44DVPVX records the alternatives.

Settings lampi chooses:

- **Stateless, one JSON body per request.** Nothing is kept between
  requests and nothing streams, so there is no session to expire and no
  stream to hold open.
- **Tools only.** The tool list is fixed, so `listChanged` is not
  offered. The SDK's default would also offer `logging`, which
  2026-07-28 deprecates.
- **Localhost protection is off.** The SDK refuses a request that
  arrives on a loopback address with a `Host` that is not a loopback
  name. Behind a proxy on the lake's host, every request arrives that
  way, with the lake's name as `Host`. The `Origin` check against
  `base_url`, which the transport requires against DNS rebinding,
  takes its place, along with the bearer token.
- **lampi checks the token, not the SDK.** `tokenFor` is the event
  stream's check, so the endpoint answers as that route does: `401
  not_authenticated` with the `lampi-mcp` realm, and `404` for a token
  without `events:read`. The SDK's `auth.RequireBearerToken` takes a
  verifier too, but it answers a missing permission `403` with a
  plain-text body, and checks expiry against the system clock rather
  than the lake's.
- **Arguments are checked by each browser route's own parser**, not by
  the SDK against the tool's input schema. A tool refuses exactly what
  its route refuses, with the same error body and hint, and no second
  check can disagree with the route's. The schema describes the
  arguments; it does not check them.
- **`Cache-Control: no-store` replaces the SDK's `no-cache`**, as on all
  authenticated data. `no-cache` lets a cache keep a copy.

Where the SDK falls short of the specification:

- **The base64 form of `Mcp-Name`.** The SDK compares the header to the
  body as sent, and the transport says a server decodes it first. lampi
  decodes it before the SDK sees the request.
- **An unknown method in the initialize era** is a plain-text `400`, not
  JSON-RPC error `-32601`. This is left as it is: every method the
  specification names is known to the SDK, and an unused one such as
  `resources/list` answers an empty list.

## Transcript events

`/sessions/{uid}/events` reads the published normalized JSONL of one session.
It never starts normalization and never reads raw blobs. The reader lives in
`internal/recall`, the query layer the [MCP recall tools](#mcp-recall-tools)
share, so both return the same shape.

Parameters, each at most once:

| Parameter | Meaning |
|---|---|
| `from` | First event position, counted from 0. Default 0. A position past the end returns an empty final page. |
| `limit` | Events per page, 1–200, default 100. |
| `max_bytes` | Most bytes of encoded items in a page, 1024–1048576, default 1048576. |
| `cursor` | Continues from `next_cursor`. `from` is ignored when it is set. |
| `gen` | Pins the read to one generation. Generation 0 is valid. |

A page is `{session_uid, generation, head_sha256, from, items, next_cursor,
prev_from, end, byte_limit_reached, as_of}`. `prev_from` is `limit` events
before `from`, or null on the first page. A page that `max_bytes` cut short
holds fewer events, so a page read from `prev_from` can stop before this
one's `from`, and its `next_cursor` continues to it. `end` is true when the
page reaches the last event; then `next_cursor` is empty.
`byte_limit_reached` is true when `max_bytes` ended the page before `limit`
or the last event.

Each item is `{position, link, content_bytes, content_truncated, extra_omitted,
opaque_content, oversized, unreadable, event}`. `event` is the normalized event
(schema version 1) with three reductions, each flagged:

- `content_text` longer than 32 KiB is cut at a rune boundary.
  `content_bytes` is the full length and `content_truncated` is true.
- Keys under `extra` that name encrypted, cipher or sealed values are removed.
  They are never decrypted. `opaque_content` is true.
- An `extra` object that still encodes to more than 16 KiB is dropped.
  `extra_omitted` is true.

A line longer than 16 MiB is `oversized` with a null event. A line that is not
JSON is `unreadable`. Both keep their position. A page stops at the limit or
before its items would pass `max_bytes`, whichever comes first, and always
holds at least one event. When that first event alone is over `max_bytes`,
its `content_text` is cut until it fits, and then its `extra` is dropped if
it still does not, each flagged as above. `link` is the viewer URL of that
event in that generation.

Every page holds one generation. The reader reads the publication state, opens
the file, and reads the state again. A worker bumps the generation before it
replaces the file, so an unchanged state proves which generation the open file
holds. Cursors are signed with a key made at process start, and bound to the
session, generation, head and file identity. A restart invalidates them.

| Status | Error | Meaning |
|---|---|---|
| 400 | `invalid_request` | Bad parameter or cursor |
| 404 | `not_found` | Unknown session |
| 409 | `transcript_unavailable` | `state` is `pending`, `failed`, `unknown`, or `missing` (catalog says ready, file absent) |
| 409 | `generation_changed` | `gen` or the cursor names a generation that is no longer published; reload |

The events route is an authenticated read of transcript text with the viewer role.
Text is returned exactly as stored. The web page renders it as plain text.

## Search

`/search` matches text in the search index described in
[web-dashboard.md](web-dashboard.md#search-index). It uses the same
`internal/recall` query layer as the events route.

| Parameter | Meaning |
|---|---|
| `q` | Up to 1024 bytes of UTF-8, no NUL, in the [query syntax](#query-syntax) below. |
| `harness`, `project`, `unlinked` | As on `/sessions`. An empty value means no filter. |
| `since`, `until` | Recorded time in UTC, as RFC 3339 or `YYYY-MM-DD`. `since` is inclusive and `until` exclusive; a date-only `until` covers that whole day. With either set, events with no recorded time are left out. `since` must be before `until`. A time outside 1678 to 2262, which the lake cannot store, is refused. |
| `event_type` | Exact: `message`, `tool_call`, `tool_result`, `usage`, `compaction`, `meta`, `error`, `unknown`, or `unreadable` for a line the index could not decode. |
| `actor` | Exact: `user`, `assistant`, `system`, `tool`, `harness`. |
| `tool` | Exact tool name, case-sensitive, up to 256 bytes. |
| `tool_error` | `true` or `false`, matching the recorded flag. A result whose harness did not record it matches neither. |
| `raw_type` | Exact harness record type, up to 256 bytes. |
| `session` | Only this session, by `session_uid`, which is also accepted as the parameter's name (not both). Its hits come in transcript order, earliest first, and `next_cursor` continues by position within the generation it was read in; if the session was normalized again since, the next page is `409 generation_changed`, so search again. A session the caller cannot read is `404 not_found`, and `coverage` counts that one session: `behind_sessions` 1 with no items means it is not searchable yet (still normalizing or indexing), so search again shortly, and `failed_sessions` 1 means its latest version could not be indexed. `indexed_sessions` 1 means it is indexed at its published generation, which is what lets its hits be shown. |
| `limit` | 1–200, default 50. |
| `cursor` | Continues from `next_cursor`. It is bound to the other parameters. A cursor issued by a lake from before multi-term queries is refused as `invalid_request`, since it would continue under different matching; search again without it. |

### Query syntax

`q` is a list of terms separated by spaces, and every term must match within one event, in any order. Each term matches as a case-insensitive substring of `content_text`. `OR`, `NEAR`, `*`, `:` and other punctuation are literal parts of a term, not operators.

| Written | Matches |
|---|---|
| `web view` | Events that hold both `web` and `view`, anywhere. |
| `"web view"` | Events that hold `web view` exactly. A quote starts a phrase only at the start of a term. A phrase may hold spaces, and an unclosed one runs to the end. |
| `-draft`, `-"dry run"` | Leaves out events that hold the word or phrase. A minus excludes only a word of 3 or more characters, or a quoted phrase. |
| `-v`, `--force` | Literal text: a minus before 1 or 2 characters, or a double dash, is part of the term, so flags stay searchable. |

A term of 3 or more characters uses the trigram index and ignores case in any script. A shorter one, such as `ui` or `-v`, is checked as a substring on the events the longer terms matched, and ignores only ASCII case, so `É` does not match `é`. Terms are separated by ASCII whitespace; a no-break or other Unicode space is part of a term, as it was written. ASCII whitespace at the edges of a phrase is dropped. `"foo"bar`, with text after the closing quote, is one literal word, and `-"foo"bar` excludes that word. So a query needs at least one positive term of 3 or more characters, and one with only short or excluded terms is refused. A query holds at most 16 terms. When a short term makes the search run out of time, the answer is `503 query_too_broad`, not `read_unavailable`; quote the words into one phrase, such as `"go test -v"`, or add a longer term.

`q` may be left out when at least one event filter (`event_type`, `actor`,
`tool`, `tool_error`, `raw_type`) is set, for questions such as every failed
tool call in one project. Session filters alone are refused: that would list
the corpus, and `/sessions` already does. Without `q`, the snippet is the start
of the event's text and `match_len` is 0. A filter on `actor` alone walks events
newest first until the page fills; the other event filters use an index.

A page is `{items, next_cursor, as_of, coverage, terms}`. Hits are ordered newest
indexed first; a session that was re-normalized moves up. With `session`, they
are in transcript order instead. Text still drives the query through the index,
and only that session's matches are sorted, so the cost grows with how common
the term is across the whole lake, not with the session's size: on a lake of
2.8 million events, a word in a quarter of them took about a second, and a rare
one a few milliseconds. When a common word runs out of time, the answer is
`503 query_too_broad`. There is no total count; `next_cursor` says more are
available. Each hit carries:

- `session_uid`, `native_session_id`, `project_label`, `generation`, `position`
  and `link`, the viewer URL of that event in that generation.
- `harness`, `project_id`, `event_type`, `actor`, `tool_name`, `tool_error` and
  `recorded_at`, which is null when the event has none.
- `snippet`, plain text around the first match with line breaks flattened, and
  `match_start`/`match_len`, byte offsets of the match within it. The match is
  the first term the event holds, trying terms of 3 or more characters before
  shorter ones. `match_len` is 0 when the match could not be placed.

`terms` appears only on a first page with no hits, for a query of two or more
terms. It lists each term as `{term, phrase, excluded, status}`. `status` is:

- `matches` or `no_match`: whether the term alone finds an event a search would
  show, with the same filters and scope.
- `excluded`: an excluded term, which is not probed.
- `short`: a term under 3 characters, which is not probed alone.
- `unknown`: the probe could not finish, which says nothing about the term.

Each probe returns at most 20 matching rows and stops after 300 ms, however
many index rows its filters make it walk, and all probes stop after one
second, so the report never fails or much delays the search.

`coverage` is `{ready_sessions, indexed_sessions, behind_sessions,
failed_sessions, last_reconcile}`. Only sessions whose normalization is ready
are searchable. Every hit is re-checked against the catalog before it is
returned, so a pending, failed, superseded or purged session never appears,
even when the index has not caught up. A page can therefore hold fewer than
`limit` hits while `next_cursor` is set. Only the first 256 KiB of an event's
text is indexed.

| Status | Error | Meaning |
|---|---|---|
| 400 | `invalid_request` | No text and no event filter, a query with no positive term of 3 or more characters or more than 16 terms, unknown filter value, bad date, unknown or repeated parameter, bad cursor |
| 404 | `not_found` | `session` names a session the caller cannot read |
| 409 | `generation_changed` | A `session` cursor's session was normalized again since |
| 503 | `search_unavailable` | The lake has no search index |
| 503 | `query_too_broad` | A term matching too many events made the search run out of time: one under 3 characters, or, with `session`, one common across the lake. Quote it into a phrase or use a rarer or longer term. |

## Tool usage

`GET /api/web/v1/tools` counts tool calls and results in the indexed
events: calls, sessions, errors, input and result sizes, and latency, per
tool or per origin. The same request with a read token holding
`events:read` goes to `GET /api/read/v1/tools`, which the
[`tool_stats`](#mcp-recall-tools) MCP tool and
[`terva-lampi query tools`](cli.md#query-a-lake) use. That route writes
an `events.read` audit line naming its parameters before it answers.
Both read the caller's scope. Neither returns transcript text: only
counts, sizes, times, tool names, model ids and event positions.

| Parameter | Meaning |
|---|---|
| `harness`, `project`, `unlinked` | As on `/search`. |
| `model` | Only calls by this model id. A result takes its call's model. |
| `tool` | Exact tool name, such as `Bash` or `mcp__pond__read`. |
| `origin` | Only tools of this origin kind: `builtin`, `mcp`, `plugin`, `extension` or `unknown`. |
| `origin_name` | Only tools of this origin name, such as an MCP server. Needs `origin`. |
| `since`, `until` | Recorded time, as on `/search`. With neither and no `bucket`, the range is the last 7 days. |
| `all` | `true` reads every recorded time. It is refused with `since`, `until` or `bucket`. Rows with no recorded time count only here, as `undated`. |
| `group_by` | `tool` (the default) or `origin`. |
| `split` | `harness` or `model` splits each group further. |
| `bucket` | `hour` or `day` adds calls per bucket. The range then follows [Activity](#activity): its defaults, its rounding and its widest range. |
| `largest` | 0–100, default 0: the largest single call inputs and results to list. |
| `context` | `true` adds the starting-context hint described below. |

Each parameter appears at most once. An empty value means no filter, so a
form can submit every field. A refused value is `400 invalid_request`
with `param` naming it, such as `{"error":"invalid_request","param":"origin"}`.

The origin comes from the tool's name. `mcp__<server>__<tool>` is an MCP
server's tool in every harness. In Claude Code,
`mcp__plugin_<plugin>_<server>__<tool>` is a plugin's server, and a
capitalized bare name is built in. A Codex namespace is an extension.
A name that fits no rule is `unknown`.

The answer is `{as_of, group_by, split, since, until, bucket,
bucket_starts, totals, groups, largest, context, units, coverage}`.

- `totals` sums the selected rows: `calls`, `results`, `sessions`,
  `unanswered` (calls with an id and no result), `undated`,
  `context_result_bytes` and `inner_result_bytes`, and `buckets` with a
  bucket.
- `groups` hold one entry per tool, or per origin, most called first.
  Each has `tool` (when grouping by tool), `origin` (`{kind, name,
  server}`), `harness` or `model` when split, `inner`, `calls`,
  `results`, `sessions`, `unanswered`, `undated`, `errors`,
  `results_with_error_flag`, `error_rate` (null when no result recorded
  an error flag), `input_bytes` and `result_bytes` (`{count, total, p50,
  p95, max}`), `result_share`, `session_share` (`{sessions, p50, p95,
  max}`), `latency_ms` (`{count, p50, p95, max}`, or null), an optional
  `latency_note`, and `buckets`.
- `largest` lists blocks biggest first, each with `session_uid`,
  `generation`, `position`, `link` (the viewer URL of the event),
  `harness`, `tool`, `origin`, `event_type`, `inner`, `bytes` and
  `recorded_at`.
- `units` says what each measure counts. `coverage` is search's, and is
  zero for anyone who does not read every bay.

Sizes are bytes of an event's text before the index cut it. A p50 or p95
is read from buckets a quarter of a power of two wide, so it is at most
19% above the true value; `max`, totals and shares are exact.
`result_share` is the group's part of all selected result bytes of its
class. Codex code-mode inner calls, the calls a script made inside an
`exec` cell, are marked `inner`. Their results are data the script
handled, not context the model read, so they form their own class and
never share a group with outer calls. Latency runs from a call's
recorded time to its result's. `latency_note` is `waits_on_person` for a
tool that waits for a person's answer, such as `AskUserQuestion`, whose
latency is left out, and `code_mode_cell` for a Codex `exec` cell, whose
latency is the cell's.

With `context=true`, `context` compares the starting context of sessions
that used each MCP server, plugin or extension with sessions in the same
harness that did not:

```json
{
  "kind": "correlation_hint",
  "note": "Starting context of sessions that called the origin against ...",
  "min_sessions": 5,
  "harnesses": [{"harness": "claude", "all": {"sessions": 40, "median_tokens": 21800},
                 "offered_sessions": 31}],
  "rows": [{"harness": "claude", "origin": {"kind": "mcp", "name": "pond"},
            "with": {"sessions": 12, "median_tokens": 27400},
            "without": {"sessions": 28, "median_tokens": 19900},
            "difference_tokens": 7500, "suppressed": false,
            "offered": {"sessions": 10, "uncalled_sessions": 4, "median_tools": 6}}]
}
```

Starting context is the first usage event's input plus cache tokens.
`difference_tokens` is null, and `suppressed` true, when either side has
fewer than `min_sessions` sessions.

Claude Code records the tools it offers the model; no other harness
does. `offered_sessions` counts the sessions whose list was recorded. Such
a session used each origin it was offered or called. Any other session
used the origins it called, so there a server that is configured but
never called is not seen. A row's `offered` covers the sessions whose list
offered the origin: how many there were, how many of them never called
it, and the median number of its tools they were offered, null when there
were none. A session that uses a server can differ in other ways, so
present this as a hint and keep `kind` and `note` with it.

| Status | Error | Meaning |
|---|---|---|
| 400 | `invalid_request` | Unknown or repeated parameter, or a refused value, named in `param` |
| 400 | `too_many_values` | More than 2,500,000 rows or 10,000 distinct tools to read. Narrow the range, harness or project. |
| 503 | `search_unavailable` | The lake has no search index |
| 503 | `read_unavailable` | The read took more than five seconds |

## Session diagnosis

`GET /api/web/v1/sessions/{uid}/diagnosis` reads one session's published
events once and reports what looks wrong with it: oversized tool results
or inputs, error streaks, retry loops, repeated reads, context pressure,
unanswered calls, unreadable lines, a noisy MCP server or an unknown
tool. The same request with a read token holding `events:read` goes to
`GET /api/read/v1/sessions/{uid}/diagnosis`, which the
[`diagnose_session`](#mcp-recall-tools) MCP tool and
[`terva-lampi query diagnose`](cli.md#query-a-lake) use. That route
writes an `events.read` audit line, `diagnosis session=UID query=`,
before it answers, with `Cache-Control: no-store`. Both read the
caller's scope, and neither returns transcript text: only codes, counts,
sizes, tool and server names, and event positions. The route takes no
parameters.

The answer is `{session_uid, generation, head_sha256, harness,
rules_version, events, tool_calls, tool_results, oversized_events,
findings}`. `generation` is the one read; positions belong to it.
`oversized_events` counts lines too long for the rules to read.
`findings` is empty for a clean session, and ordered most severe first,
then by code. Each finding has:

- `code`, `severity` (`info`, `warn` or `error`), and `cause`, `tool` or
  `origin` where a code has several rules or names a tool or server.
- `count`, the events it covers, and `positions`, at most 16 of them,
  ascending.
- `links`, one per position in the same order: the event in the
  transcript viewer, as `/sessions/{uid}/transcript?at=N&gen=G#e-N`.
  They are relative here and absolute through MCP.
- `values`, the measurements, named per code. A name ending in `_bytes`
  is a size, unless it starts with `over_`, which counts events over a
  size.
- `suggestion`: `{code, text, link}`, the advice for the code.

The codes, their thresholds and the reasons for them are in
[Session diagnostics calibration](session-diagnostics-calibration.md).

`GET /api/web/v1/diagnosis` and `GET /api/read/v1/diagnosis` (audited
as `diagnosis query=…`) diagnose the most recently updated sessions and
group their findings:

| Parameter | Meaning |
|---|---|
| `since` | Only sessions whose head last changed at or after this time, as on `/search`. The default is 7 days ago. |
| `limit` | 1–1000, default 200: the most sessions to read, newest first. |
| `harness`, `project` | Only these sessions. |

The answer is `{since, limit, rules_version, sessions, skipped,
truncated, truncated_by, groups, as_of}`. `sessions` counts those
diagnosed. `skipped` counts those purged, normalized again or no longer
ready by the time they were read. `truncated` is true when sessions in
range were left unread: `truncated_by` is `limit` when there were more
than `limit`, and `time` when the walk stopped half a second before the
five-second read budget ran out. A truncated answer is still a correct
count of the sessions it names. Each group in `groups` is one `code`,
`harness` and `project_id`, with its `severity`, `sessions` (sessions
with the code), `findings` (more than `sessions` when a session has one
per tool), `events` (the findings' counts summed), `example_sessions`
(up to 3 uids, newest first) and `suggestion`. Groups come most severe
first, then by sessions.

Findings are computed on request from the published events; nothing is
cached, so an answer always matches the current generation.
[Performance](performance.md#session-diagnosis) has the timings.

| Status | Error | Meaning |
|---|---|---|
| 400 | `invalid_request` | A parameter on the one-session route, or an unknown, repeated or refused one on the lake-wide route, named in `param` |
| 404 | `not_found` | No such session in the caller's scope |
| 409 | `transcript_unavailable` | The session has no readable normalized transcript; `state` says why |
| 503 | `read_unavailable` | One session's diagnosis took more than five seconds |

## Excerpts

`/sessions/{uid}/excerpt` renders a span of events as plain text, ready to paste
into a new agent session. The viewer's Copy button and the plain page
`/sessions/{uid}/excerpt` (outside `/api`, served as `text/plain`) return the same
text. Parameters, each at most once: `from` (default 0), `count` (1–200, default
200) and `gen` (pins the generation).

The response is `{session_uid, generation, from, to, events, truncated, link,
text}`. `to` is one past the last event included. `link` is the absolute viewer
URL of the first event, built from the configured `base_url`. `text` opens with
a header naming the harness, session, project, span and link. Each event follows
as `[#position actor type tool (error) recorded_at]` and then its text. The
excerpt keeps at most 64 KiB of one event's text and says where it cut. Encrypted
values are replaced by a line saying they were omitted. When the text would pass
512 KiB, the span stops early and `truncated` is true; the text says where it
ended.

Copy-out needs only the viewer role. It returns text the viewer can already read
on the transcript page. Bulk downloads and training formats are the separate,
unimplemented export feature (TKT-01M3F2PGR), which needs its own role and
project policy. Errors match the events route; a span that starts past the end is
`400 invalid_request`.

## Activity

`GET /api/web/v1/activity` counts accepted session head updates in UTC
buckets. The lake records one update each time a session head changes: a new
session, a transcript that grew, or a snapshot export rewritten. A repost of
bytes the lake already has, a stale post and a divergent copy change no head
and are not counted. See [architecture.md](architecture.md) for what is
recorded.

| Parameter | Values | Default |
|---|---|---|
| `bucket` | `hour` or `day` | `day` |
| `from` | RFC3339 time | `until` minus 24 hours (`hour`) or 7 days (`day`) |
| `until` | RFC3339 time | the end of the current bucket |
| `harness` | one harness name | every harness |

Each parameter appears at most once, and an empty value takes the default.
`from` is rounded down and `until` up to bucket boundaries in UTC. An `until`
later than the end of the current bucket is clamped to it. After rounding, the
range must be at most 14 days for `hour` and 90 days for `day`. A wider range,
an empty or reversed pair of times (checked before rounding, so two times inside
one bucket do not become that bucket), a time before 1970 or after 2200, an
unknown parameter, and a malformed time are `400 invalid_filters_or_cursor`; the
range is never silently narrowed. Because
the cap counts whole buckets, "the last 90 days" means `from` at a midnight.

```json
{
  "bucket": "day",
  "from": "2026-09-22T00:00:00Z",
  "until": "2026-09-29T00:00:00Z",
  "harness": "",
  "coverage_since": "2026-09-27T18:04:11.52Z",
  "as_of": "2026-09-28T13:45:10.1Z",
  "units": {"updates": "...", "net_logical_bytes": "..."},
  "totals": {"updates": 41, "net_logical_bytes": 5230118},
  "buckets": [
    {"start": "2026-09-22T00:00:00Z", "coverage": "none", "updates": null, "net_logical_bytes": null},
    {"start": "2026-09-27T00:00:00Z", "coverage": "partial", "updates": 12, "net_logical_bytes": 880412},
    {"start": "2026-09-28T00:00:00Z", "coverage": "full", "updates": 29, "net_logical_bytes": 4349706}
  ]
}
```

The example shortens `buckets`; a response has one entry for every bucket in the
range, in order.

- `updates` is the number of accepted head updates that began in the bucket.
- `net_logical_bytes` is the sum, over those updates, of the new head's logical
  size minus the old head's; a new session's old size is zero. It is negative
  when rewrites shrank heads. It is not network traffic, and it is not disk
  growth: the CAS stores each blob once and a grown transcript keeps its
  earlier blob.
- `coverage` compares the bucket with `coverage_since`, the time this catalog
  began recording. `none` buckets ended before that, were not measured, and
  carry `null` counts; they are not zero. `partial` holds the start of
  recording. `full` buckets were measured throughout. A catalog with no
  recorded start reports every bucket as `none` and `coverage_since` as `null`.
- `totals` sums the `partial` and `full` buckets.

Purging a session deletes its updates, so past buckets drop them. Restoring a
backup rewinds the history to the backup, and agents that upload again after the
restore are counted at the time the lake accepts them.

## Operations

`GET /api/web/v1/operations` reports what running the lake costs and whether
it keeps up. It takes one optional parameter, `range`, which is `7d` (hourly
buckets, the default), `30d` or `90d` (daily buckets). As on Activity, an
empty value takes the default. Any other value, a repeated `range`, or any
other parameter is `400 invalid_filters_or_cursor`.

```json
{
  "as_of": "2026-09-28T13:45:10.1Z",
  "process": {"version": "v0.1.2 (8fea3abdf607)", "started": "2026-09-28T09:01:00Z",
              "uptime_seconds": 17050, "schema_version": 11, "lake_id": "lake_..."},
  "storage": {
    "sampled_at": "2026-09-28T13:01:00Z",
    "components": {"cas": {"bytes": 7340032, "files": 8560}, "catalog": {"bytes": 4194304, "files": 2}},
    "total_bytes": 15728640,
    "filesystem": {"total": 107374182400, "free": 53687091200},
    "referenced": {"bytes": 9437184, "files": 9120},
    "unique": {"bytes": 6291456, "files": 8560}
  },
  "growth": {"range": "7d", "bucket": "hour", "points": [
    {"start": "2026-09-21T14:00:00Z", "total_bytes": null, "free_bytes": null, "normalize_pending": null, "normalize_failed": null, "index_behind": null, "index_failed": null},
    {"start": "2026-09-28T13:00:00Z", "total_bytes": 15728640, "free_bytes": 53687091200, "normalize_pending": 0, "normalize_failed": 0, "index_behind": 2, "index_failed": 0}
  ]},
  "queues": {"audit_pending": 0, "normalize_pending": 0, "normalize_failed": 2,
             "search": {"ready_sessions": 91, "indexed_sessions": 91, "behind_sessions": 0, "failed_sessions": 0, "last_reconcile": "..."},
             "upload_files": 0, "upload_bytes": 0},
  "machines": [
    {"device": "laptop", "state": "active", "source": "registration", "profile": "default",
     "machine_id": "01J...", "last_contact": "2026-09-28T13:44:02Z", "last_data": "2026-09-28T12:10:40Z",
     "freshness": "active", "sessions": 40, "updates_24h": 17}
  ]
}
```

The example shortens `components`, `points` and `machines`.

- **`storage`** is the newest sample serve took. Serve samples when it starts
  and then hourly, so the figures can be up to an hour old; `sampled_at` says
  when. Before the first sample, `storage` is `{}`.
  - `components` holds all eight parts of the lake directory: `cas`, `uploads`,
    `catalog`, `normalized`, `parquet`, `search`, `audit` and `other`. Bytes
    are allocated disk blocks, as `du` counts them, including directories.
    `files` counts regular files.
  - `total_bytes` is their sum.
  - `filesystem` is the capacity of the filesystem that holds the lake. It is
    absent where the platform does not report one.
  - `referenced` is the logical bytes of every artifact row, and `unique` is
    those of each distinct digest counted once. Versions of a growing file are
    distinct digests that share stored bytes, so `unique` is not what the CAS
    holds; `components.cas` is.
  - `current` is the logical bytes of each path's current version: the raw
    files the machines hold. `current_unique` counts each of those digests
    once, so `current` minus `current_unique` is files that are byte-for-byte
    copies of another. The page's compression against raw is `current`
    divided by `components.cas`. Both are absent from samples taken before
    serve measured them.
- **`growth`** has one point per bucket in the range. Each point carries the
  last sample taken in that bucket. A bucket with no sample is `null`, and a
  `null` means not measured, not zero.
  - `normalize_pending` and `normalize_failed` count the sessions in those
    states when the sample was taken. `index_behind` and `index_failed` count
    the ready sessions the search index had not yet indexed at their latest
    version, and those it could not read. Each is `null` in a bucket whose
    sample predates the release that records them, and the index counts are
    `null` on a lake without web configuration, which runs no index.
- **`queues`**
  - `audit_pending` is audit events committed to the catalog but not yet in
    `audit.jsonl`.
  - `normalize_pending` and `normalize_failed` count sessions in those states.
  - `search` is the index coverage, and is absent when search is off.
  - `upload_files` and `upload_bytes` come from the newest sample.
- **`machines`** lists every device, and every machine that posted without a
  device bound to it, which has no `device` or `device_id` field. Revoked devices come last;
  the rest are ordered by how recently each was heard from.
  - `last_contact` is the device's last authenticated request since `started`.
    A restart clears it.
  - `last_data` is the newest upload the lake had not seen before.
  - `freshness` is `active` within a day of the later of the two, `idle`
    within a week, `quiet` after that, and `never` when neither is known.
  - `updates_24h` counts head updates in the last 24 hours.

## Devices

`GET /api/web/v1/devices` lists every device with the newest report its agent
sent, compared with the lake. It takes no parameters; any parameter is
`400 invalid_filters_or_cursor`. The `/devices` page shows the same data.

```json
{
  "as_of": "2026-09-28T15:02:00Z",
  "lake_release": "v0.2.0",
  "behind": 1,
  "local_rules": 0,
  "devices": [
    {"id": "dev_...", "name": "tehbeast", "state": "active", "source": "registration",
     "profile": "default", "machine_id": "01M3...", "created": "2026-09-28T14:18:50Z",
     "last_contact": "2026-09-28T15:01:40Z", "last_data": "2026-09-28T14:40:02Z", "freshness": "active",
     "reported": "2026-09-28T15:01:40Z", "agent_version": "v0.1.3", "version_state": "behind",
     "applied_version": "sha256:8427...", "current_version": "sha256:8427...", "profile_state": "current",
     "allow_source": "lake default", "deny_source": "none",
     "last_sync": {"at": "2026-09-28T15:01:38Z", "uploaded": 12, "manifests": 4, "refused": 3, "quarantined": 0, "unchanged": 202}}
  ]
}
```

- `version_state` compares `agent_version` with `lake_release`: `current`,
  `behind` or `ahead`. It is `unstamped` for an agent that is not a release
  build, whatever the lake is, since that says something about the agent
  alone. It is `unknown` when the device has sent no report, or when the agent
  is a release build and the lake is not. `behind` counts active devices that are behind.
- `profile_state` is `current` when the agent applied the profile version the
  lake would serve it now, `stale` when it applied another, and `unknown` when
  it has not said. It is `missing` if the device names a profile the lake does
  not hold, which a delete refuses, so it means the catalog is out of step.
  `current_version` is what the lake would serve.
- `advisory` is present when the agent's release matches one of the
  advisories this lake ships with (`internal/advisory/agents.json`):
  `severity` (`upgrade` or `urgent`), `reason`, and `fixed` and `link` when
  known. `urgent` lists the active devices that match an urgent advisory; it
  is empty, not absent, when none does.
- `allow_source` is where the agent's allow rules come from. `local` means the
  machine's `config.json` sets them and the lake's profile does not decide what
  it uploads. `local_rules` counts active devices like that.
- `no_profile` is true for a `token-file` device whose agent reports no
  profile: it has not pinned the lake, so no profile reaches it.
  `terva-lampi lakes adopt` on that machine pins it.
- `last_sync`, `last_error` and the agent fields are absent until the device
  sends a report. `last_contact` is the newest request, or the newest report
  from before serve started.
- Devices are ordered active first, then by the newest contact or data.

### One device

`GET /api/web/v1/devices/{id}` is one device by its `dev_` id: `device` is its
row from the list above, and `inventory` is the newest inventory its agent
sent, or `null` before it sends one. It takes no parameters. An id no device
has is `404 not_found`. The `/devices/{id}` page shows the same data, and takes
`?show=refused` to list the refused projects alone.

```json
{
  "as_of": "2026-09-28T15:02:00Z",
  "device": {"id": "dev_...", "name": "tehbeast", "state": "active", "...": "..."},
  "inventory": {
    "mode": "sociable", "generated_at": "2026-09-28T14:41:10Z", "received_at": "2026-09-28T14:41:11Z",
    "allowed": 1, "refused": 1, "refused_sessions": 221, "refused_bytes": 9437184,
    "projects": [
      {"git_remote": "github.com/acme/app", "cwd": "/home/me/src/app", "cwds": 2,
       "cwd_hash": "8427a42989cbc15f", "harnesses": ["claude"], "sessions": 12,
       "bytes": 409600, "newest": "2026-09-28T14:40:02Z", "allowed": true},
      {"cwd": "/home/me/scratch", "cwds": 1, "harnesses": ["codex"], "sessions": 221,
       "bytes": 9437184, "allowed": false, "reason": "no allow rule matches"}
    ]
  }
}
```

The projects are as the agent sent them; see
[protocol.md](protocol.md#post-v1agentinventory). `allowed` and `refused`
count them. A `strict` device lists allowed projects only, so its `refused` is
0 and `refused_sessions` and `refused_bytes` are all it says of the rest.
`truncated` is set when the agent held more projects than it could list.

### Device actions

Operators change a device by its `dev_` id, as `serve devices` does. The
rules of [registration codes](#registration-codes) hold: the `operator` role,
`404 not_found` for anyone else, POST with the `X-Lampi-CSRF` header, and
`403 csrf_failed` without it.

| Route under `/api/web/v1` | Result |
|---|---|
| `POST /devices/{id}/revoke` | Revokes the device. Its token stops on its next request. Final. |
| `POST /devices/{id}/unbind` | Clears the machine it is bound to; its next upload binds it again. |
| `POST /devices/{id}/profile` | Takes `{"profile": NAME}` and sets the profile its agent fetches. `default` goes back to the default. |

`revoke` and `unbind` take no body, or an empty object. Each answers `200` with
`{device: {id, name, state, profile, machine_id}}`.

| Refusal | Status and `error` |
|---|---|
| No device has the id, or the action is not one of these | `404 not_found` |
| A profile the lake does not hold | `400 unknown_profile` |
| A body that is not one JSON object of these fields, or no profile | `400 invalid_request` |
| The device is revoked | `409 revoked`, with the device |
| Unbinding a device bound to no machine | `409 not_bound`, with the device |

Each change goes to `audit.jsonl` with the operator as actor. A change whose
audit line fails still stands, and answers `500 audit_failed` with the device;
the line stays queued and is written at the next flush.

## Conflicts

`GET /api/web/v1/conflicts/{artifact_id}` is one divergent copy, open or
resolved, for any viewer. `404 not_found` when the id is not a divergent copy.

```json
{"conflict": {
  "session_uid": "01M…", "artifact_id": "01M…", "harness": "claude",
  "kind": "transcript_jsonl", "relpath": "projects/p/s.jsonl",
  "sha256": "…", "size": 1200, "head_sha256": "…", "head_size": 5400,
  "machines": ["m-b"], "head_machines": ["m-a"],
  "resolution": {"resolution": "kept_head", "resolved_at": "2026-09-29T15:00:00Z",
                 "resolved_by": "web:…", "note": "same session, other laptop"},
  "part": {"offset": 1180, "line": 12}
}}
```

`part` says where the copy and the head part: the first byte that differs, and
the line it is on, counted from 1. `ends` is `copy` or `head` when that file
ends first with every byte before equal. `same` is set when the copy is now the
head. `beyond` is set when no difference turned up in the first 64 MiB of each,
which is as far as the lake reads for this. `part` is absent when the lake could
not read both files, or when the server has no blob store to read. It names
offsets, never content.

### Conflict actions

The rules of [registration codes](#registration-codes) hold: the `operator`
role, `404 not_found` for anyone else, POST with the `X-Lampi-CSRF` header, and
`403 csrf_failed` without it.

| Route under `/api/web/v1` | Result |
|---|---|
| `POST /conflicts/{id}/keep-head` | Resolves the conflict as `kept_head`. Takes no body or `{"note": TEXT}`: one line, at most 500 characters, with no control characters, checked as sent; surrounding spaces are then dropped. |
| `POST /conflicts/{id}/make-head` | Makes the copy the session's head. Takes `{"head": DIGEST}`, the session head the caller saw, and an optional `note`. See below. |
| `POST /conflicts/{id}/reopen` | Removes the resolution. Takes no body, or an empty object. It does not move the head. |

Each answers `200` with `{conflict}` as above.

| Refusal | Status and `error` |
|---|---|
| No divergent copy has the id, or the action is not one of these | `404 not_found` |
| A body that is not one JSON object of these fields | `400 invalid_request` |
| A note over 500 characters or on more than one line, or a `note` field on reopen, even empty or null | `400 invalid_note` |
| Keeping the head of a resolved conflict | `409 already_resolved`, with the conflict |
| Reopening an open conflict | `409 not_resolved`, with the conflict |
| Reopening a copy that is its session's head now | `409 is_head`, with the conflict |
| `make-head` when the session's head is not `head` | `409 head_moved`, with the conflict |
| `make-head` on a server that has no blob store to read | `503 make_head_unavailable` |
| `make-head` committed but normalizing again could not be started; it runs at the next start or SIGHUP | `500 normalize_failed`, with the conflict |
| `make-head` on a companion of the head, such as a subagent transcript, or another kind of file | `409 not_head_candidate`, with the conflict |

`make-head` makes the copy the current artifact at its path and the session's
head. The row that held the head, at that path or another, stops being current.
The copy is resolved as `made_head` and keeps its `divergent_copy` relation.
Every other open copy at its path whose bytes it continues is resolved as
`superseded`. A `head_updates` row with relation `made_head` records the change,
attributed to a machine that posted the copy at its path, and the session is
normalized again. The replaced head's bytes stay stored. The next upload that continues the
copy moves the head as any append does.

Each change goes to `audit.jsonl` as `conflict.resolved` or
`conflict.reopened`, and `make-head` adds `conflict.head_changed` naming the head
it replaced, with the operator as actor. A change whose audit line fails
still stands, and answers `500 audit_failed`; the line stays queued.

## Review queue

`GET /api/web/v1/review` is the review queue: every refused project in the
newest inventories of the active devices, grouped lake-wide by project. A
project is named by its folded git remote, or by its cwd when it has none, so
the same repository on two devices is one entry. The `/review` page shows the
same data. Any viewer can read it.

It takes `device` (a `dev_` id), `harness` and `profile`, each at most once, to
narrow the queue; an empty value means all. Anything else is
`400 invalid_filters_or_cursor`.

```json
{
  "as_of": "2026-09-28T15:02:00Z",
  "sightings_since": "2026-09-28T12:00:00Z",
  "filter": {},
  "needs_review": [
    {"key": {"kind": "git_remote", "key": "github.com/acme/app"},
     "devices": [
       {"device_id": "dev_...", "device_name": "desk", "profile": "ci", "state": "needs_review",
        "first_seen": "2026-09-28T14:41:11Z",
        "project": {"git_remote": "github.com/acme/app", "cwd": "/src/app", "cwds": 1,
                    "harnesses": ["claude"], "sessions": 12, "bytes": 409600,
                    "allowed": false, "reason": "no allow rule matches"}}],
     "sessions": 12, "bytes": 409600, "first_seen": "2026-09-28T14:41:11Z"}
  ],
  "allow_pending": [],
  "denied": [],
  "hidden": [{"key": {"kind": "cwd", "key": "/home/me/scratch"}, "hidden_by": "oidc:...",
              "hidden_at": "2026-09-28T14:50:00Z", "note": "throwaway", "devices": 1}],
  "strict": [{"device_id": "dev_...", "device_name": "locked", "sessions": 3, "bytes": 12288}],
  "groups": [
    {"id": "folder /home/me/worktrees", "kind": "folder", "version": "4f1c0a9e2b7d3e65",
     "rule": {"cwd_prefix": "/home/me/worktrees"},
     "keys": [{"kind": "cwd", "key": "/home/me/worktrees/a1"}, "..."],
     "sessions": 1054, "bytes": 168820736, "newest": "2026-09-28T14:40:02Z"}
  ]
}
```

- Each device's copy of a project has a `state`, and a project is listed in the
  section of each state its copies are in:
  - `needs_review`: refused, not hidden, and the device's profile has no rule
    that allows it.
  - `allow_pending`: the device's profile allows it now, and the device has not
    sent an inventory since. A device with `local_allow` is never allow
    pending, since its profile's allow rules do not reach it. A device that
    applied its current profile and sent an inventory after that profile
    was saved is not waiting either: its copy is `needs_review` with
    `still_refused` set.
  - `denied`: a deny rule refuses it, or it has no cwd, so no allow rule can let
    it through.
- `profile` is the profile the device fetches. `local_allow` marks a device
  whose `config.json` sets its own allow rules, which a profile rule does not
  reach. `no_profile` marks one that fetches no profile at all, as on the
  devices route; it is also `local_allow`.
- `first_seen` is when the lake first saw the project on the device.
  `first_seen_at_or_before` marks a project first seen when the lake began
  recording sightings, at `sightings_since`: it may have been there before.
- A hidden project leaves the other sections and is listed in `hidden`, with
  how many active devices refuse it now.
- A `strict` device names no refused project; `strict` gives its totals.
- Sections are ordered by `first_seen`, newest first.
- `groups` gathers the `needs_review` projects as the review page shows them,
  three or more to a group, most projects first. A group of `kind` `owner` or
  `folder` holds the projects one Allow at owner width takes as its `rule`: a
  `git_remote_prefix` for a repository's owner, or a `cwd_prefix` for the
  folder above a folder project. The `temporary` group holds projects that
  every device keeps in a temporary folder, and has no `rule`. Each project
  is in at most one group, and is still listed in `needs_review`, where a
  temporary one is marked `temporary`. `version` fingerprints the group's
  projects. The review page's group actions send it, and are refused when a
  project has joined or left the group since.

### Hiding projects

Operators hide projects they will not import, and unhide them. The rules of
[registration codes](#registration-codes) hold: the `operator` role,
`404 not_found` for anyone else, POST with the `X-Lampi-CSRF` header, and
`403 csrf_failed` without it.

| Route under `/api/web/v1` | Body | Result |
|---|---|---|
| `POST /review/hide` | `{"keys": [{"kind": "git_remote", "key": "github.com/acme/app"}], "note": "vendored"}` | Hides each key. `note` is optional, at most 500 characters. |
| `POST /review/unhide` | `{"keys": [...]}` | Removes each key's hide. It records no note: an empty or blank `note` is ignored, and any other is refused. |

A key is a project as the [review queue](#review-queue) names it: `kind` is
`git_remote` or `cwd`. Each answers `200` with `{"changed": [KEY, ...]}`, the
keys it hid or unhid. A key already in that state is left alone, so a repeat
changes nothing, and a hide keeps its first note. One request takes 1 to 500
keys, and changes all of them or none.

| Refusal | Status and `error` |
|---|---|
| Not one JSON object of these fields, no keys, more than 500, a key that is not a key, or a note that is not blank on unhide | `400 invalid_request` |
| A note over 500 characters | `400 invalid_note` |

A hide sends nothing to agents. Each change goes to `audit.jsonl` as
`project.hidden` or `project.unhidden` with the operator as actor. A change
whose audit line fails still stands, and answers `500 audit_failed` with
`changed`.

### Allowing projects

Allow selected, as the browser API. The same operator and CSRF rules hold.

`POST /api/web/v1/review/allow` plans. It takes
`{"keys": [KEY, ...], "device": "dev_...", "width": "repository"}`:

- `device` is optional and narrows the plan to that device's copies.
- `width` is optional. `repository`, the default, adds a `git_remote` rule per
  repository and a `cwd_prefix` per folder. `owner` adds one
  `git_remote_prefix` per owner instead, except where the owner would be the
  bare host, and one `cwd_prefix` for the folder above each folder, except
  where that folder is top-level, a home directory, or holds home directories.
  Any other value is `400 invalid_request`.

It saves nothing and answers `200`:

```json
{
  "profiles": [
    {"name": "default", "base_revision": 7, "stored": true,
     "rules": [{"rule": {"git_remote_prefix": "github.com/acme"},
                "key": {"kind": "git_remote", "key": "github.com/acme/app"},
                "for_devices": ["laptop"]}],
     "removed": [{"git_remote": "github.com/acme/lib"}],
     "reach": {"admits": [{"key": {"kind": "git_remote", "key": "github.com/acme/app"},
                           "devices": ["laptop"], "sessions": 12}],
               "drops": [], "unlisted": []},
     "document": {"projects": {"allow": ["..."]}},
     "devices": [{"id": "dev_...", "name": "laptop"}], "local_allow": 0}
  ],
  "skipped": [{"kind": "cwd", "key": "/home/me/done"}]
}
```

`skipped` lists keys that no longer need review. `key` on a rule is the first
selected project it is for. At owner width, one rule can be for several.
`removed` lists the allow rules the profile had that the new rules cover,
which the document leaves out. `reach` lists the projects in the devices'
newest inventories that the change admits and drops. `unlisted` names the
devices that send no list of refused projects. See
[Editing a profile](web-dashboard.md#editing-a-profile). `POST
/api/web/v1/review/allow/save` saves the plan with
`{"profiles": [{"name", "base_revision", "document"}], "note": "..."}`. It
saves every profile or none, and answers `200` with
`{"profiles": [{"name", "version", "revision"}]}`.

| Refusal | Status and `error` |
|---|---|
| Not one JSON object of these fields, no keys or profiles, or more than 500 | `400 invalid_request` |
| A document the agent would refuse | `400 invalid_profile`, with `message` |
| A note over 500 characters | `400 invalid_note` |
| A profile moved since `base_revision`; nothing is saved | `409 changed` |

Each saved profile gets its own revision with the note, and a `profile.put`
line in `audit.jsonl`.

## Profiles

`GET /api/web/v1/profiles` and `GET /api/web/v1/profiles/{name}` read the
lake's profiles. Viewers can read them. Neither takes a query parameter.

The list is `{as_of, profiles, ignored_files}`. Each profile has `name`,
`version`, `revision`, `stored`, `updated`, `updated_by` and `devices`, the
count of active devices that fetch it. `stored` is false for a default no
one has saved, which the lake serves empty. The default comes first.

One profile adds:

- `document`, the profile agents receive;
- `harnesses`, one `{id, set, enabled}` per harness. `set` is false when the
  profile leaves the harness as the agent has it;
- `device_list`, the active devices that fetch it, as `{id, name,
  allow_source}`;
- `revisions`, up to 50 of them, newest first, as `{id, version, note,
  deleted, created, created_by}`.

A name that is not a profile is `404 not_found`, with `latest_revision`: the
newest revision in its history, a deletion included, or `0`. `ignored_files` lists each
profiles file serve does not read, as `{path, import}`, where `import` is
the command that brings it into the catalog. It is empty, not absent, when
there is none.

### Saving and deleting profiles

Operators write profiles with the same rules as
[device actions](#device-actions): the `operator` role, `404 not_found` for
anyone else, and the `X-Lampi-CSRF` header.

- `PUT /api/web/v1/profiles/{name}` takes
  `{"document": {...}, "base_revision": N, "note": "..."}`.
  - `document` is the whole profile.
  - `base_revision` is the `revision` you read. For a name that is not stored
    it is the `latest_revision` its `GET` answers alongside `404`: `0` for a
    name never saved, else the deletion that removed it.
  - Rules are stored with `git_remote` and `git_remote_prefix` folded as the
    agent compares them.
  - It answers `200` with `{profile: {name, version, revision}}`. That is also
    the answer when the document is what is already saved.
- `POST /api/web/v1/profiles/{name}/rollback` takes `{"revision": R,
  "base_revision": N, "note": "..."}`. It saves revision R's document again as
  a new revision noted `rollback to revision R`, and answers like a PUT. A
  revision that is not this profile's is `404 not_found`, and one that records
  a deletion is `400 deleted_revision`.
- `DELETE /api/web/v1/profiles/{name}` takes `{"base_revision": N, "note":
  "..."}` and answers `204`.

| Refusal | Status and `error` |
|---|---|
| Another save or a delete landed after `base_revision` | `409 changed`, with the saved profile on a PUT |
| A document an agent would refuse, such as one that sets a harness root, or over 500 allow or deny rules | `400 invalid_profile`, with `message` |
| A body that is not one object of these fields, or no `base_revision` | `400 invalid_request` |
| A name that is not a profile name | `400 invalid_name` |
| A note over 500 characters | `400 invalid_note` |
| Deleting the default profile | `409 default` |
| Deleting a profile an active device uses | `409 in_use` |

Each write goes to `audit.jsonl` with the operator as actor. `profile.put`
names the parts that changed (`projects.allow`, `projects.deny`, `harnesses`,
`agent`), and the revisions hold both documents. A write whose audit line
fails still stands, and answers `500 audit_failed`.

## Advisory bay recommendations

POST `/api/read/v1/recommend-bays` and read-only MCP `recommend_bays` share
`internal/baydoctor`. Both require `events:read`, respect token/bay/session
scope and return no hidden memberships or profile/device inventory. The body
is `{policy, filter?, session_uids?, bays?}`; `filter` and exact `session_uids`
are mutually exclusive. Policy mappings name `id`, `match`, optional `harness`,
`destinations`, optional `proposed_bays`, `reason` and optional
`alternative_group`. Directory/hash/glob evidence is required; remote/harness
alone is refused. Unknown keys or invalid policies return `invalid_request`.
Unknown and inaccessible destinations share a status. Proposals stay hypothetical.

The versioned report contains evidence, uncertainty, visible current placement,
compatible destinations, abstentions and eligible exact `preview_request`
handoffs. At most 500 sessions are inspected; incomplete reports explicitly
withhold handoffs. Matching alternative mappings abstain. Existing placement
and request-local, scoped, versioned, expiring ignores suppress duplicate work.
No content or search index is read. No profile fix, membership, route, grant
or bay is written. See [the full policy/report contract](bay-doctor.md).

Metadata discovery filters and nested exact-selection filters also accept
`updated_since`/`updated_until`: UTC RFC3339 timestamps or dates. The lower
bound is inclusive, an upper timestamp exclusive, and an upper date includes
that whole UTC day. They describe lake head updates, not workflow start time.
