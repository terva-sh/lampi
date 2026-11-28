---
schema: 3
id: TKT-01M56NN116DEAN872R5BM126SE
title: Prepare v0.9.0 workstation and fleet update scripts
type: task
status: done
status_reason: null
priority: normal
due_on: null
labels:
  - area/ops
  - area/agent
assignees: []
milestone: null
parent: null
origin: null
dependencies: []
blocks_on: none
references: []
claim: null
archive: null
created_at: 2026-10-18T04:52:20Z
updated_at: 2026-10-18T13:46:35Z
created_by:
  id: agent:codex/memory-e2fc465b
  name: ""
updated_by:
  id: agent:codex/memory-e2fc465b
  name: ""
extensions: {}
---

## Description

The owner asked to prepare update scripts for this machine and the remaining capture agents after completing v0.9.0 publication. This request authorizes preparing and validating the scripts, not running them against live services. Use the established local deployment handoff for machine coordinates; do not guess remote SSH hosts or accounts. Preserve all capture policies, lake pins, identities and credentials. Keep host-specific scripts and any credential-bearing backups outside the repository under the documented handoff boundary, with durable rationale and credential-free commands in this ticket.

## Acceptance criteria

- [x] A checksummed workstation lake update package pins the published release and preserves backup, health/auth/schema/identity checks and rollback.
- [x] A version-pinned per-agent update script preserves config/token/state, verifies lake compatibility and the installed release, and documents fleet rollout and rollback.
- [x] Scripts pass syntax and isolated rehearsal checks; no live update is executed and the package location and commands are recorded.

## Implementation plan

After publication, download and verify all release archives. Adapt the established root-run local lake bundle for the current installed fe787a4 dogfood binary, retaining strict service/config preconditions, stopped-lake backup/fsck/counts/schema/identity checks, atomic installation, authentication/public health checks, and automatic binary rollback. Prepare a portable per-agent Python orchestrator for Linux systemd user units and macOS launchd using explicit or documented config/state/binary paths. Check all configured lakes run at least v0.9.0, take private verified stopped-agent backups, install the checksum-verified released binary atomically, preserve .prev and configuration, resume the prior service state, and verify a fresh successful sync. Provide dry-run/rollback modes, no guessed SSH inventory, and a fleet canary/serial rollout runbook. Validate with synthetic fake service/CLI fixtures, syntax checks, release archive smoke checks and existing local backup rehearsal. Publish the credential-free reusable script through a PR and retain local host coordinates only in the external handoff. Execute no live rollout.

## Notes

**agent:codex/memory-e2fc465b** at 2026-10-18T05:05:19Z

Prepared reusable deploy/updates/update-agent-v0.9.0.py and fleet runbook. It targets exact released commit 6599d7c2cebb, checks every lake for healthy stable >=v0.9.0, verifies the running executable, requires explicit --apply, pauses capture, verifies private config/token/state/binary copies, invokes checksum-verifying native self-update without restart, resumes and waits for every lake's successful fresh sync, verifies the running executable again, and restores the old binary on install/restart/sync failure. Explicit rollback preserves current watermarks. Symlink backup sources fail closed. Linux user systemd and macOS launchd use documented service names; other/custom layouts need their own procedure. Shell/service environment must match, including external token paths. No current SSH endpoint/account inventory exists in the deployment docs, so use the per-machine script with established access rather than guessing remote coordinates.

Seven isolated tests cover lake version/health compatibility, preflight, successful preservation, partially successful install rollback, sync-failure rollback, symlink refusal and explicit rollback without reverting watermarks. The workstation root wrapper will adapt the existing verified deployment script after release archive verification; no live rollout has run.

**agent:codex/memory-e2fc465b** at 2026-10-18T05:07:01Z

