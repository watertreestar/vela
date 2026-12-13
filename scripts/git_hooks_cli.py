#!/usr/bin/env python3
"""Cross-platform local Git hook runner and CI trust-chain contract verifier for Vela."""

from __future__ import annotations

import argparse
import pathlib
import re
import shutil
import subprocess
import sys

REPO_ROOT = pathlib.Path(__file__).resolve().parents[1]

FORBIDDEN_PATH_PATTERNS = (
    re.compile(r"(^|/)\.env(?:\.[^/]+)?(?<!\.example)$", re.IGNORECASE),
    re.compile(r"(^|/)credentials\.txt$", re.IGNORECASE),
    re.compile(r"(^|/)\.auth/", re.IGNORECASE),
    re.compile(r"(^|/)id_(rsa|ed25519|ecdsa)$", re.IGNORECASE),
    re.compile(r"\.(pem|key|p12|pfx)$", re.IGNORECASE),
)

SECRET_CONTENT_PATTERNS = (
    ("private-key", re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----")),
    ("github-pat", re.compile(r"\bgh[pousr]_[A-Za-z0-9]{24,}\b")),
    ("gitlab-pat", re.compile(r"\bglpat-[A-Za-z0-9_-]{20,}\b")),
    ("aws-access-key", re.compile(r"\bAKIA[0-9A-Z]{16}\b")),
)

NON_TS_RATCHET_PATTERN = re.compile(r"^(studio/(src|tests)|runner)/.+\.(js|jsx|mjs)$")
NON_TS_ALLOWED_PATTERN = re.compile(r"(\.config\.|/\.tmp-check/)")

FORBIDDEN_GITLAB_CI_PATTERNS = (
    (
        "swallowed verification failure (|| true)",
        re.compile(
            r"(?:verify_cli\.py|git_hooks_cli\.py|ui_quality_gate\.py|observability_rules_cli\.py|alertmanager_config_cli\.py|fixture_golden_cli\.py|lifecycle_cli\.py|runner_e2e_cli\.py|unittest|go\s+test|go\s+vet|typecheck|bun\s+test|bun\s+run\s+check).*?\|\|\s*true"
        ),
    ),
)


def check_staged_paths(paths: list[str]) -> list[str]:
    """Validate staged file paths against secret-file and TS ratchet policies."""
    errors: list[str] = []
    for raw in paths:
        norm = raw.replace("\\", "/").strip()
        if not norm:
            continue
        for pat in FORBIDDEN_PATH_PATTERNS:
            if pat.search(norm):
                errors.append(f"forbidden sensitive file staged: {norm}")
                break
        if NON_TS_RATCHET_PATTERN.match(norm) and not NON_TS_ALLOWED_PATTERN.search(norm):
            errors.append(f"new/modified non-TS business file blocked by AGENTS.md ratchet: {norm}")
    return errors


def check_diff_secrets(diff_text: str) -> list[str]:
    """Scan added lines in a unified diff for high-confidence secret material."""
    findings: list[str] = []
    current_file = "<unknown>"
    for line in diff_text.splitlines():
        if line.startswith("+++ b/"):
            current_file = line[6:].strip()
            continue
        if not line.startswith("+") or line.startswith("+++"):
            continue
        added = line[1:]
        for label, pat in SECRET_CONTENT_PATTERNS:
            if pat.search(added):
                findings.append(f"potential secret ({label}) added in {current_file}")
    return findings


def run_cmd(cmd: list[str], *, cwd: pathlib.Path = REPO_ROOT) -> subprocess.CompletedProcess[str]:
    resolved = [shutil.which(cmd[0]) or cmd[0], *cmd[1:]] if cmd else cmd
    return subprocess.run(resolved, cwd=str(cwd), text=True, capture_output=True)


def cmd_install() -> int:
    res = run_cmd(["git", "config", "core.hooksPath", ".githooks"])
    if res.returncode != 0:
        print(res.stderr or res.stdout, file=sys.stderr)
        return res.returncode
    print("Configured git core.hooksPath=.githooks (local pre-commit & pre-push enabled)")
    return 0


def cmd_pre_commit() -> int:
    staged_res = run_cmd(["git", "diff", "--cached", "--name-only", "--diff-filter=ACMR"])
    if staged_res.returncode != 0:
        print("failed to inspect staged files", file=sys.stderr)
        return staged_res.returncode
    staged_files = [line.strip() for line in staged_res.stdout.splitlines() if line.strip()]
    if not staged_files:
        return 0

    errors = check_staged_paths(staged_files)

    diff_res = run_cmd(["git", "diff", "--cached", "--unified=0", "--no-color"])
    if diff_res.returncode == 0:
        errors.extend(check_diff_secrets(diff_res.stdout))

    ws_res = run_cmd(["git", "diff", "--cached", "--check"])
    if ws_res.returncode != 0:
        errors.append(f"git diff --cached --check failed:\n{(ws_res.stdout or ws_res.stderr).strip()}")

    if errors:
        print("pre-commit trust gate failed:", file=sys.stderr)
        for item in errors:
            print(f"  - {item}", file=sys.stderr)
        return 1

    touched_conductor = any(p.startswith("conductor/") for p in staged_files)
    touched_lsapctl = any(p.startswith("lsapctl/") for p in staged_files)
    touched_studio = any(p.startswith("studio/") for p in staged_files)
    touched_runner = any(p.startswith("runner/") for p in staged_files)

    if touched_conductor:
        r = run_cmd(["go", "vet", "./..."], cwd=REPO_ROOT / "conductor")
        if r.returncode != 0:
            print(f"conductor go vet failed:\n{r.stderr or r.stdout}", file=sys.stderr)
            return r.returncode
    if touched_lsapctl:
        r = run_cmd(["go", "vet", "./..."], cwd=REPO_ROOT / "lsapctl")
        if r.returncode != 0:
            print(f"lsapctl go vet failed:\n{r.stderr or r.stdout}", file=sys.stderr)
            return r.returncode
    if touched_studio:
        r = run_cmd([sys.executable, str(REPO_ROOT / "scripts" / "ui_quality_gate.py")])
        if r.returncode != 0:
            print(f"studio ui quality gate failed:\n{r.stderr or r.stdout}", file=sys.stderr)
            return r.returncode
    if touched_runner:
        r = run_cmd(["bun", "run", "check"], cwd=REPO_ROOT / "runner")
        if r.returncode != 0:
            print(f"runner check failed:\n{r.stderr or r.stdout}", file=sys.stderr)
            return r.returncode

    print(f"pre-commit trust gate passed ({len(staged_files)} staged file(s))")
    return 0


def cmd_pre_push() -> int:
    print("Running pre-push static verification gate (scripts/verify_cli.py --suite static)...")
    res = subprocess.run(
        [sys.executable, str(REPO_ROOT / "scripts" / "verify_cli.py"), "check", "--suite", "static"],
        cwd=str(REPO_ROOT),
    )
    return res.returncode


def check_trust_chain_files(root: pathlib.Path = REPO_ROOT) -> list[str]:
    """Verify local hooks and GitHub/GitLab CI trust-chain configurations exist and enforce core gates."""
    errors: list[str] = []
    required_files = {
        ".githooks/pre-commit": ["git_hooks_cli.py", "pre-commit"],
        ".githooks/pre-push": ["git_hooks_cli.py", "pre-push"],
        ".github/workflows/vela-ci.yml": [
            "concurrency:",
            "cancel-in-progress: true",
            "verify_cli.py",
            "git_hooks_cli.py",
            "go test -race",
            "bun test",
            "lifecycle_cli.py",
            "runner_e2e_cli.py",
        ],
        ".gitlab-ci.yml": [
            "interruptible: true",
            "stages:",
            "fast-gate",
            "verify",
            "verify_cli.py",
            "git_hooks_cli.py",
            "lifecycle_cli.py",
            "runner_e2e_cli.py",
        ],
    }
    for rel, tokens in required_files.items():
        path = root / rel
        if not path.exists():
            errors.append(f"missing trust-chain file: {rel}")
            continue
        content = path.read_text(encoding="utf-8")
        for token in tokens:
            if token not in content:
                errors.append(f"{rel} missing required trust-chain token: {token}")
        if rel == ".gitlab-ci.yml":
            for label, pat in FORBIDDEN_GITLAB_CI_PATTERNS:
                if pat.search(content):
                    errors.append(f"{rel} contains forbidden pattern ({label})")
    return errors


def cmd_check() -> int:
    errors = check_trust_chain_files(REPO_ROOT)
    if errors:
        for item in errors:
            print(f"[FAIL] {item}", file=sys.stderr)
        return 1
    print("[OK] Local .githooks, GitHub Actions (.github/workflows/vela-ci.yml), and GitLab CI (.gitlab-ci.yml) trust chain verified")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Vela local Git hook and CI trust-chain CLI")
    parser.add_argument("command", choices=["install", "pre-commit", "pre-push", "check"])
    args = parser.parse_args(argv)
    if args.command == "install":
        return cmd_install()
    if args.command == "pre-commit":
        return cmd_pre_commit()
    if args.command == "pre-push":
        return cmd_pre_push()
    return cmd_check()


if __name__ == "__main__":
    raise SystemExit(main())
