import pathlib
import unittest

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
                "runner/helper.mjs",
            ]
        )
        self.assertEqual(len(errors), 6, errors)

    def test_allows_safe_files_and_env_example(self) -> None:
        errors = git_hooks_cli.check_staged_paths(
            [
                ".env.example",
                "studio/src/components/Good.tsx",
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


if __name__ == "__main__":
    unittest.main()