PR #213 (Prepare verified v0.9.0 agent rollout scripts) is linked to this thread. Initial review of 83587da found explicit rollback could leave capture stopped on install/start failure (high), and macOS path equality did not prove the running executable matched the checkpoint (medium). Added a verified current-binary rescue copy and recovery of the previous usable binary/service for explicit rollback failures. macOS now also compares the running process's lsof text-vnode device/inode against the installed binary; missing/incomplete identity fails closed. Ten isolated tests now pass, adding explicit rollback replacement/start failures and same-path different-inode rejection. macOS vnode parsing is fixture-tested; no live macOS validation is claimed.

**agent:codex/memory-e2fc465b** at 2026-10-18T05:08:17Z

Follow-up review of 2158276 confirmed both initial findings resolved and found an asynchronous launchd-startup race in explicit rollback. Added a bounded wait for a running executable after rollback/recovery starts; a new fixture test observes no PID after bootstrap, then the correct process and vnode. Eleven isolated tests pass. Native self-update was also exercised on a scratch copy of the published v0.8.0 binary: it downloaded/checksummed v0.9.0, installed bytes identical to the independently verified GitHub archive, and retained a runnable v0.8.0 .prev. This probe used --no-restart and changed no live service or installed binary. The proven local stopped-lake backup/fsck path passed again on synthetic data (3 entries, 0 bad).

**agent:codex/memory-e2fc465b** at 2026-10-18T05:10:42Z

Prepared and verified the external workstation package at /home/sothr/.local/state/agent-handoffs/lampi/update-v0.9.0-TdTphbvs, attached to this ticket. README.md gives exact lake-first and capture/fleet commands. update-workstation-lake.sh is the prior successful root-run procedure adapted to the installed fe787a4 dogfood lake and checksum-verified released v0.9.0 binary; its existing service snapshots match current service files. It retains stopped-lake backup/fsck/count/schema/identity/auth/public/icon/capture checks and automatic binary rollback. update-workstation-agent.sh verifies bundle checksums and invokes the reusable updater as the service owner. Bundle SHA256SUMS and both Bash syntax checks pass. The generic Python updater/FLEET.md can be copied to each target using established access; no SSH endpoints/accounts were guessed. No live upgrade or restart was performed.

Final updater source at 89adda1776a2d766656b80d494387d64b19eae58 has a clean full review: https://git.local.sothr.com/terva-sh/lampi/pulls/213#issuecomment-30989. All initial/second-review findings were accepted and fixed; recorded dispositions remain on the open PR. Eleven isolated tests pass. A complete real-binary rehearsal also passes: a real v0.8.0 capture process and v0.9.0 synthetic lake, private systemctl shim, actual status/version/health formats, verified stopped-agent checkpoint, actual checksum-verified native self-update, new real capture startup, fresh successful sync uploaded=0/manifests=0, unchanged config, executable identity, and explicit service/binary rollback to v0.8.0. Evidence is update-e2e.log in release-v090-v6HXDDxd under the agent-scratch/lampi root. Only the service-control shim is fake; no live manager is contacted. macOS remains fixture-tested rather than live-tested.

Script preparation is complete. PR #213 contains the reusable source, tests/runbook and durable release record; full repository CI is running and the PR remains open pending that gate. Script deployment/merging and executing the rollout are distinct from the requested preparation. Live lake remains v0.9.0-dogfood.fe787a4 and live capture remains v0.8.0. After the lake update, run the agent updater's preflight before --apply. Checkpoint rollback commands, external token/environment requirements and the scratch retention limit are documented in both runbooks.

**agent:codex/memory-e2fc465b** at 2026-10-18T05:53:19Z

### Live operator retry diagnosis

The owner ran the prepared workstation lake update. Backup/fsck, schema 21, catalog counts and identity/auth checks passed, but the public HTTPS health check failed with curl connection refused. The script restored the prior dogfood binary. Read-only verification confirms the lake and capture services are active on the prior versions, local health is HTTP 200, and the intended public hostname resolves but port 443 refuses connections. Tailscale serve currently lists an unrelated service only. No live update, proxy/routing change, or credential/config change was performed by this follow-up.

