import pathlib
import subprocess
import tempfile
import unittest
from unittest import mock

import scripts.git_hooks_cli as git_hooks_cli


class GitHooksCLITest(unittest.TestCase):
    def test_blocks_sensitive_files_and_non_ts_business_files(self) -> None:
        errors = git_hooks_cli.check_staged_paths(
            [
                ".env",
                "deploy/.env.prod",
                "credentials.txt",
                "certs/server.key",
                "studio/src/components/bad.js",
                "studio/tests/e2e/bad.mjs",
                "runner/helper.mjs",
            ]
        )
        self.assertEqual(len(errors), 7, errors)

    def test_allows_safe_files_and_env_example(self) -> None:
        errors = git_hooks_cli.check_staged_paths(
            [
                ".env.example",
                "infra/deploy/.env.production.example",
                "studio/src/components/Good.tsx",
                "studio/tests/e2e/smoke.spec.ts",
                "studio/vite.config.js",
                "runner/package-runner.ts",
                "conductor/internal/api/server.go",
                "scripts/git_hooks_cli.py",
            ]
        )
        self.assertEqual(errors, [])

    def test_detects_high_confidence_secret_additions_only(self) -> None:
        diff = "\n".join(
            [
                "+++ b/demo.txt",
                "-glpat-removed12345678901234567890",
                "+safe_placeholder=secret:gitlab/pat",
                "+token=glpat-leaked12345678901234567890",
                "+-----BEGIN PRIVATE KEY-----",
            ]
        )
        findings = git_hooks_cli.check_diff_secrets(diff)
        self.assertEqual(len(findings), 2, findings)
        self.assertTrue(any("gitlab-pat" in item for item in findings))
        self.assertTrue(any("private-key" in item for item in findings))

    def test_trust_chain_files_present_and_valid(self) -> None:
        repo_root = pathlib.Path(__file__).resolve().parents[1]
        errors = git_hooks_cli.check_trust_chain_files(repo_root)
        self.assertEqual(errors, [])

    def test_pre_commit_runs_runner_check_for_staged_runner_files(self) -> None:
        calls: list[tuple[list[str], pathlib.Path]] = []

        def fake_run(cmd: list[str], *, cwd: pathlib.Path = git_hooks_cli.REPO_ROOT) -> subprocess.CompletedProcess[str]:
            calls.append((cmd, cwd))
            if cmd[:3] == ["git", "diff", "--cached"] and "--name-only" in cmd:
                return subprocess.CompletedProcess(cmd, 0, stdout="runner/package-runner.ts\n", stderr="")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

        with mock.patch.object(git_hooks_cli, "run_cmd", side_effect=fake_run):
            rc = git_hooks_cli.cmd_pre_commit()

        self.assertEqual(rc, 0)
        self.assertIn((["bun", "run", "check"], git_hooks_cli.REPO_ROOT / "runner"), calls)

    def test_trust_chain_rejects_gitlab_ci_or_true_and_missing_e2e_scripts(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            (root / ".githooks").mkdir(parents=True)
            (root / ".github" / "workflows").mkdir(parents=True)
            (root / ".githooks" / "pre-commit").write_text("python3 scripts/git_hooks_cli.py pre-commit\n", encoding="utf-8")
            (root / ".githooks" / "pre-push").write_text("python3 scripts/git_hooks_cli.py pre-push\n", encoding="utf-8")
            (root / ".github" / "workflows" / "vela-ci.yml").write_text(
                "concurrency:\n  cancel-in-progress: true\nverify_cli.py\ngit_hooks_cli.py\ngo test -race\nbun test\nlifecycle_cli.py\nrunner_e2e_cli.py\n",
                encoding="utf-8",
            )
            (root / ".gitlab-ci.yml").write_text(
                "default:\n  interruptible: true\nstages:\n  - fast-gate\n  - verify\n  - python3 scripts/git_hooks_cli.py check\n  - python3 scripts/verify_cli.py check --only-suite static --json || true\n",
                encoding="utf-8",
            )

            errors = git_hooks_cli.check_trust_chain_files(root)
            self.assertTrue(any("forbidden pattern" in err for err in errors), errors)
            self.assertTrue(any("lifecycle_cli.py" in err for err in errors), errors)
            self.assertTrue(any("runner_e2e_cli.py" in err for err in errors), errors)


if __name__ == "__main__":
    unittest.main()
