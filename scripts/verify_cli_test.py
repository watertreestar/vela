from __future__ import annotations

import json
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts import verify_cli as cli


def fake_ok_runner(command: list[str], cwd: Path, timeout: int = 300, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    if "production_readiness_cli.py" in " ".join(command):
        return subprocess.CompletedProcess(
            command,
            0,
            stdout=json.dumps({"status": "warn", "summary": {"ok": 5, "warn": 3, "fail": 0}}),
            stderr="",
        )
    return subprocess.CompletedProcess(command, 0, stdout="ok", stderr="")


class VerifyCLITest(unittest.TestCase):
    def test_select_suites_cumulative_and_only(self) -> None:
        self.assertEqual(cli.select_suites("static", False), ["static"])
        self.assertEqual(cli.select_suites("e2e", False), ["static", "unit", "e2e"])
        self.assertEqual(cli.select_suites("e2e", True), ["e2e"])
        with self.assertRaises(ValueError):
            cli.select_suites("unknown", False)

    def test_ts_ratchet_blocks_new_js_and_allows_ts(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "studio" / "src").mkdir(parents=True)
            (root / "runner").mkdir(parents=True)
            (root / "scripts").mkdir(parents=True)
            (root / "studio" / "src" / "legacy.jsx").write_text("export default 1;\n", encoding="utf-8")
            (root / "studio" / "src" / "newFeature.tsx").write_text("export const x: number = 1;\n", encoding="utf-8")
            baseline = root / "scripts" / "ts_ratchet_baseline.json"
            baseline.write_text(json.dumps({"allowedLegacyFiles": ["studio/src/legacy.jsx"]}), encoding="utf-8")

            ok_res = cli.check_ts_ratchet(root, baseline)
            self.assertEqual(ok_res.status, "ok")

            (root / "studio" / "src" / "forbidden.js").write_text("export const bad = 1;\n", encoding="utf-8")
            fail_res = cli.check_ts_ratchet(root, baseline)
            self.assertEqual(fail_res.status, "fail")
            self.assertIn("studio/src/forbidden.js", fail_res.detail)

            (root / "studio" / "src" / "forbidden.js").unlink()
            (root / "studio" / "src" / "legacy.jsx").unlink()
            warn_res = cli.check_ts_ratchet(root, baseline)
            self.assertEqual(warn_res.status, "warn")

    def test_execute_suites_aggregates_failures_and_live_warnings(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "scripts").mkdir(parents=True)
            (root / "scripts" / "ts_ratchet_baseline.json").write_text(json.dumps({"allowedLegacyFiles": []}), encoding="utf-8")

            report = cli.execute_suites(root, "live", only_suite=False, runner_exec=fake_ok_runner)
            self.assertEqual(report["schema"], cli.SCHEMA)
            self.assertEqual(report["suitesExecuted"], ["static", "unit", "e2e", "live"])
            self.assertEqual(report["status"], "warn")
            self.assertEqual(report["exitCode"], 0)

            def failing_runner(command: list[str], cwd: Path, timeout: int = 300, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
                if command[:3] == ["npm", "run", "typecheck"]:
                    return subprocess.CompletedProcess(command, 2, stdout="", stderr="TS2322: Type error")
                return fake_ok_runner(command, cwd, timeout, env)

            failed = cli.execute_suites(root, "static", only_suite=True, runner_exec=failing_runner)
            self.assertEqual(failed["status"], "fail")
            self.assertEqual(failed["exitCode"], 1)
            self.assertEqual(failed["summary"]["fail"], 1)

    def test_unit_suite_includes_velactl_race_and_conductor_lifecycle_race(self) -> None:
        recorded: list[tuple[list[str], str]] = []

        def recording_runner(
            command: list[str], cwd: Path, timeout: int = 300, env: dict[str, str] | None = None
        ) -> subprocess.CompletedProcess[str]:
            recorded.append((command, cwd.name))
            return subprocess.CompletedProcess(command, 0, stdout="ok", stderr="")

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            report = cli.execute_suites(root, "unit", only_suite=True, runner_exec=recording_runner)
            gate_ids = [gate["id"] for gate in report["gates"]]
            self.assertIn("unit.velactl-unit", gate_ids)
            self.assertIn("unit.conductor-race", gate_ids)
            self.assertIn(
                (
                    [
                        "go",
                        "test",
                        "-race",
                        "-count=1",
                        "./internal/domain",
                        "./internal/store",
                        "./internal/resolver",
                        "./internal/manifest",
                        "./internal/lifecycle",
                    ],
                    "conductor",
                ),
                recorded,
            )
            self.assertIn((["go", "test", "-race", "./...", "-count=1"], "velactl"), recorded)

    def test_parse_args_accepts_ts_ratchet_action(self) -> None:
        args = cli.parse_args(["ts-ratchet"])
        self.assertEqual(args.action, "ts-ratchet")


if __name__ == "__main__":
    unittest.main()
