# Serving the OIDC dashboard

Read this to turn on the browser dashboard for a lake you run. The routes it
serves are in [web-api.md](web-api.md). Back to the
[documentation index](README.md).

The dashboard shows lake totals, a harness breakdown, normalization status,
recent and filtered sessions, artifact metadata, provenance, and divergent
copies. It reads normalized transcripts, searches them, and copies a span of
events as text, and charts how often session heads changed. It is read-only.
An admin can also download a session's [raw artifacts](#raw-artifacts). Other
downloads remain a future release in [web-ui-plan.md](web-ui-plan.md).

![The lampi dashboard overview with synthetic data](images/dashboard-overview.png)

![A transcript in the lampi dashboard, with events selectable for copying](images/dashboard-transcript.png)

The screenshots come from the synthetic fixture, not a real lake. To regenerate
them, follow [README screenshots](../e2e/README.md#readme-screenshots). The
script needs the path to a Playwright install.

## Register the application

Use your identity provider's OIDC application registration. Terva's sibling
implementation was built against Authentik; Lampi uses discovery and is not
vendor-specific. Operator-supplied values are the public lake origin, issuer URL,
client ID, client secret file if using a confidential client, and viewer group.
The repository does not name or provision a live deployment.

1. Register Authorization Code with S256 PKCE. A confidential client uses a
   secret; a public client may omit `client_secret_file` if the provider permits it.
2. Register the exact callback `https://lake.example/auth/oidc/callback`, replacing
   the origin with the deployed origin. No wildcard redirect is needed.
3. Supply `openid`, `profile`, `email`, and the scope that supplies group membership
   in the **ID token**. The default extra scopes are profile/email/groups; customize
   `scopes` when your provider uses different scopes. `openid` is always included.
4. Map the actual group claim and exact group names. A successful IdP login grants
   no access unless a configured group maps to `viewer`, `operator` or `admin`.
   A viewer reads the [bays](policy.md#bays) its groups are granted, and
   nothing else: pages, search, transcripts and counts all leave out the
   rest. The first start with a web config after bays grants every
   viewer and operator group the default bay, so an upgrade changes
   nothing; a group added later reads nothing until
   `serve bays grant BAY --group G --read` gives it a bay, and startup
   warns about such a group. Search coverage and other counts of the
   whole lake are shown only to an admin. An `operator` is also a viewer and can manage registration
   codes, which adds machines to the lake. Map it to a small group. An `admin`
   is also an operator, reads every bay, can download a session's
   [raw artifacts](#raw-artifacts), the unredacted bytes an agent uploaded,
   and can [sort sessions into bays](#bays). Map
   it to the smallest group you have, or to none. No group becomes admin on
   upgrade, and a lake with no admin group starts, logs a warning, and offers
   no raw reads. Operator routes answer 404 to a viewer, and admin routes
   answer 404 to an operator.
5. For operator actions that add access, the dashboard asks the provider to sign
   the user in again with OIDC `max_age` and requires an `auth_time` from the
   last 10 minutes. The provider must return `auth_time` in the ID token when
   `max_age` is sent, as OIDC Core requires; one that does not cannot be used for
   those actions.

Use HTTPS for the issuer and discovered authorization/token/JWKS endpoints. A
private CA belongs in the service's system trust store. There is no TLS or issuer
verification bypass. The callback is derived from configuration, never request
Host or forwarded headers. Avoid putting browser sign-in middleware in front of
`/v1`: agents must continue to use their device tokens.

## Configure the service

Start from [deploy/web-config.json.example](../deploy/web-config.json.example).
All values in that example are placeholders. `base_url` is an origin only, with
no trailing slash, path, query or fragment. The server config is independent of
an agent's `config.json`; serve never loads the agent's allowlist or credentials.
Unknown JSON fields, unknown roles and an empty role map fail startup.

Store a confidential client secret in an absolute-path, regular file readable
only by its owner (0600 on Unix), owned by the service user. It must contain only
the secret, optionally followed by a newline, and be at most 4096 bytes. Do not
put it in JSON, process arguments, shell history or source control. The example
uses `/etc/terva-lampi/oidc-client-secret`; the service needs read access, not
write access. A public client omits that field entirely. Protect the web config
as operator configuration too; it grants access through its group map.

With the paths from the existing deployment examples:

```sh
terva-lampi serve --addr 127.0.0.1:8787 \
  --data /var/lib/terva-lampi \
  --token-file /var/lib/terva-lampi/tokens \
  --web-config /etc/terva-lampi/web.json
```

The example systemd unit accepts `LAMPI_SERVE_WEB_CONFIG` in
`/etc/terva-lampi/serve.env`. Set it to the absolute web config path and restart
the service. It defaults to empty, leaving web disabled. This is systemd argument
substitution, not a new environment variable that the Go process reads itself.
The existing sandbox permits reading `/etc/terva-lampi`; `ProtectHome` still
prevents reading files placed in a user's home.

**Web enabled requires a nonempty device-token set even on loopback.** Otherwise
publishing a loopback backend through a proxy could open `/v1` ingestion. A
browser cookie cannot authorize `/v1`, and a device token cannot authorize the
browser API. The existing public `/healthz` remains a data-free process probe.
Omitting `--web-config`, or setting it empty, disables the page/auth/browser API
routes without changing existing agent behavior.

Web configuration changes, including group mappings and client secrets, require
restart. SIGHUP reloads device tokens only. Invalid local web configuration fails
before listening. Discovery is lazy: an unavailable IdP returns a sign-in error,
while ingestion and existing browser sessions continue. A later login retries.
Provider requests have ten-second budgets and at most eight concurrent operations.

## TLS proxy and sessions

Keep the Go listener on loopback, behind the HTTPS proxy in
[vps-bringup.md](vps-bringup.md). Proxy all paths to that listener, preserve cookies,
and do not cache authenticated responses or strip their `no-store` header. Keep
the existing upload body limits, streaming and timeouts. No CORS configuration is
needed. Do not log auth callback query strings, Authorization or Cookie headers at
the proxy. For nginx, use `$uri` rather than `$request` or `$request_uri` in an
access-log format; those latter variables contain the callback authorization code.
The application's access log already excludes query strings and headers carrying
credentials. Auth failures add fixed reason messages, not provider error bodies.

Traefik's default access-log format can include the query string. Before enabling
OIDC, either configure a format that excludes sensitive request fields or disable
access logging for the Lampi router. On Traefik 3.7.13, the following router option
was verified with an isolated instance: a synthetic query on the Lampi route was
absent from the log while an unrelated control request was still logged.

```yaml
http:
  routers:
    lampi:
      # Keep the existing rule, entryPoints and service.
      observability:
        accessLogs: false
```

This disables proxy access logs for that router, not Lampi's credential-safe
application logs. Verify support on the installed Traefik version and probe with
a harmless query marker before the first real login. Never use an actual callback
code or print existing credential-bearing log lines as test evidence.

Production cookies are HttpOnly, Secure, SameSite=Lax, host-only and use a
`__Host-lampi_` prefix. A session expires after one hour idle or twelve hours total.
Polling counts as activity, but never extends the absolute expiry. Group membership
is captured at login; IdP membership changes take effect at next login or hard
expiry. Restart revokes all sessions. Sign out revokes the local session using
CSRF-protected POST; it does not sign the user out of their identity provider.
The provider may sign them in again without another password prompt.

A plain HTTP browser origin is accepted only on loopback for development, using
separate unprefixed development cookies. This exception does not permit a plaintext
issuer. Tests use a fake HTTPS IdP and an injected trust pool, not a production
configuration bypass.

## What the dashboard means

- Artifact versions count catalog rows, not unique blobs or disk usage.
- Contributing machines have uploaded data; the count is not online status.
- Last head update is not a history of every upload or a throughput measurement.
- Pending includes queued, running and retrying normalization. Failed means a
  recorded terminal failure. Ready requires publication of the current generation
  and head. Unknown includes legacy rows not verified by a new publication.
- To clear unknown and failed sessions, run `terva-lampi serve normalize --stale
  --failed` on the lake host (as the service user, with `--data`), then send
  serve SIGHUP (`systemctl kill -s HUP terva-lampi-serve`). The overview's
  counts move from pending to ready or failed as the jobs finish. `--dry-run`
  lists the sessions first, and `--session UID` takes one.
- Metadata lists use bounded live cursor pages. Ingestion may move a session to
  an earlier page; refresh to start over. Large labels/paths are display previews.
  The [browser API contract](web-api.md) describes exact limits.

Pages that hold tables use the full width of a wide screen, up to 1600
pixels; transcripts and short forms keep a narrow column. A long project
remote or folder wraps at its `/` and `:` separators instead of being cut
off. Machines show by the name of the device bound to them, with the machine
ID on hover; a machine no device names shows its ID shortened. Times read as
UTC to the second, such as `2026-11-02 22:21:00Z`, with the full stored value
on hover.

The **Sessions** filters narrow by harness, normalization state, project and
machine. The Project box suggests the repositories and folders your sessions
come from. It first suggests the owners that hold two or more repositories,
and the folders where two or more project folders branch, such as
`/home/me/.t3/worktrees`. Type a repository or owner in any form a remote
takes, or a folder, and the list shows the sessions in it and under it. The
Machine list names each machine by its device. The suggestions are read
again once a minute at most.

Overview and the first session page refresh every 25 seconds while visible.
Other pages stay still. Refresh pauses on failures, expired login, hidden tabs or
keyboard focus inside the updated table. Manual refresh retries. Forms, navigation
and tables also work without JavaScript.

A session whose normalization is ready links to its transcript at
`/sessions/{uid}/transcript`. The page shows 100 normalized events at a time in
recorded order, as plain text, with earlier and later pages. Every event has a
link that names its generation and position; opening one shows the page around
it, marks it and moves keyboard focus to it. A link never shows whatever now
sits at that position in a different generation. Instead it says what happened:
a newer generation replaced it, normalization is running or failed, the position
is past the end, or the session was purged. Each case links back to the current
view. Long text, large `extra`
objects and encrypted values are reduced as the
[browser API contract](web-api.md#transcript-events) describes.

To reuse part of a transcript, tick the events you want, or tick one and
shift-click another to take the run between them, and press Copy as text. The
clipboard gets plain text with a header that names the session and links back
to it. Open as text shows the same text as a page. Without JavaScript, each
transcript page links its own plain text.

Above the events, a closed **Diagnosis** panel names how many findings the
session has at each severity. Opened, it lists each finding: its severity and
code, the tool, server or cause it is about, the measured values, the
suggestion, and links to up to 16 of its events, which open the transcript at
that event. The lake diagnoses the published generation each time the page
loads, within one second. A session too long for that, or one normalized again
while the page loaded, shows a one-line notice in place of the panel, and the
transcript still renders. The panel holds no transcript text.
[Session diagnosis](web-api.md#session-diagnosis) describes the codes and the
JSON form.

`/search` finds events that hold every word of the query, in any order and
ignoring case. `"quote"` an exact phrase, and put `-` before a word or phrase to
leave it out; each word is literal text, so a path, a flag or an error message
matches as written. With no hits, the page says which words match on their own.
[Query syntax](web-api.md#query-syntax) has the rules. Results come most
recently indexed first; **More in this session** on a hit repeats the search
within that session, in transcript order, paging forward with a link back to
its first page; changing the text keeps the search within that session. Filters narrow by
harness, project and recorded date. Each result names its session and event and
links straight to that event in the transcript. The page states how many ready
sessions the index covers. Raw blobs and export are absent.

### Conflicts

A conflict is a copy of a session file whose bytes neither continue the
copy the lake holds nor are continued by it. The lake keeps both, leaves
the session's head where it was, and merges nothing. `/conflicts` lists
the open ones across the lake, and each session's Conflicts tab lists
its own. The page opens with what a conflict is and what to check. Each
row gives both sides' size, the machines that posted each (by device
name when a device is bound to the machine), and both digests.

- A copy from a different machine than the head means two machines wrote
  the same session.
- A copy marked *shorter* was rewritten or truncated, for example when a
  harness compacted the conversation.
- *N open copies at this path* means the harness rewrote the file and
  kept appending: every post is another copy, and the session in the
  lake has stopped moving.

A resolved conflict leaves the list and the overview count. Open and
resolved lists both, each with its resolution. Resolving never deletes
bytes.

Details on a row opens `/conflicts/{artifact}`: both sides, the devices
that sent each, and where they part, as a byte offset and line number
(the lake reads up to 64 MiB of each to find it). An admin also gets a
raw download of each side. An operator settles it there:

- **Keep the head** resolves it: the session goes on showing the head it
  has, and the copy's bytes stay. A one-line note goes to the audit log
  with the resolution.
- **Make this the head** is for a harness that rewrote the file and
  kept writing to it, so every upload is another copy and the session in
  the lake has stopped moving. The copy becomes the session's head, its
  transcript is normalized again, and the next upload that continues it
  moves the head as usual. Older open copies at the path that it
  continues are resolved as superseded. The replaced head stays stored.
  The form carries the head the page showed, so a head that moved since
  is refused rather than replaced unseen. A companion file, such as a
  subagent transcript, cannot be made the head.
- **Reopen** puts a resolved conflict back on the list. It does not move
  the head, so a copy that is the head now cannot be reopened.

Each writes `conflict.resolved`, `conflict.reopened`, or for a new head
also `conflict.head_changed`, to `audit.jsonl` with the operator as
actor.

### Theme

The dashboard follows the system's light or dark setting. The theme button
in the header cycles through system, light and dark. The choice is kept in
the browser's local storage, not on the lake, and is applied before the
page paints. Without scripts the button is hidden and the system setting
applies. Both themes keep body text at WCAG AA contrast, and a test checks
this against the colour tokens in `lake.css`.

## Raw artifacts

An admin sees a **Raw** tab on a session's page. It lists the session's
current artifacts, each with a **Download** link. This is how to see what
an agent uploaded when normalization failed, without a shell on the lake
host. Operators and viewers get no tab, and the raw routes answer them
404. The tab also stays hidden when serve runs without registrations, as
in tests.

The files are not redacted. Ruleset v2 quarantines a file with a hit but
never rewrites one, so a file that was let through can still hold a
secret. Treat a download as you would the lake's disk.

Each download is written to `audit.jsonl` as `artifact.read` with the
admin as actor and the session, digest and byte range in `detail`, never
the content. The line is queued before a byte is sent. If it cannot be
queued, the download is refused.

A download stops at 8 MiB. A cut-short response is a `206` with a
`Lampi-Raw-Truncated` header holding the full size. Fetch the rest with
HTTP `Range` requests; the routes are in
[web-api.md](web-api.md#raw-artifacts).

### Read tokens

An admin gets a **Read tokens** link, `/admin/read-tokens`, for tools and
agents that read the lake without a browser session. The API is in
[web-api.md](web-api.md#read-tokens).

A token reads what its permissions name, and nothing else:

| Form choice | Permission | Reads | Used by |
|---|---|---|---|
| **Agent recall: search, query and MCP** | `events:read` | Normalized events. | `terva-lampi query`, `terva-lampi mcp`, and the read MCP endpoint: an agent or a person looking back over past sessions. |
| **Raw files: download uploads as stored** | `raw:read` | Raw artifacts, the uploaded files as stored. | `/api/raw/v1`, for a backup or your own script. No `terva-lampi` command needs it. |

The form lists both choices on one row, each with what uses it, and ticks
neither.

A read token is its own principal. It reads what its permissions and
scope allow, not what the admin who minted it can read, and it keeps
working if that admin's role changes. Revoke it to stop it.

- **Minting** takes a label, one or both permissions (neither is checked
  to begin with), an optional list of session UIDs, an
  optional list of [bays](policy.md#bays), and an expiry of up to 90
  days. An empty session list reads every session. A bay list limits the
  token to sessions in those bays at the time of each read, so a session
  sorted out of them is out of reach; `serve bays grant --read-token`
  and `revoke` change the list later. A token whose last bay is revoked
  reads nothing. A token minted without bays is not limited by bay. Minting
  needs a sign-in in the last 10 minutes, as minting a registration code
  does.
- **Choosing the scope.** The form lists the bays as checkboxes. To limit
  the token to a project's sessions, type the project, owner or folder in
  **Project**, or pick a **Machine**, and press **List matching sessions**.
  The suggestions are the same as on Sessions. The form fills **Session UIDs**
  with the newest matching sessions, up to the 100 a token can name, and
  mints nothing. When more than 100 match, it says so: limit the token by bay
  instead. When none match, it leaves the list as it was, because an empty
  list reads every session. The token stores the listed UIDs, so a session
  the project starts later is out of its reach.
- **The token is shown once.** The lake keeps only its SHA-256. A token
  starts with `lrt_`, so a leaked one is easy to find in a log or with a
  secret scanner.
- **Revoke** stops a token on its next request. The list shows each
  token's permissions, scope, expiry, who minted it, and when it was
  last used.

Minting and revoking are written to `audit.jsonl` as `read_token.created`
and `read_token.revoked`, naming the token by id, label and permissions,
and never by its value. Each read is an `artifact.read` event with the token as actor.
A mint whose line cannot be written to `audit.jsonl` is revoked at once and
its token is never shown. A revoke whose line cannot be written still
stands: the page says so, and the line is written at the next flush.

## Bays

A session's page names its [bays](policy.md#bays), limited to the ones
the reader reads: a viewer is not told the name of a bay it cannot
read, since a bay's name can name a client.

An admin gets a **Bays** link, `/admin/bays`. It lists each bay with its
session count and aliases, and the inbox: the sessions in the default
bay that nothing placed, the sessions a hold rule holds or flagged, and
the sessions that asked for a bay and were refused, each with why. The
reasons are the ones `serve bays inbox` prints; [bays-inbox.md](bays-inbox.md)
says what to do about each.

Two changes can be made from the inbox:

- **Move** takes one session out of a bay it is in and puts it in
  another. A session taken out of its last bay goes to the default.
- **Release** ends a hold: the bays the session asked for while held are
  placed as routing would have placed them, and a held session leaves
  the hold bay.

Both add a session to a bay, which widens who reads it, so each needs a
sign-in at the IdP in the last 10 minutes, as minting does, and a form
with the session's CSRF token. Without a recent sign-in the page offers
a link to sign in again instead of the forms. Each change is written to
`audit.jsonl` as `bay.member.added`, `bay.member.removed` or
`bay.hold.released`, with the admin as actor and `via web` in `detail`.

Bulk moves, applying rules to stored sessions, and editing bays, grants
and rules stay on the lake host: `terva-lampi serve bays`. Operators and
viewers get no link, and the routes answer them 404.

## Registration codes

An operator sees a Registrations link. `/admin/registrations` lists every
registration code by state (pending, used, expired, revoked), with who minted
it and, for a used code, the device it made. A viewer gets 404 there, as on
every operator route. Listing writes the expiries since the last look to
`audit.jsonl`, as `serve register --list` does.

To add a machine, give it a device name, a profile, the bays it uploads
to and an expiry, and press Mint code. The form lists the bays you may add
a machine to: every bay for an admin, and for an operator the bays its
groups hold write on. None chosen is the default bay. Minting needs a sign-in at the IdP in the last 10 minutes; without
one the form is replaced by Sign in again to mint, which goes through the IdP
and comes back. The mint is the same one `serve register` does on the lake
host: the lake checks its public URL reaches it, stores only the code's hash,
and writes the mint to `audit.jsonl` with the operator as actor before it shows
the code.

The code is shown once, on the page that answers the mint, and not again.
Reloading that page does not mint a second code or show the first again: it
names the code the form made, so it can be cancelled if it was not copied. A
mint form is good for an hour, and until serve restarts; after that it is out
of date and mints nothing.
Copy one of two things:

- **The install line.** It installs terva-lampi and registers the machine with
  the code. It fetches `install.sh` from the release tag the lake was built
  from and installs that release, so the machine runs the lake's version, and
  passes the lake's key fingerprint for the machine to check. A lake built from
  no release tag gets `install.sh` from `main` and the latest release, and the
  page says so. The line begins with a space, so shells that skip such lines
  leave it out of history. The code is in the line: that is why the expiry
  starts at one hour.
- **The code alone**, for `terva-lampi register` on a machine that already has
  the binary. Paste it at the prompt or pipe it on stdin, never as a command
  argument.

Cancel stops a pending code. A used code made a device, which its link opens
on [Devices](#devices), where an operator can revoke it. The dashboard mints at most
5 codes at once and one more every 12 seconds. The
[browser API](web-api.md#registration-codes) has the same actions as JSON.

## Activity

`/activity` charts the updates the lake accepted, per UTC hour or day. The
range is the last 24 hours or 7 days by the hour, or the last 7, 30 or 90 days
by the day. A harness filter narrows it. Two charts sit side by side, each with
a hover label on every bar, and "Show as a table" lists the same numbers. The
page refreshes every 25 seconds while it is visible.

- **Accepted head updates** counts each time a session head changed: a new
  session, a transcript that grew, or a Cursor or OpenCode export rewritten.
  An agent retrying an upload, a stale upload, a second machine uploading bytes
  the lake already has, and a divergent copy change no head and are not counted.
- **Net logical head-size change** adds up the new head's size minus the old
  one's. A rewrite that shrank a session is negative and drawn below the axis.
  This is not network traffic, and it is not disk growth: the CAS keeps every
  blob it stored, and one blob can serve many sessions.
- **Recording starts at the upgrade.** The catalog records updates from the
  moment it reaches schema 8, and the page shows that time. Earlier activity
  is not rebuilt from session timestamps, which only keep the latest head.
  Buckets before recording began are hatched and read "not measured". They are
  not zero. The bucket in which recording began is marked partial in the table.
- **Purge and restore change history.** `serve purge` deletes a session's
  updates, so past buckets lose them. Restoring a backup rewinds the history to
  the moment of the backup. Agents that upload again afterwards are counted
  when the lake accepts them, not when they first uploaded.

The [browser API contract](web-api.md#activity) gives the JSON form, with the
range limits: at most 14 days by the hour and 90 days by the day.

## Usage

`/usage` charts the tokens the sessions used, per UTC hour or day, with the
same ranges as Activity. The harness filter lists the harnesses the viewer's
sessions use. Totals for the range sit above four charts, one for each kind of
token: input, output, cache read and cache write. Each chart has its own
scale, because cache reads are often a hundred times the rest and would hide
input and output in a stacked bar. "Show as a table" lists the same numbers.

- **A bucket is the time the harness wrote**, not the time the lake received
  the session. A session uploaded today with last week's calls fills last
  week's buckets. A call with no recorded time counts in the overview's totals
  and in no bucket.
- **Hatched buckets had model calls that did not report that kind of token**,
  such as cache writes from Codex. A bucket with no calls is zero.
- The counting rules, and which sessions are counted, are the same as the
  overview's. See [Statistics](#search-index) under Search index.

The **Errors** tab, at `/usage/errors`, keeps the range and harness and charts
error events and failed tool results per bucket. It lists the sessions with the
most of both, each linked to its page, and two breakdowns: error events by
the harness's record type, and failed tool results by tool.

- **An error event** is a line the harness recorded as an error, such as a
  failed API request. Lines the lake could not read are faults in the lake's
  copy and are left out.
- **A failed tool result** reported an error. Claude Code and Codex name only
  the call a result answers, so the index counts it against that call's tool.
  Codex reports failure only for shell commands, by their exit code.
- **The failure rate** is failed results per tool call in the range.

The **Tools** tab, at `/usage/tools`, charts tool calls and failed results per
bucket and groups the tools into categories, so the same kind of tool reads
the same across harnesses: Claude Code's `Bash`, terva's `bash` and Codex's
`exec_command` are all **shell**. The categories are shell, read, write, edit,
search, web, agents, plan, ask, and **script** for a Codex code-mode script,
whose body runs other tools that the index cannot see. Tools from an MCP
server group as `mcp:` and the server's name, and a Claude Code plugin's as
`plugin:` and the plugin's, as the tool statistics place them. A name the map
does not know shows as itself.

- **Tools by category** lists calls, failed results and the failure rate for
  each category, with the harness and name each was counted from.
- **Across harnesses** puts the busiest categories against the harnesses, so
  you can see which harness does what with which kind of tool.
- The map lives in `internal/web/tools.go` and is applied when the page is
  read, so a change to it needs no reindexing.

The rest of the tab comes from the tool usage statistics, the same numbers
`terva-lampi query tools` and `/api/read/v1/tools` give, for the tab's range
and harness. It shows names, counts, sizes and event positions, never a tool's
input or result.

- **By origin** sets each origin's share of calls beside its share of result
  bytes. An origin is built in, an MCP server, a Claude Code plugin or a Codex
  extension. A server whose share of bytes is far above its share of calls is
  the one filling the context.
- **Result sizes and latency** lists the tools with the most result bytes,
  with their result size at p50, p95 and the maximum, the error rate among
  results that recorded one, and call-to-result latency at p50 and p95. A tool
  that waits for a person shows no latency.
- **Largest blocks** lists the 20 largest single call inputs and results, each
  linked to its event in the transcript.
- **Starting context by origin** compares the median starting context of
  sessions that used each origin with those that did not, per harness. It is
  a correlation hint, not a finding. A Claude Code session records the tools
  it was offered, so it uses every origin it was offered or called, and
  **Offered in** counts those sessions and how many never called the origin:
  a server configured but never called shows there. Sessions of other
  harnesses record no tool list and are classed by their calls.
- Calls inside a Codex code-mode script are marked **inner**. Their results
  went to the script, not the model, so their shares are taken among inner
  calls only.
- When a range has too many calls to measure within the page's time limit,
  these parts say so and the rest of the tab still shows.

## Operations

`/operations` answers two questions: how full the lake is, and whether it
keeps up. It does not refresh on its own, because its storage figures change
hourly.

- **Where the space goes** lists each part of the lake directory: its disk
  use, its share of the whole, its file count, and how much it changed over
  the chosen range.
  - Stored blobs, the catalog and the audit log are the lake's record, and
    `serve backup` copies them.
  - Normalized events, parquet and the search index are derived from that
    record and can be rebuilt.
  - Uploads in progress holds partial uploads and temporary files. Start-up
    sweeps any that are a day old.
- **Filesystem free** is the space left on the filesystem that holds the lake,
  whatever else shares that filesystem.
- **Compression against raw** is the size of the current version of every
  uploaded file, which is what the machines hold, divided by the stored blobs'
  disk use.
  - The blobs also keep every earlier version, so that history counts against
    the ratio. A version that grew costs a small record, because it shares its
    bytes with the next.
  - Duplicate files are current files whose bytes match another's exactly. The
    lake stores them once. Continuations of a session are not duplicates.
  - A sample taken before serve measured current versions shows no ratio.
- **Growth charts** show the lake directory's disk use and the filesystem's
  free space: hourly over the last 7 days, or daily over 30 or 90. Hours or
  days with no sample are hatched and read "not measured".
- **Queue charts** show, at each sample, the sessions waiting to normalize and
  the sessions the search index is behind on. A queue that stays high, rather
  than rising and draining, means the lake is not keeping up. The token,
  error and tool statistics on the overview and Usage come from the search
  index, so while it is behind they leave out the newest work. Samples from
  before the release that records the queues are hatched.
- **Machines** lists each device with its last contact and its last new data.
  - A machine that is running but has nothing new to upload still makes
    contact.
  - A machine that has stopped syncing goes idle after a day and quiet after
    a week.
  - Last contact is the device's newest request. After serve restarts, it
    starts from the device's newest agent report, which the catalog keeps,
    until the device makes contact again.
  - A machine that uploaded before devices were recorded shows as an
    unregistered machine.

Serve takes the first sample when it starts, and then one every hour. Samples
from the last 14 days are all kept; older ones are thinned to one per day.

The [browser API contract](web-api.md#operations) gives the JSON form.

## Devices

`/devices` lists each device with what its agent last reported. Viewers see
the list. Operators also get each device's actions, the ones
`serve devices` has on the lake host:

- **Set** chooses the profile the device's agent fetches. The agent picks it up
  within a minute.
- **Unbind** clears the machine the device is bound to, so its next upload
  binds it again. Use it when a machine was reinstalled. It shows only for a
  bound device.
- **Revoke** stops the device's token on its next request. It is final, and
  sits behind a disclosure so it is not pressed by accident.

A revoked device offers no actions. Each change goes to `audit.jsonl` with the
operator as actor. A used code on the registrations page links to the device
it made.

- **Agent** is the release the agent runs, against this lake's release.
  *Behind* means an older release: run `terva-lampi self-update` on that
  machine. *Unstamped* is a build that is not a release, and *unknown* a device
  that has not reported yet.
  When the lake knows something about that release, the row adds an
  *upgrade* or *urgent* badge with the reason and the release that fixes it.
  Any active device on an urgent release also puts a banner on the overview
  and on this page. The advisories ship inside the lake, in
  `internal/advisory/agents.json`, so upgrading the lake is enough to warn
  about agents already in the field.
- **Profile** is the profile the device uses and whether the agent applied the
  version the lake serves now. A *stale* profile catches up within a minute
  once the agent is running. When the allow rules come from the machine's own
  `config.json`, the row says that the profile's allow rules do not apply. A
  `token-file` device that reports no profile at all says it fetches no
  profile. Its agent has no pinned lake key, and `terva-lampi lakes adopt` on
  that machine fixes that.
- **Last sync** is the outcome of the agent's last finished sync, including
  how many sessions the allowlist refused, and its newest error.

The data comes from the agents' reports. See
[protocol.md](protocol.md#post-v1agentreport).

### A device's page

Each device's name, on this list and in the Machines table on Operations, links
to its own page, `/devices/{id}`. The page shows the same status, agent,
profile and last sync, with the applied and current profile versions side by
side, an Edit link to the profile for operators, and the same actions. An
action taken there comes back to the page.

**Projects on this machine** is the newest inventory the agent sent: each
project its harnesses hold, grouped as `terva-lampi agent refused` groups them,
with the session count, size, newest session, and whether the allowlist allows
it or why not. *Refused only* hides the allowed ones. A device in strict mode
lists allowlisted projects only, and the page says it reports no more about the
refused ones than their count and size. An agent from before inventories sends
none, and the page says to upgrade it. See
[What leaves the machine](allowlist-and-redaction.md#what-leaves-the-machine).

Operators get **Allow…** on a refused project. It adds an allow rule to the
profile the device uses: a `git_remote` rule when the project has a remote,
which covers every checkout of that repository, and otherwise a `cwd_prefix`
rule. It saves nothing by itself. It opens the profile editor with the rule
added and previewed, listing every device the profile reaches and counting
those whose own `config.json` sets their allow rules, and a note already
filled in that you can change or clear. Save there, as for any edit: a save
refused because someone else changed the profile shows it again against what
is stored now. The editor offers Back to the device instead of Cancel, and a
save returns to the device's page, keeping its *Refused only* filter, with a
notice naming the revision saved and its note. The project still reads refused
there until the agent sends its next inventory. A project a deny rule refuses has no Allow, since a deny rule
wins over any allow rule, and neither does a session with no cwd. Allow
checks the project against the newest inventory the device sent, and says so
instead of opening the editor when the project is no longer refused there, or
when a rule in the profile already covers it, such as a `cwd_prefix` above it:
the device picks that rule up with its next profile fetch. Allowing for one
device alone waits for per-device overrides.

A repository under an owner also gets **Allow OWNER/…**, which adds one
`git_remote_prefix` for the owner instead. For example, `git.example/team`
covers `git.example/team/app` and every other repository under
`git.example/team`, on every machine, including repositories nobody has
reviewed. The editor's preview lists the projects the prefix admits. It is not
offered when the owner would be the bare host, such as `github.com`. Type a
host-wide rule in the editor if you mean it.

A folder project, one with no git remote, gets **Allow FOLDER/…** for the
folder above it, which adds one `cwd_prefix` for that folder instead. Use it
for tools that make a new folder per session, such as worktree managers: one
rule for `/home/me/.local/state/vuoro/worktrees` covers every worktree made
there, now and later. It is not offered when the folder above is a top-level
folder such as `/tmp`, a home directory such as `/home/me` or `/Users/me`, or
the folder that holds home directories. Type such a rule in the editor if you
mean it. Every Allow also drops the rules the new one covers and says how
many.

## Review

`/review` lists every project your devices hold that no one has decided about
yet, across all devices, so onboarding a machine is one page rather than a
visit to each device. The header's Review link counts them. A project is
named by its git remote, or by its folder when it has none, so the same
repository on two devices is one row, listing both devices, their profiles
and checkouts.

- **Needs review** holds refused projects that are not hidden and that no rule
  in the device's profile allows yet, newest first seen first. *First seen* is
  when the lake first saw the project on a device. A project that was already
  there when the lake began recording reads "or before".
- **Allow pending** holds projects a rule now allows whose device has not sent
  a new inventory yet. They leave once it does.
  A device whose `config.json` sets its own allow rules takes none from its
  profile, so its copies stay in Needs review, marked, with no Allow. A
  `token-file` device whose agent reports no profile has not pinned the lake
  and fetches no profile at all. Its copies are marked "Fetches no profile",
  with the same fix on every device page: run `terva-lampi lakes adopt` on that
  machine ([Adopting a lake](registration-and-lakes.md#adopting-a-lake-a-machine-already-syncs-to)). A copy
  from a device that applied the profile allowing it and still refused it
  afterwards returns to Needs review, marked, since waiting will not help.
- **Denied** holds projects a deny rule refuses, or sessions with no working
  directory. An allow rule cannot let those through.
- **Hidden** is a tab of the projects hidden from review.
- A strict device appears as a line with its refused session count and size,
  since it names none of those projects.

Needs review gathers its projects into groups before listing the rest:

- **An owner or folder group** holds three or more projects that one Allow
  at owner width takes as one rule: repositories under one owner, or folders
  with one parent, such as worktrees. Its row names the rule and counts the
  projects, sessions and size. **Allow RULE…** opens the confirmation for that
  one rule. **Hide all N** hides every project in the group.
- **Temporary folders** holds three or more projects that every device keeps
  in a temporary folder: under `/tmp`, a test's temporary directory, a
  `.cache` folder, or a folder named as `mktemp` names them. No new session
  starts there, so the group offers **Hide all N** and no Allow. A temporary
  project outside such a group is marked on its row.

Open a group to see its projects, with the usual row actions. A group's
actions name the group, and the lake reads its projects from the queue, under
the page's filters, when the form arrives. A group can be larger than the 500
projects one selection holds. If a project joined or left the group since the
page loaded, the lake says so and changes nothing. Hide all records a note naming the group.

Filters narrow by device, harness and profile. Operators get **Allow in
PROFILE…** for each device's copy. It works like [Allow on a device's
page](#a-devices-page), and Back and Save both return to the queue with its
filters.

To allow several at once, tick them and press **Allow selected…**. The lake
checks each against the newest inventories again and builds the rule Allow
would add for every device copy the page showed: a `git_remote` rule for a
repository, which covers every checkout, or a `cwd_prefix` rule for a folder.
**Rules for** picks the width. *Each repository* is the default and builds
those rules. *Each repository's owner* builds one `git_remote_prefix` per
owner, as **Allow OWNER/…** does, so ten repositories under one owner become
one rule. It builds one `cwd_prefix` for the folder above each folder project,
as **Allow FOLDER/…** does, so hundreds of worktrees under one folder become
one rule. A repository whose owner would be the bare host, and a folder whose
parent **Allow FOLDER/…** would not offer, keep their exact rule.
It then shows a short confirmation instead of the profile editor. For each
profile that gains rules, the page lists:

- the rules, and the devices each is for;
- the rules they cover, which the save drops;
- the projects the change admits, as the editor's preview lists them;
- the devices the profile reaches, and those whose `config.json` sets their
  own allow rules.

The change itself is under a disclosure. One note, filled in for
you, goes on every revision. **Save** writes every profile, each against the
revision the page read. If someone changed one of them first, nothing is
saved and the page shows the plan again against what is stored. Both Save and
**Back** return to where you started. A selected project that no longer needs
review, or is only on devices whose `config.json` sets their own allow
rules, is left out, and the page says so. **Edit PROFILE in the full editor…**
opens that profile in the editor with its rules added. A device's page has
the same checkboxes, with **Allow selected…** and **Hide selected**, for that
device's copies alone. A checkbox in each table's header selects every row
of that table where scripts run. A denied project can be selected, to hide it; Allow
selected leaves it out.

Operators can also **Hide** a project they will not import, from its row, or
tick several and press **Hide selected** with an optional note. A hide covers
the project on every device, now and later. It changes only what the
dashboard shows: the agent keeps refusing the project, as it did before,
because nothing allows it. To refuse a project on purpose, add a deny rule to
the profile. The Hidden tab lists each hide with who made it, when, the note,
and how many devices still refuse the project. **Unhide** puts the project back
on the queue. A device's page offers **Hide from review** on each refused
project and marks the hidden ones. Each hide and unhide goes to `audit.jsonl`
as `project.hidden` or `project.unhidden`, with the operator as actor.

## Profiles

`/profiles` lists the lake's profiles, the default first. Each shows its
version, the revision that saved it, who saved it and when, and how many
active devices fetch it. A default no one has saved is listed as not saved
yet; the lake serves it empty.

`/profiles/NAME` shows the profile's capture settings and review visibility:

- **Allow** and **Deny** rules, with every field a rule can set:
  `cwd_prefix`, `git_remote`, `git_remote_prefix` and `cwd_hash`. Every
  field set on a rule must match.
- **Harnesses** it turns on or off. One it does not set keeps the agent's
  own setting.
- **Agent** `debounce` and `debounce_max`.
- **Hide from review** folder prefixes, which the lake applies to this
  profile's review queue. These are kept on the lake, separate from the
  capture settings sent to agents.
- **Devices** that fetch it. A device whose `config.json` sets its own allow
  rules is marked, since this profile's allow rules do not reach it.
- **Revisions**, newest first, with who saved each and the note they left.

The full document is under a disclosure at the foot of the page. While a
`profiles.json` sits in the lake directory, or serve was started with
`--profiles`, both pages show a banner. The file is not read, and the
banner gives the `serve profiles import` command that brings it in.

### Editing a profile

Operators get **Edit profile** on a profile's page, and a form to create one on
`/profiles`. The editor uses the full page width and lists each rule on one
line:

- **What it names, and the value.** The picker chooses Folder (`cwd_prefix`),
  Repository (`git_remote`), Remote prefix (`git_remote_prefix`), Folder hash
  (`cwd_hash`) or Folder pattern (`cwd_glob`). A rule that sets two fields,
  such as a folder and its hash, shows each on its own line, and **+** adds a
  condition to a rule. Every condition must match. A rule that sets one field
  twice is refused, and the editor shows the form again as sent.
- **What it admits.** An allow rule shows how many projects and sessions it
  admits in the newest inventories of the devices on the profile, or that it
  admits nothing.
- **What the doctor says.** A finding on the rule, such as `covered` or
  `home_folder`, shows beside it, with its fix where it has one. The Health
  panel at the foot still sums them up.
- **Remove**, which drops the rule and previews. Clearing every value of a
  rule also removes it.

Order does not change what uploads: any deny rule refuses, then any allow rule
admits. So the order is yours to set, and it is saved with the profile:

- **↑** and **↓** move a rule one place and preview. Where scripts run, drag a
  rule by its handle, then preview to keep the new order.
- **Sort by folder and owner** puts folder rules first, by path, then
  repository and remote prefix rules, by remote, and previews.
- A rule that Allow adds, from the review queue, a device's page or the
  editor's offers, goes after the last rule under the same folder or owner.
  A rule that replaces others takes the place of the first one it replaces.
  Otherwise it goes at the end. A grouped list stays grouped, and an order
  you set is kept.

To merge allow rules into one, tick them and press **Merge ticked rules…**.
The editor proposes the rule that covers them: their deepest common folder,
as a `cwd_prefix`, or their common remote path, as a `git_remote_prefix`.
Merge takes folder rules, or repository and remote prefix rules, each with one
condition, and needs two or more of one kind. The merge panel shows:

- the rule, and the profile's allow rule count before and after;
- every rule it replaces, ticked or not, since it covers them;
- any ticked rule the prefix does not cover, which stays;
- the projects it admits that no rule admits now, from the newest inventories
  of the devices on the profile. Projects hidden from review come first and
  are marked: someone decided not to import them, and the merge would.

Edit the prefix, for example to `/home/me/.t3/worktrees` rather than one
project's folder under it, and press **Check this prefix** to see it again.
Merge refuses a prefix that names a home directory, the folder holding home
directories, a top-level folder or the whole machine, and a remote prefix
that names a whole host. **Apply the merge and preview** puts the rule where
the first rule it replaces stood, fills an empty note, and previews. Nothing
is saved until you save.

For temporary folders, use **Hide this prefix instead…** in the merge panel.
For example, select the old `/tmp/probe-*` folder allow rules and replace them
with one Hide prefix `/tmp`. Unlike an Allow merge, a Hide prefix may name a
top-level folder. The plan removes only the selected allow rules that the
prefix covers, preserving unticked exceptions. **Replace selected rules with
hide and preview** shows both the capture changes from removing those allow
rules and the review visibility changes. Save to apply them together.

The **Hide from review** section also lets you add, edit and remove Hide and
Show prefixes directly. A Hide rule covers current and future projects under
that directory for devices using this profile. Prefixes match whole directory
names: `/tmp` matches `/tmp/new`, but not `/tmp-other`. The deepest matching
prefix wins, with Hide winning a tie. Thus `/tmp` Hide, `/tmp/keep` Show and
`/tmp/keep/private` Hide leave only the middle tree visible.

A matching capture allow rule is also a visibility exception when it is
provably narrower than the winning Hide prefix: a deeper folder, the same
folder with additional conditions, or an exact folder hash. A remote-only
allow rule, or one for the same folder or a folder above it, does not override
a directory Hide. Automatic cleanup preserves these explicit exceptions.
Capture denies still win over all capture allows; a Show rule never permits
an upload.

Review visibility applies to each device's copy. A hidden temporary copy does
not hide a visible checkout of the same repository elsewhere or under another
profile. Existing manual project hides remain lake-wide and take precedence;
unhide those separately if you want a Show exception to appear. The Hidden tab
and device inventory link prefix-hidden projects to their profile's editor.
Neither kind of hide moves or deletes stored sessions.

The lake evaluates inventoried paths without resolving symlinks on the lake
host. If an inventory combines several checkouts into one representative path,
the lake leaves that entry visible because it cannot prove that every checkout
matches the prefix. Devices that send no refused-project list are named in
the preview; their full visibility effects cannot be enumerated.

Rules in a row that share a folder, a repository owner or a remote prefix's
host are listed under a header naming it and counting them. Where scripts run,
a filter box above each list narrows it to the rules whose values hold the
text. Each list ends with three empty rows; preview to get more.

**Preview** checks the profile as an agent would and shows:

- the diff against what is saved;
- which parts change;
- the devices it reaches;
- how many of those devices set their own allow rules, which the new allow
  rules will not reach;
- when the allow or deny rules change, the projects the change admits and the
  projects it stops, each with its devices and session count.
- when review rules or allow exceptions change, the projects it hides or shows
  in review, separately from capture changes.

The project list reads the newest inventory of each device on the profile
under the saved rules and the edited ones. Check it before you save a wider
rule, such as a `git_remote_prefix`, because a wider rule can admit projects
nobody has reviewed. The list has these limits:

- A device that sets its own allow rules is left out.
- A strict device lists only what it uploads, and a device that has sent no
  inventory lists nothing. The preview names both, since it cannot say what
  the change admits on them.
- The lake cannot see a device's own deny rules. A project refused under a
  deny rule is left out only when all of these hold:
  - the device reports deny rules of its own;
  - it reported applying the saved profile;
  - its inventory arrived after both that report and the save;
  - the saved profile's deny rules do not match the project.

  Otherwise the refusal may come from an older profile, so the project is
  listed, even though the device may still deny it.

The **Health** panel shows what the profile doctor finds in the rules: the
same report as `terva-lampi serve profiles doctor`, which
[vps-bringup.md](vps-bringup.md#check-a-profile-with-the-doctor) describes
code by code. It reads the rules against the newest inventory of each device
that takes them. The profile page lists the findings and links to the editor.
In the editor, the panel reads the rules as the form holds them, and each fix
is a button:

- **Apply safe fixes.** Removes every rule whose removal changes no project's
  verdict on any device: a rule another rule covers, a rule a deny rule always
  overrides, and a rule for a temporary folder that no device holds. A rule
  adds nothing when another rule matches every project it matches. For
  example, `git_remote_prefix github.com/acme` covers
  `git_remote github.com/acme/app`, and `cwd_prefix /work` covers
  `cwd_prefix /work/app`. When two rules are the same, the first one stays. A
  temporary rule is safe only when every device sent an inventory.
- **Narrow.** For a rule that names a home directory, a top-level folder or a
  whole host, it puts one exact rule for each project the rule admits today in
  its place. Each new rule keeps the old rule's folder or host, so a
  repository admitted under a home directory is not admitted in its checkouts
  elsewhere. A project in the home directory itself keeps a `cwd_hash` rule,
  which names that folder alone. New folders under it then go to review.
- **Remove and hide.** For a temporary rule a device still holds sessions for,
  it removes the rule. When you save, it also hides the projects the rule
  admitted from the review queue, so they do not come back as new work. The
  preview names them, and the hide's note is the save's note.
- **Replace with a git_remote_prefix.** When three or more rules that set only
  `git_remote` name repositories under one owner, one `git_remote_prefix` for
  the owner can replace them. It also admits every other repository under that
  owner. The offer is never made for a bare host.
- **Replace with a cwd_prefix.** When rules that set only `cwd_prefix` name
  folders in three or more different subfolders of one folder, one `cwd_prefix`
  for that folder can replace them. For example, worktrees under
  `/home/me/.t3/worktrees/app` and `/home/me/.t3/worktrees/lib` fold into
  `/home/me/.t3/worktrees`, and a deeper fold into
  `/home/me/.t3/worktrees/app` is offered beside it when that folder alone holds
  three. It also admits every other folder there. The offer is never made for a
  top-level folder, a home directory, or the folder that holds home
  directories.
- **Remove unmatched rules.** Removes every rule no project on a device matches
  today. It is not a safe fix, because such a rule may be for a project nobody
  has opened yet.

Two or more findings of one code show as one row: the shared message, how
many projects their rules admit today, and **Show the N findings**, which lists
each rule with its own button. In the editor the row also has one button that
applies every removal, narrowing and remove-and-hide of that code at once, such
as **Remove 15 rules and hide 15 projects**. A group whose fixes are all safe
fixes gets no button of its own, since **Apply safe fixes** removes them. A
bulk fix that would hide more projects than one save takes is refused, and
changes nothing.

- **Deny temporary folders.** While temporary rules are flagged, or after a
  fix has removed them and queued their projects to hide, the editor offers a
  deny rule for their temporary roots: `cwd_prefix /tmp`, `cwd_prefix
  /var/folders`, or the `.cache` folder that holds them. A deny rule refuses
  new sessions there on every device that takes the profile, so they are not
  captured and do not reach the review queue. It is never added for you; the
  preview lists what it drops. A folder that is temporary only by its name,
  as `mktemp` and Go tests name folders, has no root to deny, and a root an
  existing deny rule covers is not offered again.

The panel also says how many allow rules the profile holds of its 500, and how
many projects wait in review, and it groups the waiting projects that one Allow
at owner width would take as one rule.

Each fix changes the form, fills an empty note with what it did, and previews.
Nothing is saved until you save. Redundant deny rules are not flagged, since a
redundant deny rule is harmless. When the lake cannot read the devices, the panel is left
out rather than shown without them, since without them a rule in use would look
unused.

`git_remote` and `git_remote_prefix` are stored in the form the agent compares,
so `git@github.com:acme/app.git` is saved as `github.com/acme/app`.

**Save** records a revision with your note and writes `profile.put` to
`audit.jsonl`, naming you and the parts that changed. A save names the revision
you opened. If someone saved in between, yours is refused and shown again
against what is saved now.

**Roll back** on a revision saves that revision's document again as a new
revision, noted `rollback to revision N`, and agents fetch it within seconds. It
is offered for every saved revision whose document differs from the current
one, and, like a save, it is refused if someone saved in between.

A profile no active device uses can be deleted from its page. The default
cannot. Harness roots and uploading flagged files are not in the editor:
they stay in each machine's `config.json`.

## Pagination

Paginated sessions, search hits, transcripts, conflicts, artifact history and
provenance have controls above and below the list. They show the current and
total page count, nearby page numbers, and first, previous, next and last links.
Search counts only the requested page and the ten after it, for about a second
at most, so a common search shows "Page 1 of 11+, more available" and no last
link. When counting would take longer, the page shows no numbers and offers
only First and Next, and later pages skip the count. A search limited
to one session always pages forward without numbers.
Links keep the active filters and page size. Transcript links pin the published
generation; a changed transcript asks the reader to reload. Large events can
fill a transcript page's byte budget before its event limit, and page numbers
follow those actual boundaries. Deep links can start inside a page; clicking
the highlighted page number opens that whole page.

## Maintenance from Operations

Admins can request maintenance from Operations after a sign-in within the last
ten minutes. Each request and its result are audited. Jobs run in the background,
one at a time, and the page refreshes while a job runs. The server cancels and
waits for maintenance before closing its stores.

- **Compact search index** merges the full-text segments, returns freed pages
  to the filesystem, and checkpoints the WAL. It runs between indexing passes;
  a reader holding a snapshot defers the WAL truncate to a later pass. Leave
  free disk space roughly equal to the search index size while it runs. If an
  older server exhausted FTS5's 2,000 segment IDs, compaction first rebuilds the
  full-text table from its existing indexed rows. This is transactional and
  preserves the session catalog, transcripts, and index metadata. A successful
  compaction also lets sessions with earlier indexing failures retry.
- **Clean up old uploads** removes temporary files and unfinished uploads
  untouched for over a day. Cleanup and resumed-upload writes share the store
  lock so a resumed upload cannot race its removal.
- **Refresh storage measurements** measures the lake and updates the storage
  charts immediately. Compaction and upload cleanup also take a new sample.

Stored-blob version folding still needs exclusive access: back up the lake,
stop serve, and run `terva-lampi serve compact` on its host. The dashboard
keeps that instruction alongside its live maintenance controls.

## Search index

With web configuration, serve keeps a full-text index of normalized event text
in `search.db` in the data directory. It is derived from the published
normalized JSONL and holds nothing else. A serve without web configuration
neither builds nor updates it.

- **Catch-up.** The index follows the catalog. Each finished normalization
  wakes it, and it also checks every five minutes and at every start, so a crash
  or restart loses no work. A new generation becomes searchable in one step, and
  the old one stays searchable until then. A pending, failed or purged session
  drops out of results at once, even before the index removes its rows.
- **Stored fields.** Each event's row holds what search filters and matches on:
  its type, actor, tool name, tool error, raw type, recorded time and text. It
  also holds the text's size before truncation, the tool call id, the model id
  and the input, output, cache read and cache write token counts, for tool usage
  statistics, and each session's first and last recorded time. Search results do
  not report those.
- **Coverage.** Search results report how many ready sessions are indexed, how
  many are behind, and how many the index could not read. A session it could not
  read is retried when a new generation is published.
- **Size.** The trigram index takes roughly two to three times the indexed text
  on disk. Only the first 256 KiB of one event's text is indexed; the full text
  stays in the transcript. At each new generation of a session the index
  compares every event with the row at its position and writes only the rows
  that changed, so a session that grew by a few events costs those events.
  Rows it removes, as a purge or `serve normalize --stale` does, stay in the
  full-text segments until a merge meets them. After a pass that removed rows
  the index merges a bounded amount and returns the freed pages to the
  filesystem, but that does not reach every old segment. `serve compact`
  merges the whole index with serve stopped and frees them all. An admin can
  also use **Compact search index** on Operations while serve runs.
- **WAL.** `search.db-wal` grows while a pass writes and is cut back to zero at
  the end of the pass. Indexing a whole session writes roughly ten to fifteen
  times its text there, because the index merges older segments in the same
  transaction, so leave room for that beside the largest session you expect. A
  reader that holds the WAL at the end of a pass defers the truncate to the
  next pass.
- **Rebuild.** Stop serve, delete `search.db`, `search.db-wal` and
  `search.db-shm`, and start serve. The index is rebuilt in the background while
  the lake keeps serving. A file with an unknown schema version is rebuilt the
  same way on its own, which is what the first start of a release with a new
  index schema does. A rebuild writes each session in its own transaction, so
  the WAL holds about one session's worth at a time.
- **Backup and purge.** `serve backup` does not copy the index; a restored lake
  rebuilds it. `serve purge` removes the session's index rows first.
- **Statistics.** While it indexes a session, the index also adds up the
  session's events, errors, tool calls and failed tool results, and its model
  calls and tokens, by UTC hour. The overview's **Tokens** panel reads these
  totals, so it counts the sessions the index has reached and only the ones the
  viewer's bays allow. Tokens are split four ways that do not overlap: input
  that was neither read from nor written to the prompt cache, output, cache
  read and cache write. A dash means the harness does not report that kind.
  Each harness logs usage differently, and the index counts each model call
  once:
  - **Claude Code** repeats a response's usage on every content block. The
    last usage for each message id counts.
  - **Codex** can report the same running total twice, and counts cached input
    inside input. The index counts the increase of the running total, with
    cached input taken out of input. Codex does not report cache writes.
  - **terva, OpenCode and Cursor** report one usage per call, which is summed.

  For a Claude Code session the index also keeps the names of the tools the
  session was offered, from the tool lists Claude Code records, for the
  starting-context hint of tool usage statistics. It keeps names only.

  An index at schema 5, which stores per-event sizes, call ids and token
  counts, at schema 6, which adds these statistics, or at schema 7 is upgraded
  to schema 8 in place on the first start. Schema 7 adds each session's first
  and last recorded time, which tool usage statistics use to skip sessions
  outside a range. Schema 8 adds the offered tool names. Search keeps
  answering, and every session is read once more to fill in what is missing.
  Rows that did not change are not rewritten. Until a session is read again,
  the starting-context hint classes it by its calls and, from schema 5 or 6, a
  tool statistics request with a range leaves it out. An older index is
  rebuilt.

## Validation, backup and rollout

The catalog upgrade adds published-generation/head markers and indexed numeric
head-update timestamps. Schema 8 adds the head-update history the Activity page
reads, and it records from the upgrade on. Take the normal lake backup before upgrading a deployed
lake. An older binary refuses the newer schema; rollback requires a compatible
binary or an appropriate pre-upgrade backup, not editing `user_version`.

`serve backup` retains its existing scope: catalog, blobs and device-token copy.
Web configuration and the external OIDC secret file need your separate protected
configuration backup. In-memory browser sessions never enter a backup. Restore
and reconfigure the service, then sign in again.

Run local gates with Go 1.27 (`mise exec --` where Go is managed by mise):

```sh
make ci
go test -race ./...
go test ./internal/catalog -run TestDashboard20K -count=1 -v
```

[e2e/README.md](../e2e/README.md#browser-dashboard-smoke) documents the automated
Chromium smoke. It covers login, denied access, pagination, filters, metadata,
conflicts, activity charts, refresh failures/recovery, mobile/keyboard use, no-JS,
empty lake and logout against temporary synthetic lakes. No live credentials are needed.

Before a real rollout, provide the actual origin/issuer/client/group/secret path,
verify the IdP callback and claim mapping, and apply the existing VPS go-live gates.
The dashboard release does not certify the separate restore, canary-secret, crash
or throttled-upload tickets. Building or testing this feature does not deploy it.

## Organize stored sessions

Administrators open **Bays → Organize sessions**, or follow **Organize this
session** from a session or search hit. The initial listing is the default
inbox; clear the bay filter to inspect all stored sessions, or enter any
selected bay names. Use metadata filters for harness, project, directory/hash,
provenance machine and head-update time. Fields combine with AND. Dates cover
UTC days; an exact upper timestamp is exclusive. These times describe lake
head updates, not the time a review ran.

Check individual rows, move between pages, or select the complete filtered
set. The exact UID list persists across paging and filter changes. Edit it
or supply explicit exclusions. An edited list takes precedence over page
checkboxes on that submission. Complete selections are capped at 500 candidates;
large sets fail without sampling. **Inspect sessions sharing this directory**
clears other filters to include possible companions outside the original bay
or project. It retains the selection and never includes related sessions
without an explicit choice. Unknown workflow provenance stays unknown.

Choose **Add** to retain every current membership, or **Move** to remove only
named sources. Select multiple destinations and optionally propose new names;
preview creates nothing. Review every before/after row, blocked item, no-op
and destination access warning. Apply requires an administrator, CSRF,
a sign-in in the last ten minutes, confirmation of the reviewed plan and
separate consent to create proposed bays. Grants remain separate. The complete
plan can be downloaded privately and imported later for a fresh full preview.
Imported names and aliases restore the selected existing bays, so refining the
selection retains the requested sources and destinations. Proposed bays stay
separate. A destination or source that disappears remains visibly selected as
unavailable until you replace or remove it.
Expired or stale plans apply nothing and retain their exact request.

A durable receipt links to current-membership verification and a preview of a
state-checked correction. Imported per-session plans and corrections use a
retained-edits form: refine the original cohort with selections, filters and
exclusions while keeping each session's additions/removals. Start a separate
operation for new sessions or different membership edits. Unused hypothetical
destinations are omitted from a narrowed preview. Refreshing a correction
rechecks its receipt; it cannot adopt later changes to touched memberships.
It retains unrelated later changes. Explicit bulk
hold release reports each session's outcome using current requests and routing;
refused requests are explained, never automatically granted. A code-review
content bay and a quarantine review bay serve different purposes.

**Future routing** separately previews the complete metadata catchment and
provides the exact host command for an operator to review. Project IDs, UID
sets, machine and time filters cannot become persistent routes. A route may
catch future development too; later requests/rules may restore a membership
removed by a historical move. See [the migration walkthrough](bay-migrations.md).