The package incorrectly deferred public availability verification until after installation. Add a mandatory HTTPS preflight before staging/stopping/checkpointing, keep the post-install HTTPS verification, and preserve certificate validation. Do not bypass the proxy check or infer new proxy coordinates; ask the owner which HTTPS route is intended. This avoids another expensive backup/install/rollback while the same external prerequisite is absent.

**agent:codex/memory-e2fc465b** at 2026-10-18T05:53:45Z

### Corrected operator bundle

Updated the existing operator bundle at /home/sothr/.local/state/agent-handoffs/lampi/update-v0.9.0-TdTphbvs in place. The lake script now requires public HTTPS /healthz HTTP 200 before staging a binary, creating a checkpoint or stopping capture. Connection/TLS errors and unexpected HTTP status fail with explicit diagnostics. Normal TLS validation and the post-install public health/icon checks remain mandatory. No bypass or speculative route change was added. README records the owner's failed attempt and retained checkpoint /var/lib/terva-lampi-pre-v0.9.0-Clpwf4iw. Original scripts/README/checksums were preserved in task scratch before modification.

Validation: Bash syntax and all bundle checksums pass. Real curl probes against an isolated HTTP fixture accept 200 and reject 503. The current unreachable HTTPS hostname is rejected by the same function. Ordering inspection verifies preflight precedes staging/checkpoint/stop, and post-install verification remains present. Scratch evidence: /home/sothr/.cache/agent-scratch/lampi/https-preflight-KqTBabHP/validation.log. Live services were only inspected, not stopped or changed. Waiting for the owner to identify the intended HTTPS route before any retry recommendation; preparation completion does not imply rollout success.

**agent:codex/memory-e2fc465b** at 2026-10-18T13:46:35Z

### Ledger-backed HTTPS diagnosis

The owner confirmed https://lampi.brokkr.local.sothr.com is the intended URL and requested inspection of the local ledger. The documented ledger at /home/sothr/workspace/ledger identifies the local proxy in TKT-01M2AX0NJKC4D4X5QNSKZXDX1A — Deploy Traefik with Cloudflare ACME. Installed configuration confirms Traefik, with lampi's dynamic router at /home/sothr/.config/traefik/dynamic/lampi.yml forwarding to http://127.0.0.1:8787 through websecure and websecure-ts. Static entrypoints bind LAN 192.168.2.23:443 and tailnet 100.93.117.77:443. The wildcard certificate uses the configured Cloudflare DNS-01 resolver. No credential or ACME state file was read.

The enabled user unit traefik.service is failed after five automatic restarts. Last attempt: 2026-10-17 21:59:50 CDT. Its application log explicitly reports: listen tcp 192.168.2.23:80: bind: cannot assign requested address. Both configured network addresses are present now. This is consistent with a network startup race; the unit's user-manager network-online.target is inactive while the system-manager target is active, so its existing After/Wants do not establish system network readiness. Proposed immediate recovery is systemctl --user reset-failed traefik.service followed by systemctl --user start traefik.service and HTTPS /healthz verification. This inspection did not start services or change configuration. A durable readiness/retry improvement is separate infrastructure work.

Ledger tree contained unrelated untracked .tickets/canvas/ and was left untouched. Its lampi dynamic configuration comment references a ticket not found in that checkout; live configuration and the Traefik deployment ticket establish the routing independently.

## Summary

Prepared the checksummed workstation lake/agent bundle at /home/sothr/.local/state/agent-handoffs/lampi/update-v0.9.0-TdTphbvs and reusable deploy/updates/update-agent-v0.9.0.py, tests and fleet runbook in PR #213. The package pins published v0.9.0/6599d7c, preserves trust/policies/config/token/state, verifies backups and service/release/sync identity, and provides automatic plus explicit binary rollback. Clean review at 89adda1 follows all accepted fixes. Eleven isolated tests and a full real v0.8.0-to-v0.9.0 agent update/sync/rollback against a synthetic lake pass; root Bash syntax and stopped-lake backup/fsck checks pass. macOS is fixture-tested only. No live update or restart executed. PR #213 remains open pending full repository CI; the reviewable scripts/package are ready for the requested operator rollout preparation.
