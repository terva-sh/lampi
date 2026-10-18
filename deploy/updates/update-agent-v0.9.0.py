#!/usr/bin/env python3
"""Prepare/perform a backed-up v0.9.0 capture-agent update on Linux or macOS.

Run as the capture-agent owner, with the same environment as its service.
The default is a read-only preflight. --apply stops and updates the service.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time

VERSION = "v0.9.0"
COMMIT = "6599d7c2cebb"
UNIT = "terva-lampi-agent.service"
LABEL = "sh.terva.lampi.agent"


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


def run(args, *, check=True, timeout=600):
    result = subprocess.run([str(x) for x in args], capture_output=True, text=True,
                            timeout=timeout)
    if check and result.returncode:
        # CLI diagnostics may name private projects; keep them out of reports.
        raise RuntimeError(f"{Path(args[0]).name} {args[1]} failed (exit {result.returncode})")
    return result


def copied(source, target):
    if source.is_symlink():
        raise RuntimeError(f"Refusing symlink backup source: {source}")
    if source.is_dir():
        if any(p.is_symlink() for p in source.rglob("*")):
            raise RuntimeError("Backup source contains symlinks; resolve the deployment paths first")
        shutil.copytree(source, target)
        originals = [p for p in source.rglob("*") if p.is_file() and not p.is_symlink()]
        for p in originals:
            if digest(p) != digest(target / p.relative_to(source)):
                raise RuntimeError("Backup verification failed")
    else:
        shutil.copy2(source, target)
        if digest(source) != digest(target):
            raise RuntimeError("Backup verification failed")


def atomic_binary(source, destination):
    fd, name = tempfile.mkstemp(prefix=".lampi-update-", dir=destination.parent)
    try:
        with os.fdopen(fd, "wb") as out, source.open("rb") as inp:
            shutil.copyfileobj(inp, out)
            out.flush()
            os.fsync(out.fileno())
        os.chmod(name, 0o755)
        os.replace(name, destination)
    finally:
        Path(name).unlink(missing_ok=True)


class Service:
    def __init__(self, manager, plist):
        self.manager, self.plist = manager, plist
        self.domain = f"gui/{os.getuid()}"

    def active(self):
        if self.manager == "systemd":
            state = run(["systemctl", "--user", "is-active", UNIT], check=False).stdout.strip()
            if state not in ("active", "inactive", "failed"):
                raise RuntimeError("Service state is not stable; inspect the user unit")
            return state == "active"
        return run(["launchctl", "print", f"{self.domain}/{LABEL}"], check=False).returncode == 0

    def stop(self):
        if self.manager == "systemd":
            run(["systemctl", "--user", "stop", UNIT])
        else:
            run(["launchctl", "bootout", f"{self.domain}/{LABEL}"])

    def start(self):
        if self.manager == "systemd":
            run(["systemctl", "--user", "start", UNIT])
        else:
            run(["launchctl", "bootstrap", self.domain, self.plist])

    def verify_binary(self, binary):
        if self.manager == "systemd":
            pid = run(["systemctl", "--user", "show", "--property=MainPID", "--value", UNIT]).stdout.strip()
            if not pid.isdigit() or int(pid) < 1 or digest(Path(f"/proc/{pid}/exe")) != digest(binary):
                raise RuntimeError("The running service binary differs from --binary")
        else:
            output = run(["launchctl", "print", f"{self.domain}/{LABEL}"]).stdout
            match = re.search(r"(?m)^\s*pid = (\d+)$", output)
            if not match:
                raise RuntimeError("The launchd agent has no running PID")
            executable = run(["ps", "-ww", "-p", match[1], "-o", "comm="]).stdout.strip()
            if Path(executable).resolve() != binary.resolve():
                raise RuntimeError("The running launchd executable differs from --binary")
            # lsof reports the executable's open vnode, including an unlinked
            # old image after an atomic pathname replacement. A path alone
            # cannot distinguish it from the new on-disk binary.
            fields = run(["lsof", "-a", "-p", match[1], "-d", "txt", "-F", "fDi"]).stdout
            images = []
            image = {}
            for field in fields.splitlines():
                if field.startswith("f"):
                    if image:
                        images.append(image)
                    image = {}
                elif field[:1] in ("D", "i"):
                    image[field[0]] = field[1:]
            if image:
                images.append(image)
            installed = binary.stat()
            if not any(int(item.get("D", "-1"), 16) == installed.st_dev and
                       int(item.get("i", "-1")) == installed.st_ino for item in images):
                raise RuntimeError("Cannot establish the running macOS executable's file identity")


    def wait_binary(self, binary, timeout=30):
        deadline = time.monotonic() + timeout
        while True:
            try:
                self.verify_binary(binary)
                return
            except (RuntimeError, OSError):
                if time.monotonic() >= deadline:
                    raise
                time.sleep(0.5)


def check_lakes(binary):
    status = run([binary, "status"], timeout=120).stdout
    blocks = re.split(r"(?m)^lake: ", status)[1:]
    if not blocks:
        raise RuntimeError("No configured lakes reported; do not register or adopt during an update")
    names = []
    for block in blocks:
        name = block.splitlines()[0]
        if not re.fullmatch(r"[A-Za-z0-9_-]+", name):
            raise RuntimeError("Unexpected lake name in status")
        match = re.search(r"(?m)^lake_release: v(\d+)\.(\d+)\.(\d+)([^\n]*)$", block)
        if not match or match[4] or tuple(map(int, match.group(1, 2, 3))) < (0, 9, 0):
            raise RuntimeError("Every configured lake must report a stable release >= v0.9.0 first")
        if not re.search(r"(?m)^health: (?:ok|http 200)$", block):
            raise RuntimeError("A configured lake is not healthy")
        names.append(name)
    return names


def wait_sync(state, lakes, started, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        complete = True
        for name in lakes:
            folder = state / "lakes" / name
            sync = folder / "last_sync.json"
            attempt = folder / "last_attempt.json"
            try:
                if sync.stat().st_mtime_ns < started:
                    complete = False
                if attempt.exists() and json.loads(attempt.read_text()).get("error"):
                    complete = False
            except (FileNotFoundError, json.JSONDecodeError):
                complete = False
        if complete:
            return
        time.sleep(2)
    raise RuntimeError("No fresh successful sync for every lake before timeout; inspect the private agent journal")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--binary", type=Path, default=Path.home() / ".local/bin/terva-lampi")
    parser.add_argument("--token-file", type=Path, action="append", default=[],
                        help="also back up an external token file (repeatable)")
    parser.add_argument("--manager", choices=["systemd", "launchd"],
                        default="launchd" if sys.platform == "darwin" else "systemd")
    parser.add_argument("--plist", type=Path, default=Path.home() / "Library/LaunchAgents/sh.terva.lampi.agent.plist")
    parser.add_argument("--timeout", type=int, default=600)
    parser.add_argument("--rollback", type=Path, help="restore only the previous binary from this checkpoint")
    args = parser.parse_args()
    if sys.platform not in ("linux", "darwin"):
        raise RuntimeError("This updater supports Linux systemd and macOS launchd")
    if os.geteuid() == 0:
        raise RuntimeError("Run as the capture-agent owner, without sudo")
    if args.timeout < 1 or args.binary.is_symlink() or not args.binary.is_file():
        raise RuntimeError("Require a regular installed binary and a positive timeout")
    config = Path(os.environ.get("XDG_CONFIG_HOME", str(Path.home() / ".config"))) / "terva-lampi"
    state = Path(os.environ.get("XDG_STATE_HOME", str(Path.home() / ".local/state"))) / "terva-lampi"
    if not (config / "config.json").is_file() or not state.is_dir():
        raise RuntimeError("Existing capture configuration and state are required")
    service = Service(args.manager, args.plist)
    active = service.active()
    if args.manager == "launchd" and not args.plist.is_file():
        raise RuntimeError("The launchd plist is missing")
    if active:
        service.verify_binary(args.binary)
    version = run([args.binary, "--version"]).stdout.strip()
    if args.rollback:
        before = args.rollback / "binary.before"
        meta = json.loads((args.rollback / "checkpoint.json").read_text())
        if str(args.binary.absolute()) != meta["binary"] or digest(before) != meta["sha256"]:
            raise RuntimeError("Rollback binary/path differs from the verified checkpoint")
        print(f"Rollback preflight: {version}; checkpoint {args.rollback}")
        if args.apply:
            os.umask(0o077)
            scratch = Path.home() / ".cache/agent-scratch/lampi"
            scratch.mkdir(parents=True, exist_ok=True)
            rescue = Path(tempfile.mkdtemp(prefix="agent-rollback-rescue-", dir=scratch))
            copied(args.binary, rescue / "binary.before")
            print(f"Rollback recovery copy: {rescue}")
            try:
                if active:
                    service.stop()
                atomic_binary(before, args.binary)
                if active:
                    service.start()
                    service.wait_binary(args.binary)
            except BaseException:
                try:
                    if service.active():
                        service.stop()
                    if digest(args.binary) != digest(rescue / "binary.before"):
                        atomic_binary(rescue / "binary.before", args.binary)
                    if active:
                        service.start()
                        service.wait_binary(args.binary)
                    print("Rollback failed; prior usable binary/service restored", file=sys.stderr)
                except BaseException:
                    print(f"Rollback recovery failed; capture may be paused. Recovery copy: {rescue}", file=sys.stderr)
                raise
            print("Previous binary restored; configuration and watermarks preserved")
        return
    lakes = check_lakes(args.binary)
    print(f"Preflight: {version}; target {VERSION} ({COMMIT}); {len(lakes)} compatible lake(s); service active={active}")
    if not args.apply:
        print("No update performed. Re-run with --apply after checking the service environment matches this shell.")
        return
    if not active:
        raise RuntimeError("Update expects an active capture service so restart and sync can be verified")
    os.umask(0o077)
    scratch = Path.home() / ".cache/agent-scratch/lampi"
    scratch.mkdir(parents=True, exist_ok=True)
    backup_bytes = sum(p.stat().st_size for folder in (config, state) for p in folder.rglob("*") if p.is_file())
    if shutil.disk_usage(scratch).free < backup_bytes + (256 << 20):
        raise RuntimeError("Insufficient space for agent checkpoint and update download")
    checkpoint = Path(tempfile.mkdtemp(prefix="agent-pre-v0.9.0-", dir=scratch))
    print(f"Checkpoint: {checkpoint}")
    stopped = False
    update_started = False
    try:
        stopped = True
        service.stop()
        copied(config, checkpoint / "config")
        copied(state, checkpoint / "state")
        copied(args.binary, checkpoint / "binary.before")
        # Read only to locate token files; never print configuration contents.
        settings = json.loads((config / "config.json").read_text())
        tokens = list(args.token_file)
        for item in [settings, *settings.get("lakes", {}).values()]:
            if item.get("token_file"):
                tokens.append(Path(item["token_file"]).expanduser())
        if os.environ.get("LAMPI_TOKEN_FILE"):
            tokens.append(Path(os.environ["LAMPI_TOKEN_FILE"]).expanduser())
        for i, token in enumerate(dict.fromkeys(tokens)):
            if not token.is_absolute() or not token.is_file():
                raise RuntimeError("External token paths must be absolute existing files")
            copied(token, checkpoint / f"external-token-{i}")
        meta = {"binary": str(args.binary.absolute()), "sha256": digest(args.binary), "version": version}
        (checkpoint / "checkpoint.json").write_text(json.dumps(meta, indent=2) + "\n")
        update_started = True
        run([args.binary, "self-update", "--version", VERSION, "--no-restart"])
        got = run([args.binary, "--version"]).stdout.strip()
        if got != f"terva-lampi {VERSION} ({COMMIT})":
            raise RuntimeError("Installed binary does not identify the pinned release commit")
        if digest(config / "config.json") != digest(checkpoint / "config/config.json"):
            raise RuntimeError("Capture configuration changed during update")
        started = time.time_ns()
        service.start()
        wait_sync(state, lakes, started, args.timeout)
        if not service.active():
            raise RuntimeError("Updated capture service is inactive")
        service.verify_binary(args.binary)
        (checkpoint / "SUCCESS").write_text(got + "\n")
        print(f"Updated: {got}; fresh sync verified for every lake. Checkpoint: {checkpoint}")
    except BaseException:
        if stopped:
            # Stop even if start raised: it may have launched a process first.
            try:
                if service.active():
                    service.stop()
                if update_started:
                    atomic_binary(checkpoint / "binary.before", args.binary)
                service.start()
                service.wait_binary(args.binary)
                print("Previous binary and service restored; checkpoint retained", file=sys.stderr)
            except BaseException:
                print(f"Automatic rollback failed; capture may be paused. Checkpoint: {checkpoint}", file=sys.stderr)
        raise


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print(f"Update stopped: {exc}", file=sys.stderr)
        sys.exit(1)
