#!/usr/bin/env python3
"""Unified Phase verification for Vela: static, unit, e2e, and live suites."""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
from dataclasses import asdict, dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Callable

SCHEMA = "vela.verify.report/v1"
SUITE_ORDER = ("static", "unit", "e2e", "live")
TS_RATCHET_ROOTS = ("studio/src", "studio/tests", "runner")
TS_RATCHET_EXTENSIONS = {".js", ".jsx", ".mjs"}
TS_RATCHET_SKIP_DIRS = {"node_modules", "dist", "coverage", "test-results", "playwright-report", ".git"}


@dataclass
class GateResult:
    suite: str
    id: str
    name: str
    status: str  # ok | warn | fail
    durationMs: int
    detail: str


def repo_root() -> Path:
    return Path(__file__).resolve().parents[1]


def resolve_executable(name: str) -> str:
    found = shutil.which(name)
    return found if found else name


def run_cmd(
    command: list[str],
    cwd: Path,
    timeout: int = 300,
    env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    resolved = [resolve_executable(command[0]), *command[1:]]
    merged_env = os.environ.copy()
    if env:
        merged_env.update(env)
    return subprocess.run(
        resolved,
        cwd=cwd,
        text=True,
        encoding="utf-8",
        errors="replace",
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        timeout=timeout,
        env=merged_env,
    )


def summarize_output(proc: subprocess.CompletedProcess[str], limit: int = 240) -> str:
    combined = "\n".join(part.strip() for part in (proc.stdout, proc.stderr) if part and part.strip())
    if not combined:
        return f"exit={proc.returncode}"
    lines = [line.strip() for line in combined.splitlines() if line.strip()]
    tail = " | ".join(lines[-3:])
    if len(tail) > limit:
        tail = "..." + tail[-(limit - 3):]
    return tail


def scan_legacy_js_files(root: Path) -> list[str]:
    found: list[str] = []
    for rel_root in TS_RATCHET_ROOTS:
        base = root / rel_root
        if not base.exists():
            continue
        for current, dirs, files in os.walk(base):
            dirs[:] = [d for d in dirs if d not in TS_RATCHET_SKIP_DIRS]
            for filename in files:
                path = Path(current) / filename
                if path.suffix.lower() in TS_RATCHET_EXTENSIONS:
                    found.append(path.relative_to(root).as_posix())
    return sorted(found)


def check_ts_ratchet(root: Path, baseline_path: Path | None = None) -> GateResult:
    started = time.monotonic()
    baseline_file = baseline_path or (root / "scripts" / "ts_ratchet_baseline.json")
    if not baseline_file.exists():
        return GateResult(
            suite="static",
            id="static.ts-ratchet",
            name="TypeScript ratchet (no new JS files)",
            status="fail",
            durationMs=int((time.monotonic() - started) * 1000),
            detail=f"baseline file missing: {baseline_file.as_posix()}",
        )
    try:
        payload = json.loads(baseline_file.read_text(encoding="utf-8"))
        allowed = set(payload.get("allowedLegacyFiles", []))
    except Exception as exc:
        return GateResult(
            suite="static",
            id="static.ts-ratchet",
            name="TypeScript ratchet (no new JS files)",
            status="fail",
            durationMs=int((time.monotonic() - started) * 1000),
            detail=f"invalid baseline JSON: {exc}",
        )

    actual = set(scan_legacy_js_files(root))
    violations = sorted(actual - allowed)
    migrated = sorted(allowed - actual)
    duration = int((time.monotonic() - started) * 1000)

    if violations:
        preview = ", ".join(violations[:5])
        suffix = f" (+{len(violations) - 5} more)" if len(violations) > 5 else ""
        return GateResult(
            suite="static",
            id="static.ts-ratchet",
            name="TypeScript ratchet (no new JS files)",
            status="fail",
            durationMs=duration,
            detail=f"new non-TS file(s) blocked by AGENTS.md policy: {preview}{suffix}",
        )
    if migrated:
        return GateResult(
            suite="static",
            id="static.ts-ratchet",
            name="TypeScript ratchet (no new JS files)",
            status="warn",
            durationMs=duration,
            detail=f"0 violations; {len(migrated)} legacy JS file(s) migrated — prune scripts/ts_ratchet_baseline.json",
        )
    return GateResult(
        suite="static",
        id="static.ts-ratchet",
        name="TypeScript ratchet (no new JS files)",
        status="ok",
        durationMs=duration,
        detail=f"0 new JS files (legacy baseline={len(actual)})",
    )


def check_runner_bundle(root: Path, runner_exec: Callable[..., subprocess.CompletedProcess[str]] = run_cmd) -> GateResult:
    started = time.monotonic()
    runner_dir = root / "runner"
    entries = ["package-runner.ts", "dagger/linux-package.ts"]
    typecheck_proc = runner_exec(["bun", "run", "typecheck"], runner_dir, timeout=120)
    if typecheck_proc.returncode != 0:
        return GateResult(
            suite="static",
            id="static.runner-bundle-check",
            name="Runner TypeScript & Bun bundle check",
            status="fail",
            durationMs=int((time.monotonic() - started) * 1000),
            detail=f"typecheck: {summarize_output(typecheck_proc)}",
        )
    with tempfile.TemporaryDirectory(prefix="vela-runner-check-") as out_dir:
        for entry in entries:
            proc = runner_exec(
                ["bun", "build", entry, "--target=bun", "--outdir", out_dir],
                runner_dir,
                timeout=120,
            )
            if proc.returncode != 0:
                return GateResult(
                    suite="static",
                    id="static.runner-bundle-check",
                    name="Runner TypeScript & Bun bundle check",
                    status="fail",
                    durationMs=int((time.monotonic() - started) * 1000),
                    detail=f"{entry}: {summarize_output(proc)}",
                )
    return GateResult(
        suite="static",
        id="static.runner-bundle-check",
        name="Runner TypeScript & Bun bundle check",
        status="ok",
        durationMs=int((time.monotonic() - started) * 1000),
        detail=f"typechecked & bundled {len(entries)} TS entrypoints cleanly",
    )


def make_cmd_gate(
    suite: str,
    gate_id: str,
    name: str,
    command: list[str],
    rel_cwd: str = "",
    timeout: int = 300,
    warn_on_exit: set[int] | None = None,
    runner_exec: Callable[..., subprocess.CompletedProcess[str]] = run_cmd,
) -> Callable[[Path], GateResult]:
    def _run(root: Path) -> GateResult:
        started = time.monotonic()
        cwd = root / rel_cwd if rel_cwd else root
        try:
            proc = runner_exec(command, cwd, timeout=timeout)
        except Exception as exc:
            return GateResult(
                suite=suite,
                id=gate_id,
                name=name,
                status="fail",
                durationMs=int((time.monotonic() - started) * 1000),
                detail=str(exc),
            )
        duration = int((time.monotonic() - started) * 1000)
        if proc.returncode == 0:
            return GateResult(suite=suite, id=gate_id, name=name, status="ok", durationMs=duration, detail=summarize_output(proc))
        if warn_on_exit and proc.returncode in warn_on_exit:
            return GateResult(suite=suite, id=gate_id, name=name, status="warn", durationMs=duration, detail=summarize_output(proc))
        return GateResult(suite=suite, id=gate_id, name=name, status="fail", durationMs=duration, detail=summarize_output(proc))

    return _run


def check_live_readiness(
    root: Path,
    extra_args: list[str] | None = None,
    runner_exec: Callable[..., subprocess.CompletedProcess[str]] = run_cmd,
) -> GateResult:
    started = time.monotonic()
    cmd = [sys.executable, "scripts/production_readiness_cli.py", "check", "--json", *(extra_args or [])]
    try:
        proc = runner_exec(cmd, root, timeout=300)
    except Exception as exc:
        return GateResult("live", "live.production-readiness", "Production readiness live gates", "fail", int((time.monotonic() - started) * 1000), str(exc))
    duration = int((time.monotonic() - started) * 1000)
    try:
        payload = json.loads(proc.stdout)
        status = payload.get("status", "fail")
        summary = payload.get("summary", {})
        detail = f"status={status} ok={summary.get('ok', 0)} warn={summary.get('warn', 0)} fail={summary.get('fail', 0)}"
        mapped = "ok" if status == "ok" and proc.returncode == 0 else ("warn" if status == "warn" and proc.returncode == 0 else "fail")
        return GateResult("live", "live.production-readiness", "Production readiness live gates", mapped, duration, detail)
    except Exception:
        status = "ok" if proc.returncode == 0 else "fail"
        return GateResult("live", "live.production-readiness", "Production readiness live gates", status, duration, summarize_output(proc))


def build_gates(
    runner_exec: Callable[..., subprocess.CompletedProcess[str]] = run_cmd,
    live_args: list[str] | None = None,
) -> dict[str, list[Callable[[Path], GateResult]]]:
    py = sys.executable
    return {
        "static": [
            lambda root: check_ts_ratchet(root),
            make_cmd_gate("static", "static.git-diff-check", "Git diff whitespace check", ["git", "diff", "--check"], runner_exec=runner_exec),
            make_cmd_gate("static", "static.conductor-vet", "Conductor go vet", ["go", "vet", "./..."], rel_cwd="conductor", runner_exec=runner_exec),
            make_cmd_gate("static", "static.velactl-vet", "velactl go vet", ["go", "vet", "./..."], rel_cwd="velactl", runner_exec=runner_exec),
            make_cmd_gate("static", "static.studio-typecheck", "Studio TypeScript check", ["npm", "run", "typecheck"], rel_cwd="studio", runner_exec=runner_exec),
            make_cmd_gate("static", "static.studio-ui-gate", "Studio UI consistency and progressive layout gate", [py, "scripts/ui_quality_gate.py", "check"], runner_exec=runner_exec),
            lambda root: check_runner_bundle(root, runner_exec=runner_exec),
            make_cmd_gate("static", "static.observability-rules", "Prometheus rules check", [py, "scripts/observability_rules_cli.py", "check"], runner_exec=runner_exec),
            make_cmd_gate("static", "static.alertmanager-config", "Alertmanager config check", [py, "scripts/alertmanager_config_cli.py", "check"], runner_exec=runner_exec),
        ],
        "unit": [
            make_cmd_gate("unit", "unit.conductor-unit", "Conductor Go tests", ["go", "test", "./..."], rel_cwd="conductor", runner_exec=runner_exec),
            make_cmd_gate(
                "unit",
                "unit.conductor-race",
                "Conductor core race tests",
                ["go", "test", "-race", "-count=1", "./internal/domain", "./internal/store", "./internal/resolver", "./internal/manifest", "./internal/lifecycle"],
                rel_cwd="conductor",
                runner_exec=runner_exec,
            ),
            make_cmd_gate(
                "unit",
                "unit.velactl-unit",
                "velactl Go race tests",
                ["go", "test", "-race", "./...", "-count=1"],
                rel_cwd="velactl",
                runner_exec=runner_exec,
            ),
            make_cmd_gate("unit", "unit.studio-unit", "Studio Vitest unit tests", ["npm", "test", "--", "--run"], rel_cwd="studio", runner_exec=runner_exec),
            make_cmd_gate("unit", "unit.runner-unit", "Runner Bun unit tests", ["bun", "test"], rel_cwd="runner", runner_exec=runner_exec),
            make_cmd_gate(
                "unit",
                "unit.scripts-unit",
                "Python scripts unit tests",
                [py, "-m", "unittest", "discover", "-s", "scripts", "-p", "*_test.py"],
                runner_exec=runner_exec,
            ),
            make_cmd_gate("unit", "unit.fixture-golden", "Fixture golden determinism check", [py, "scripts/fixture_golden_cli.py", "check"], runner_exec=runner_exec),
        ],
        "e2e": [
            make_cmd_gate("e2e", "e2e.studio-build", "Studio production build", ["npm", "run", "build"], rel_cwd="studio", runner_exec=runner_exec),
            make_cmd_gate("e2e", "e2e.studio-e2e", "Studio Playwright E2E", ["npm", "run", "test:e2e"], rel_cwd="studio", timeout=480, runner_exec=runner_exec),
            make_cmd_gate("e2e", "e2e.lifecycle", "Nomad lifecycle reconciliation check", [py, "scripts/lifecycle_cli.py", "check"], runner_exec=runner_exec),
            make_cmd_gate("e2e", "e2e.runner-e2e-fixture", "Runner auth E2E fixture contract", [py, "scripts/runner_e2e_cli.py", "check", "--fixture"], runner_exec=runner_exec),
        ],
        "live": [
            lambda root: check_live_readiness(root, extra_args=live_args, runner_exec=runner_exec),
        ],
    }


def select_suites(target_suite: str, only_suite: bool) -> list[str]:
    normalized = target_suite.lower()
    if normalized not in SUITE_ORDER:
        raise ValueError(f"unsupported suite: {target_suite}")
    if only_suite:
        return [normalized]
    idx = SUITE_ORDER.index(normalized)
    return list(SUITE_ORDER[: idx + 1])


def execute_suites(
    root: Path,
    target_suite: str,
    only_suite: bool = False,
    runner_exec: Callable[..., subprocess.CompletedProcess[str]] = run_cmd,
    live_args: list[str] | None = None,
) -> dict[str, Any]:
    suites = select_suites(target_suite, only_suite)
    gates_by_suite = build_gates(runner_exec=runner_exec, live_args=live_args)
    results: list[GateResult] = []
    for suite in suites:
        for gate_fn in gates_by_suite[suite]:
            results.append(gate_fn(root))

    counts = {
        "ok": sum(1 for item in results if item.status == "ok"),
        "warn": sum(1 for item in results if item.status == "warn"),
        "fail": sum(1 for item in results if item.status == "fail"),
    }
    aggregate = "fail" if counts["fail"] > 0 else ("warn" if counts["warn"] > 0 else "ok")
    return {
        "schema": SCHEMA,
        "generatedAt": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
        "targetSuite": target_suite.lower(),
        "onlySuite": only_suite,
        "suitesExecuted": suites,
        "status": aggregate,
        "exitCode": 1 if aggregate == "fail" else 0,
        "summary": counts,
        "gates": [asdict(item) for item in results],
    }


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Run Phase verification suites: static, unit, e2e, live.")
    parser.add_argument("action", choices=["check", "ts-ratchet"], help="action to execute")
    parser.add_argument("--suite", choices=list(SUITE_ORDER), default="unit", help="last verification suite to run cumulatively")
    parser.add_argument("--only-suite", action="store_true", help="run only the specified suite without preceding suites")
    parser.add_argument("--json", action="store_true", help="print machine-readable JSON report")
    parser.add_argument("--report-file", help="write JSON report to file")
    parser.add_argument("--live-arg", action="append", default=[], help="extra argument passed through to production_readiness_cli.py")
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    if args.action == "ts-ratchet":
        gate = check_ts_ratchet(repo_root())
        payload = {
            "schema": SCHEMA,
            "generatedAt": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
            "status": gate.status,
            "exitCode": 1 if gate.status == "fail" else 0,
            "gates": [asdict(gate)],
        }
        if args.report_file:
            Path(args.report_file).write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
        if args.json:
            print(json.dumps(payload, indent=2))
        else:
            tag = gate.status.upper()
            print(f"[{tag:4s}] ({gate.suite}) {gate.id} ({gate.durationMs}ms): {gate.detail}")
        return int(payload["exitCode"])
    payload = execute_suites(repo_root(), args.suite, only_suite=args.only_suite, live_args=args.live_arg)
    if args.report_file:
        Path(args.report_file).write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
    if args.json:
        print(json.dumps(payload, indent=2))
    else:
        for gate in payload["gates"]:
            tag = gate["status"].upper()
            print(f"[{tag:4s}] ({gate['suite']}) {gate['id']} ({gate['durationMs']}ms): {gate['detail']}")
        s = payload["summary"]
        print(f"Summary ({payload['status'].upper()}): ok={s['ok']} warn={s['warn']} fail={s['fail']} suites={','.join(payload['suitesExecuted'])}")
    return int(payload["exitCode"])


if __name__ == "__main__":
    sys.exit(main())
