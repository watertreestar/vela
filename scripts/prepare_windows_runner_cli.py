#!/usr/bin/env python3
"""Cross-platform Python 3 entry to prepare and verify a Windows Runner directory."""

from __future__ import annotations

import argparse
import json
import os
import shutil
import socket
import sys
from pathlib import Path, PurePosixPath, PureWindowsPath
from typing import Any

REQUIRED_RUNNER_FILES: tuple[str, ...] = (
    "package-runner.ts",
    "repackage.ts",
    "archive-extract.ts",
    "windows-installer.ts",
    "package.json",
    "bun-env.d.ts",
    "tsconfig.json",
    "dagger/linux-package.ts",
    "fixtures/linux_package_packager.py",
)


def repo_root() -> Path:
    return Path(__file__).resolve().parents[1]


def safe_basename(value: str) -> bool:
    return (
        bool(value)
        and value not in {".", ".."}
        and "/" not in value
        and "\\" not in value
        and PureWindowsPath(value).name == value
    )


def verify_runner_dir(runner_dir: Path) -> list[str]:
    """Return relative POSIX paths of any required runtime files missing under runner_dir."""
    missing: list[str] = []
    for rel in REQUIRED_RUNNER_FILES:
        target = runner_dir.joinpath(*PurePosixPath(rel).parts)
        if not target.is_file():
            missing.append(rel)
    return missing


def render_runner_env(
    api_url: str,
    s3_public_url: str,
    windows_packager_cmd: str,
    runner_token_file: str,
    computer_name: str,
) -> str:
    return (
        f"PACKAGING_API_URL={api_url}\n"
        f"RUNNER_ID=windows-{computer_name}\n"
        "TARGET=windows\n"
        f"S3_PUBLIC_URL={s3_public_url}\n"
        f"WINDOWS_PACKAGER_CMD={windows_packager_cmd}\n"
        f"PACKAGING_API_TOKEN_FILE={runner_token_file}\n"
        "# AUTH_RUNNER_TOKEN is deliberately never written to runner.env. Nomad writes it\n"
        f"# to NOMAD_SECRETS_DIR\\{runner_token_file} for dispatched allocations.\n"
    )


def render_run_once_ps1(runner_dir_label: str) -> str:
    return (
        f'$envFile = "{runner_dir_label}\\runner.env"\n'
        "Get-Content $envFile | ForEach-Object {\n"
        '  if ($_ -notmatch "^\\s*#" -and $_ -match "=") {\n'
        '    $name, $value = $_.Split("=", 2)\n'
        '    [Environment]::SetEnvironmentVariable($name, $value, "Process")\n'
        "  }\n"
        "}\n"
        f'bun "{runner_dir_label}\\package-runner.ts"\n'
    )


