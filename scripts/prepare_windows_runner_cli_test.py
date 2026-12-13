import json
import pathlib
import sys
import tempfile
import unittest
from io import StringIO
from unittest.mock import patch

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))

import prepare_windows_runner_cli


class PrepareWindowsRunnerCliTest(unittest.TestCase):
    def test_prepare_copies_all_required_runtime_files_and_verifies_completeness(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            target = pathlib.Path(temp_dir) / "packaging-runner"
            result = prepare_windows_runner_cli.prepare_windows_runner(
                runner_dir=target,
                api_url="https://api.example.test",
                s3_public_url="https://s3.example.test",
                windows_packager_cmd="",
                runner_token_file="vela-runner-auth",
                computer_name="WIN-BUILD-01",
            )
            self.assertEqual(result["status"], "ok")
            self.assertEqual(result["missingFiles"], [])
            self.assertEqual(set(result["copiedFiles"]), set(prepare_windows_runner_cli.REQUIRED_RUNNER_FILES))
            self.assertEqual(prepare_windows_runner_cli.verify_runner_dir(target), [])

            env_text = (target / "runner.env").read_text(encoding="utf-8")
            self.assertIn("PACKAGING_API_URL=https://api.example.test", env_text)
            self.assertIn("RUNNER_ID=windows-WIN-BUILD-01", env_text)
            self.assertIn("TARGET=windows", env_text)
            self.assertIn("PACKAGING_API_TOKEN_FILE=vela-runner-auth", env_text)
            self.assertNotIn("AUTH_RUNNER_TOKEN=", env_text)

            run_once_text = (target / "run-once.ps1").read_text(encoding="utf-8")
            self.assertIn("package-runner.ts", run_once_text)

    def test_verify_detects_missing_runtime_files(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            target = pathlib.Path(temp_dir) / "incomplete-runner"
            target.mkdir()
            (target / "package-runner.ts").write_text("// stub\n", encoding="utf-8")
            missing = prepare_windows_runner_cli.verify_runner_dir(target)
            self.assertIn("windows-installer.ts", missing)
            self.assertIn("dagger/linux-package.ts", missing)
            self.assertIn("fixtures/linux_package_packager.py", missing)

            stdout = StringIO()
            with patch("sys.stdout", stdout):
                code = prepare_windows_runner_cli.main(["verify", "--runner-dir", str(target), "--json"])
            self.assertEqual(code, 1)
            payload = json.loads(stdout.getvalue())
            self.assertEqual(payload["status"], "fail")
            self.assertIn("windows-installer.ts", payload["missingFiles"])

    def test_prepare_fails_when_source_dir_is_incomplete(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            source = pathlib.Path(temp_dir) / "src"
            target = pathlib.Path(temp_dir) / "dst"
            source.mkdir()
            (source / "package-runner.ts").write_text("// stub\n", encoding="utf-8")
            with self.assertRaises(FileNotFoundError):
                prepare_windows_runner_cli.prepare_windows_runner(runner_dir=target, source_runner_dir=source)

    def test_prepare_rejects_unsafe_token_filename(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            target = pathlib.Path(temp_dir) / "dst"
            with self.assertRaises(ValueError):
                prepare_windows_runner_cli.prepare_windows_runner(
                    runner_dir=target,
                    runner_token_file="../evil.token",
                )

    def test_cli_prepare_and_verify_json_roundtrip(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            target = pathlib.Path(temp_dir) / "runner-out"
            stdout = StringIO()
            with patch("sys.stdout", stdout):
                code = prepare_windows_runner_cli.main(
                    ["prepare", "--runner-dir", str(target), "--computer-name", "WIN-CLI", "--json"]
                )
            self.assertEqual(code, 0)
            payload = json.loads(stdout.getvalue())
            self.assertEqual(payload["status"], "ok")
            self.assertEqual(len(payload["copiedFiles"]), len(prepare_windows_runner_cli.REQUIRED_RUNNER_FILES))

            verify_out = StringIO()
            with patch("sys.stdout", verify_out):
                verify_code = prepare_windows_runner_cli.main(["verify", "--runner-dir", str(target), "--json"])
            self.assertEqual(verify_code, 0)
            verify_payload = json.loads(verify_out.getvalue())
            self.assertEqual(verify_payload["status"], "ok")
            self.assertEqual(verify_payload["missingFiles"], [])

    def test_powershell_prepare_script_matches_required_files_and_mentions_nsis_not_wix(self):
        ps1_path = prepare_windows_runner_cli.repo_root() / "infra" / "windows" / "prepare-runner.ps1"
        content = ps1_path.read_text(encoding="utf-8")
        for rel in prepare_windows_runner_cli.REQUIRED_RUNNER_FILES:
            win_rel = rel.replace("/", "\\")
            self.assertIn(win_rel, content, f"prepare-runner.ps1 missing {win_rel}")
        self.assertIn("Inno Setup/NSIS", content)
        self.assertNotIn("WiX", content)


if __name__ == "__main__":
    unittest.main()
