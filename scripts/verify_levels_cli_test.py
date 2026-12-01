from __future__ import annotations

import json
import subprocess
import tempfile
import unittest
from pathlib import Path

from scripts import verify_levels_cli as cli


def fake_ok_runner(command: list[str], cwd: Path, timeout: int = 300, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
    if "production_readiness_cli.py" in " ".join(command):
        return subprocess.CompletedProcess(
            command,
            0,
            stdout=json.dumps({"status": "warn", "summary": {"ok": 5, "warn": 3, "fail": 0}}),
            stderr="",
        )
    return subprocess.CompletedProcess(command, 0, stdout="ok", stderr="")


class VerifyLevelsCLITest(unittest.TestCase):
    def test_select_levels_cumulative_and_only(self) -> None:
        self.assertEqual(cli.select_levels("l0", False), ["l0"])
        self.assertEqual(cli.select_levels("l2", False), ["l0", "l1", "l2"])
        self.assertEqual(cli.select_levels("l2", True), ["l2"])
        with self.assertRaises(ValueError):
            cli.select_levels("l9", False)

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

    def test_execute_levels_aggregates_failures_and_l3_warnings(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "scripts").mkdir(parents=True)
            (root / "scripts" / "ts_ratchet_baseline.json").write_text(json.dumps({"allowedLegacyFiles": []}), encoding="utf-8")

            report = cli.execute_levels(root, "l3", only_level=False, runner_exec=fake_ok_runner)
            self.assertEqual(report["schema"], cli.SCHEMA)
            self.assertEqual(report["levelsExecuted"], ["l0", "l1", "l2", "l3"])
            self.assertEqual(report["status"], "warn")
            self.assertEqual(report["exitCode"], 0)

            def failing_runner(command: list[str], cwd: Path, timeout: int = 300, env: dict[str, str] | None = None) -> subprocess.CompletedProcess[str]:
                if command[:3] == ["npm", "run", "typecheck"]:
                    return subprocess.CompletedProcess(command, 2, stdout="", stderr="TS2322: Type error")
                return fake_ok_runner(command, cwd, timeout, env)

            failed = cli.execute_levels(root, "l0", only_level=True, runner_exec=failing_runner)
            self.assertEqual(failed["status"], "fail")
            self.assertEqual(failed["exitCode"], 1)
            self.assertEqual(failed["summary"]["fail"], 1)


if __name__ == "__main__":
    unittest.main()
