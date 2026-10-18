# Updating existing agents to v0.9.0

Upgrade the lake first. This package targets the published **v0.9.0**, commit
`6599d7c2cebb19829f6009e791258ca2f16300a7`. It preserves registrations, pins,
allow/deny rules, quarantine decisions and watermarks. It never registers or
adopts a device. Read the [release notes](../../docs/release-notes-memory.md)
and [performance deployment choices](../../docs/performance.md) first.

The workstation lake's root-run update wrapper is attached to
TKT-01M56NN116DEAN872R5BM126SE — Prepare v0.9.0 workstation and fleet update scripts,
in the external operator handoff. Its verified stopped-lake checkpoint,
schema/count/identity checks and rollback follow the previous deployment.
It leaves the capture-agent binary for the separate step below.

## Each capture agent

Requirements: Python 3.8+, an existing Linux systemd **user** unit or macOS
launchd agent (with `lsof` available) matching the examples in [deploy](../README.md), and an installed
`terva-lampi` supporting `status` and `self-update` (v0.8.0 does). Windows and
custom service managers need their own rollout procedure.

Run as the capture-agent owner. Use the same `XDG_CONFIG_HOME`, `XDG_STATE_HOME`,
`LAMPI_*` overrides and other harness environment settings as the service. Inspect
its unit/plist and any environment file locally first; do not paste credentials
into a terminal transcript, ticket or command. The script uses the documented
config/state defaults and accepts `--binary` for another installed path.
For tokens outside the config directory, configuration `token_file` settings and
`LAMPI_TOKEN_FILE` are backed up automatically; add `--token-file /absolute/path`
for any additional service-only token paths. Symlink backup sources are refused
so a checkpoint cannot silently omit their contents. Resolve unusual layouts
before updating.

Copy `update-agent-v0.9.0.py` onto the target machine, or use this checkout:

```bash
python3 deploy/updates/update-agent-v0.9.0.py
python3 deploy/updates/update-agent-v0.9.0.py --apply
```

The first command checks the running binary, service and all configured lakes.
Every lake must report a healthy stable version **at least v0.9.0**; an unreachable,
older or prerelease lake stops the script. It prints no configuration or tokens.
No binary update, service restart or checkpoint is performed without `--apply`.
The underlying `status` command can initialize a missing machine identity; this
script is intended only for existing capture installations.

With `--apply`, it checks disk space, stops capture, copies and verifies the
config directory, external tokens, state directory and previous binary into a
private checkpoint under `~/.cache/agent-scratch/lampi/`. It uses
`self-update --version v0.9.0 --no-restart`, which verifies the archive against
the release's `checksums.txt` and smoke-checks the binary before replacing it.
It requires the exact release commit, preserves the configuration, starts the
service and verifies a new successful sync for every lake and the running
service executable. Startup initiates reconciliation; the script sends no signal
during process initialization. Allow up to ten minutes for existing large queues,
or set `--timeout SECONDS`.

If installation, restart or sync verification fails, it restores the previous
binary and capture service. It retains the checkpoint and reports if automatic
rollback itself fails. Watermarks stay current; rolling them back would repeat
uploads. No capture policy or trust changes are made.

## Fleet order and verification

Start with the workstation after its lake passes health/auth/schema/identity
checks. Inspect its next sync and compare upload/refusal/quarantine counts with
its preceding normal activity; actively written transcripts can upload new bytes.
Then run the same script on one remote canary, followed by the remaining agents
one at a time. On macOS it selects `launchd` automatically; `--plist` can select
a different path for the same `sh.terva.lampi.agent` label. On Linux it uses
`terva-lampi-agent.service` in the user's manager.

The documented fleet includes several historical device names but no verified
current SSH endpoints/accounts. This package deliberately runs **on each target**;
use your existing access/inventory to deliver it. Do not turn device display names
into SSH coordinates. Offline devices can wait; an updater refuses to proceed
until their lakes are reachable and compatible.

After each success, `terva-lampi --version` must show v0.9.0 and commit
`6599d7c2cebb`. Verify that device's dashboard version, last contact and normal
sync behavior. Compare agent RSS and lake queue age/readiness to the earlier
baseline. The default normalization budget limits logical input, not RSS; leave
runtime/debounce tuning separate from this binary rollout.

## Rollback

Use the checkpoint path printed by the updater:

```bash
python3 deploy/updates/update-agent-v0.9.0.py --rollback /absolute/checkpoint
python3 deploy/updates/update-agent-v0.9.0.py --rollback /absolute/checkpoint --apply
```

This checks the saved binary hash and destination, pauses capture if active,
keeps a verified recovery copy of the current binary, restores the old binary
atomically and returns capture to its prior active state. If replacement or
restart fails, it attempts to recover the current binary and service. It preserves current config and watermarks. Check the running version and
next sync. If the checkpoint has expired, the built-in updater also keeps
`terva-lampi.prev` beside the installed binary; restore that binary with the
service stopped. Scratch checkpoints are swept after a week idle, so complete
canary verification and any rollback promptly. Keep long-term backups through
your existing backup procedure.

No live deployment is performed when this package is prepared or tested.
Run isolated control-flow tests with:

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s deploy/updates -p 'test_*.py'
```
