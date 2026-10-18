"""Isolated upgrade/rollback control-flow checks; never contacts a real service."""
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("update", Path(__file__).with_name("update-agent-v0.9.0.py"))
update = importlib.util.module_from_spec(spec)
spec.loader.exec_module(update)
ROOT = Path.home() / ".cache/agent-scratch/lampi"


class UpdateTest(unittest.TestCase):
    def test_lake_compatibility(self):
        for version, allowed in [("v0.8.0", False), ("v0.9.0-rc1", False), ("v0.9.0", True), ("v0.10.0", True)]:
            with self.subTest(version=version):
                output = f"lake: default\nhealth: ok\nlake_release: {version}\n"
                with patch.object(update, "run", return_value=subprocess.CompletedProcess([], 0, output, "")):
                    if allowed:
                        self.assertEqual(update.check_lakes(Path("binary")), ["default"])
                    else:
                        with self.assertRaises(RuntimeError):
                            update.check_lakes(Path("binary"))
        output = "lake: a\nhealth: ok\nlake_release: v0.9.0\nlake: b\nhealth: unreachable\n"
        with patch.object(update, "run", return_value=subprocess.CompletedProcess([], 0, output, "")):
            with self.assertRaises(RuntimeError):
                update.check_lakes(Path("binary"))

    def test_checkpoint_refuses_symlink_contents(self):
        ROOT.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="updater-symlink-", dir=ROOT) as temp:
            root = Path(temp)
            source = root / "source"
            source.mkdir()
            (root / "external").write_text("synthetic fixture")
            (source / "token").symlink_to(root / "external")
            with self.assertRaises(RuntimeError):
                update.copied(source, root / "backup")
            self.assertFalse((root / "backup").exists())

    def exercise_explicit_rollback(self, failure=None):
        ROOT.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="updater-rollback-", dir=ROOT) as temp:
            home = Path(temp)
            config = home / ".config/terva-lampi"
            state = home / ".local/state/terva-lampi"
            config.mkdir(parents=True)
            state.mkdir(parents=True)
            (config / "config.json").write_text("{}")
            (state / "watermark").write_text("newest state")
            binary = home / "terva-lampi"
            binary.write_text("new binary")
            checkpoint = home / "checkpoint"
            checkpoint.mkdir()
            before = checkpoint / "binary.before"
            before.write_text("old binary")
            (checkpoint / "checkpoint.json").write_text(json.dumps({"binary": str(binary), "sha256": update.digest(before)}))
            service = unittest.mock.Mock()
            service.active.return_value = True
            argv = ["update", "--binary", str(binary), "--rollback", str(checkpoint), "--apply"]
            if failure == "start":
                service.start.side_effect = [RuntimeError("start failed"), None]
            replace = update.atomic_binary
            if failure == "install":
                replace = unittest.mock.Mock(side_effect=RuntimeError("full binary filesystem"))
            with patch.object(update.Path, "home", return_value=home), patch.dict(os.environ, {}, clear=True), patch.object(update.os, "geteuid", return_value=1000), patch.object(update, "Service", return_value=service), patch.object(update, "run", return_value=subprocess.CompletedProcess([], 0, "terva-lampi v0.9.0", "")), patch.object(update, "atomic_binary", side_effect=replace), patch("sys.argv", argv):
                if failure:
                    with self.assertRaises(RuntimeError):
                        update.main()
                else:
                    update.main()
            self.assertEqual(binary.read_text(), "new binary" if failure else "old binary")
            self.assertEqual((state / "watermark").read_text(), "newest state")
            service.stop.assert_called()
            service.start.assert_called()

    def test_explicit_rollback_preserves_current_watermarks(self):
        self.exercise_explicit_rollback()

    def test_explicit_rollback_install_failure_resumes_service(self):
        self.exercise_explicit_rollback(failure="install")

    def test_explicit_rollback_start_failure_restores_prior_binary(self):
        self.exercise_explicit_rollback(failure="start")

    def test_macos_checks_executable_inode(self):
        ROOT.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="updater-macos-", dir=ROOT) as temp:
            binary = Path(temp) / "binary"
            binary.write_text("synthetic executable")
            st = binary.stat()
            service = update.Service("launchd", Path("unused"))
            for offset in (0, 1):
                results = [f"pid = 123\n", str(binary), f"p123\nftxt\nD0x{st.st_dev:x}\ni{st.st_ino + offset}\n"]
                with patch.object(update, "run", side_effect=[subprocess.CompletedProcess([], 0, text, "") for text in results]):
                    if offset:
                        with self.assertRaises(RuntimeError):
                            service.verify_binary(binary)
                    else:
                        service.verify_binary(binary)

    def test_macos_waits_for_pid_after_bootstrap(self):
        ROOT.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="updater-startup-", dir=ROOT) as temp:
            binary = Path(temp) / "binary"
            binary.write_text("synthetic executable")
            st = binary.stat()
            service = update.Service("launchd", Path("unused"))
            results = ["state = waiting\n", "pid = 123\n", str(binary), f"p123\nftxt\nD0x{st.st_dev:x}\ni{st.st_ino}\n"]
            with patch.object(update, "run", side_effect=[subprocess.CompletedProcess([], 0, text, "") for text in results]), patch.object(update.time, "sleep") as sleep:
                service.wait_binary(binary)
                sleep.assert_called_once()

    def exercise(self, failure=None, apply=True):
        ROOT.mkdir(parents=True, exist_ok=True)
        with tempfile.TemporaryDirectory(prefix="updater-test-", dir=ROOT) as temp:
            home = Path(temp)
            config = home / ".config/terva-lampi"
            state = home / ".local/state/terva-lampi"
            config.mkdir(parents=True)
            state.mkdir(parents=True)
            settings = {"server": "https://synthetic.invalid", "projects": {"allow": []}}
            (config / "config.json").write_text(json.dumps(settings))
            (config / "token").write_text("synthetic fixture only")
            (state / "watermark").write_text("keep this state")
            binary = home / "terva-lampi"
            binary.write_text("old binary")
            service = unittest.mock.Mock()
            service.active.return_value = True
            def run(args, **kwargs):
                if args[1] == "--version":
                    version = f"terva-lampi {update.VERSION} ({update.COMMIT})" if binary.read_text() == "new binary" else "terva-lampi v0.8.0 (before)"
                    return subprocess.CompletedProcess(args, 0, version, "")
                self.assertEqual(args[1], "self-update")
                # Even a partially successful install must be restored on failure.
                binary.write_text("new binary")
                if failure == "install":
                    raise RuntimeError("injected install failure")
                return subprocess.CompletedProcess(args, 0, "", "")
            argv = ["update", "--binary", str(binary)] + (["--apply"] if apply else [])
            with patch.object(update.Path, "home", return_value=home), patch.dict(os.environ, {}, clear=True), patch.object(update.os, "geteuid", return_value=1000), patch.object(update, "Service", return_value=service), patch.object(update, "run", side_effect=run), patch.object(update, "check_lakes", return_value=["default"]), patch.object(update, "wait_sync", side_effect=RuntimeError("sync failed") if failure == "sync" else None), patch("sys.argv", argv):
                if failure:
                    with self.assertRaises(RuntimeError):
                        update.main()
                else:
                    update.main()
            self.assertEqual(binary.read_text(), "new binary" if apply and not failure else "old binary")
            self.assertEqual(json.loads((config / "config.json").read_text()), settings)
            self.assertEqual((state / "watermark").read_text(), "keep this state")
            if apply:
                checkpoint = next((home / ".cache/agent-scratch/lampi").iterdir())
                self.assertEqual((checkpoint / "config/token").read_text(), "synthetic fixture only")
                self.assertEqual((checkpoint / "state/watermark").read_text(), "keep this state")
                self.assertEqual((checkpoint / "binary.before").read_text(), "old binary")
                self.assertEqual(checkpoint.stat().st_mode & 0o777, 0o700)
                self.assertEqual((checkpoint / "SUCCESS").exists(), failure is None)
                service.start.assert_called()
            else:
                service.stop.assert_not_called()
                self.assertFalse((home / ".cache").exists())

    def test_preflight_does_not_update(self):
        self.exercise(apply=False)

    def test_success_preserves_config_and_state(self):
        self.exercise()

    def test_install_failure_restores_binary(self):
        self.exercise(failure="install")

    def test_sync_failure_restores_binary(self):
        self.exercise(failure="sync")


if __name__ == "__main__":
    unittest.main()
