---
schema: 3
id: TKT-01M56NN116DEAN872R5BM126SE
title: Prepare v0.9.0 workstation and fleet update scripts
type: task
status: in-progress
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
claim:
  actor: agent:codex/memory-e2fc465b
  branch: t3code/explore-lampi-memory-footprint
  worktree: /home/sothr/.t3/worktrees/lampi/t3code-e2fc465b
  commit: 9b0d0ea7ec3145b501102bf88fce37e2202a49f3
  session: null
  claimed_at: 2026-10-18T04:52:30Z
  expires_at: null
archive: null
created_at: 2026-10-18T04:52:20Z
updated_at: 2026-10-18T05:08:17Z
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

- [ ] A checksummed workstation lake update package pins the published release and preserves backup, health/auth/schema/identity checks and rollback.
- [ ] A version-pinned per-agent update script preserves config/token/state, verifies lake compatibility and the installed release, and documents fleet rollout and rollback.
- [ ] Scripts pass syntax and isolated rehearsal checks; no live update is executed and the package location and commands are recorded.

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