def prepare_windows_runner(
    runner_dir: Path,
    source_runner_dir: Path | None = None,
    api_url: str = "http://127.0.0.1:8080",
    s3_public_url: str = "",
    windows_packager_cmd: str = "",
    runner_token_file: str = "vela-runner-auth",
    computer_name: str | None = None,
) -> dict[str, Any]:
    if not safe_basename(runner_token_file):
        raise ValueError("runner_token_file must be a safe relative filename")

    source_dir = source_runner_dir or (repo_root() / "runner")
    missing_sources = verify_runner_dir(source_dir)
    if missing_sources:
        raise FileNotFoundError(
            f"source runner directory {source_dir} is missing required files: {', '.join(missing_sources)}"
        )

    runner_dir.mkdir(parents=True, exist_ok=True)
    copied_files: list[str] = []
    for rel in REQUIRED_RUNNER_FILES:
        parts = PurePosixPath(rel).parts
        src = source_dir.joinpath(*parts)
        dst = runner_dir.joinpath(*parts)
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)
        copied_files.append(rel)

    missing_after_copy = verify_runner_dir(runner_dir)
    if missing_after_copy:
        raise RuntimeError(
            f"prepared runner directory {runner_dir} is missing required files: {', '.join(missing_after_copy)}"
        )

    resolved_computer_name = computer_name or os.environ.get("COMPUTERNAME") or socket.gethostname()
    env_file = runner_dir / "runner.env"
    env_file.write_text(
        render_runner_env(
            api_url=api_url,
            s3_public_url=s3_public_url,
            windows_packager_cmd=windows_packager_cmd,
            runner_token_file=runner_token_file,
            computer_name=resolved_computer_name,
        ),
        encoding="utf-8",
    )

    run_once_script = runner_dir / "run-once.ps1"
    run_once_script.write_text(
        render_run_once_ps1(str(runner_dir)),
        encoding="utf-8",
    )

    return {
        "status": "ok",
        "runnerDir": str(runner_dir),
        "sourceRunnerDir": str(source_dir),
        "copiedFiles": copied_files,
        "missingFiles": [],
        "envFile": str(env_file),
        "runOnceScript": str(run_once_script),
    }


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Prepare or verify a Windows Runner runtime directory (cross-platform Python 3 entry)."
    )
    subparsers = parser.add_subparsers(dest="command")

    prepare = subparsers.add_parser("prepare", help="copy runner runtime files and generate runner.env / run-once.ps1")
    prepare.add_argument("--runner-dir", default=r"C:\packaging-runner", help="target runner directory")
    prepare.add_argument("--source-dir", default="", help="source runner directory (defaults to <repo>/runner)")
    prepare.add_argument("--api-url", default="http://127.0.0.1:8080", help="Conductor API URL")
    prepare.add_argument("--s3-public-url", default="", help="optional S3 public URL")
    prepare.add_argument("--windows-packager-cmd", default="", help="optional WINDOWS_PACKAGER_CMD override")
    prepare.add_argument("--runner-token-file", default="vela-runner-auth", help="safe basename under NOMAD_SECRETS_DIR")
    prepare.add_argument("--computer-name", default="", help="override RUNNER_ID host suffix")
    prepare.add_argument("--json", action="store_true", help="print machine-readable JSON")

    verify = subparsers.add_parser("verify", help="verify all required runner runtime files exist in a target directory")
    verify.add_argument("--runner-dir", default=r"C:\packaging-runner", help="prepared runner directory to verify")
    verify.add_argument("--json", action="store_true", help="print machine-readable JSON")
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    raw_args = sys.argv[1:] if argv is None else argv
    args = parser.parse_args(["prepare"] if len(raw_args) == 0 else raw_args)

    if args.command == "verify":
        runner_dir = Path(args.runner_dir)
        missing = verify_runner_dir(runner_dir)
        payload = {
            "status": "ok" if not missing else "fail",
            "runnerDir": str(runner_dir),
            "requiredFiles": list(REQUIRED_RUNNER_FILES),
            "missingFiles": missing,
        }
        if args.json:
            print(json.dumps(payload, indent=2))
        elif missing:
            print(f"[FAIL] Windows runner directory {runner_dir} is missing: {', '.join(missing)}")
        else:
            print(f"[OK] Windows runner directory {runner_dir} contains all {len(REQUIRED_RUNNER_FILES)} required files")
        return 0 if not missing else 1

    if args.command != "prepare":
        parser.error(f"unknown command: {args.command}")

    source_dir = Path(args.source_dir) if args.source_dir else None
    result = prepare_windows_runner(
        runner_dir=Path(args.runner_dir),
        source_runner_dir=source_dir,
        api_url=args.api_url,
        s3_public_url=args.s3_public_url,
        windows_packager_cmd=args.windows_packager_cmd,
        runner_token_file=args.runner_token_file,
        computer_name=args.computer_name or None,
    )
    if args.json:
        print(json.dumps(result, indent=2))
    else:
        print(f"Windows runner prepared at {result['runnerDir']} ({len(result['copiedFiles'])} runtime files verified)")
        print("Install Bun, Nomad, Inno Setup/NSIS, then run:")
        print(f"  powershell -ExecutionPolicy Bypass -File {result['runOnceScript']}")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:
        print(f"[FAIL] {exc}", file=sys.stderr)
        sys.exit(1)
