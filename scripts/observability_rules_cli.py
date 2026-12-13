#!/usr/bin/env python3
"""Validate Vela Prometheus alert rule files and Grafana dashboards."""

from __future__ import annotations

import argparse
import json
import re
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any


DEFAULT_RULES = Path("infra/prometheus/vela-rules.yml")
DEFAULT_DASHBOARDS_DIR = Path("infra/grafana")
REQUIRED_ALERTS = {
    "VelaNotificationInventoryUnavailable",
    "VelaNotificationStorageGrowing",
    "VelaAPIDown",
    "VelaRunnerUnavailable",
    "VelaActiveRunnerHeartbeatStale",
    "VelaRunnerCacheScanTruncated",
    "VelaBuildQueueBacklog",
    "VelaFailedBuildVolume",
    "VelaReleaseGateBlocked",
    "VelaExpiredArtifactsPresent",
    "VelaGitLabProviderUnavailable",
    "VelaGitLabProviderAuthenticationFailed",
    "VelaGitLabProviderReadinessSlow",
    "VelaGitLabProviderCircuitOpen",
    "VelaGitLabLegacyCredentialConfigured",
    "VelaSecretReferenceGovernanceUnavailable",
    "VelaSecretReferenceResolutionFailing",
    "VelaSecretReferenceExpired",
    "VelaSecretReferenceNeedsValidation",
    "VelaSecretReferenceInventoryDrift",
}
KNOWN_METRICS = {
    "packaging_notification_inventory_available",
    "packaging_notification_storage_bytes",
    "up",
    "packaging_builds_total",
    "packaging_release_gate_blockers_total",
    "packaging_uploads_total",
    "packaging_runners_total",
    "packaging_runner_running_builds",
    "packaging_runner_last_heartbeat_age_seconds",
    "packaging_runner_cache_entries",
    "packaging_runner_cache_bytes",
    "packaging_runner_cache_files",
    "packaging_runner_cache_scan_truncated",
    "vela_gitlab_provider_configured",
    "vela_gitlab_provider_up",
    "vela_gitlab_provider_authenticated",
    "vela_gitlab_provider_legacy_credential",
    "vela_gitlab_provider_readiness_latency_seconds",
    "vela_gitlab_provider_circuit_open",
    "vela_secret_reference_store_up",
    "vela_secret_reference_inventory_up",
    "vela_secret_reference_backend_enabled",
    "vela_secret_references",
}
# Additional real Conductor Prometheus metrics exposed on /metrics that are valid in Grafana panels
# even when not mandatory in Prometheus alert rules.
EXTRA_DASHBOARD_METRICS = {
    "packaging_preview_ready_builds_total",
    "packaging_release_ready_builds_total",
    "packaging_upload_bytes_total",
    "packaging_notifications_total",
    "packaging_notification_read_details_total",
    "packaging_notification_read_tombstones_total",
    "vela_gitlab_provider_inflight_requests",
    "vela_gitlab_provider_requests_total",
    "vela_gitlab_provider_failures_total",
    "vela_gitlab_provider_retries_total",
    "vela_gitlab_provider_rejected_total",
    "vela_gitlab_catalog_cache_hits_total",
    "vela_gitlab_catalog_cache_misses_total",
}
DASHBOARD_KNOWN_METRICS = KNOWN_METRICS | EXTRA_DASHBOARD_METRICS
QUOTED_LITERAL_RE = re.compile(r'"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|`[^`]*`')
DASHBOARD_METRIC_RE = re.compile(r"\b((?:vela|packaging)_[a-z0-9_]+)\b")


@dataclass
class RuleCheck:
    name: str
    status: str
    detail: str


def light(status: str) -> str:
    if status == "ok":
        return "[OK]"
    if status == "warn":
        return "[WARN]"
    return "[FAIL]"


def read_rules(path: Path) -> str:
    if not path.exists():
        raise FileNotFoundError(f"rules file not found: {path}")
    return path.read_text(encoding="utf-8")


def alert_names(content: str) -> set[str]:
    return set(re.findall(r"^\s*-\s+alert:\s*([A-Za-z0-9_]+)\s*$", content, flags=re.MULTILINE))


def expression_blocks(content: str) -> list[str]:
    return re.findall(r"^\s*expr:\s*(.+?)\s*$", content, flags=re.MULTILINE)


def validate_rules(content: str) -> list[RuleCheck]:
    checks: list[RuleCheck] = []
    names = alert_names(content)
    expressions = expression_blocks(content)
    missing_alerts = sorted(REQUIRED_ALERTS - names)

    checks.append(
        RuleCheck(
            "Prometheus rule groups",
            "ok" if "groups:" in content and "rules:" in content else "fail",
            "groups/rules sections present" if "groups:" in content and "rules:" in content else "missing groups or rules section",
        )
    )
    checks.append(
        RuleCheck(
            "Required alerts",
            "ok" if not missing_alerts else "fail",
            f"{len(names)} alert(s), missing={','.join(missing_alerts) or 'none'}",
        )
    )
    checks.append(
        RuleCheck(
            "Alert expressions",
            "ok" if len(expressions) >= len(REQUIRED_ALERTS) and all(expr.strip() for expr in expressions) else "fail",
            f"{len(expressions)} expression(s)",
        )
    )
    checks.append(
        RuleCheck(
            "No tab indentation",
            "ok" if "\t" not in content else "fail",
            "tabs=0" if "\t" not in content else "tabs found",
        )
    )

    referenced_metrics = {metric for metric in KNOWN_METRICS if re.search(rf"\b{re.escape(metric)}\b", content)}
    missing_metrics = sorted(KNOWN_METRICS - referenced_metrics)
    checks.append(
        RuleCheck(
            "Known metrics referenced",
            "ok" if not missing_metrics else "fail",
            f"missing={','.join(missing_metrics) or 'none'}",
        )
    )
    return checks


def extract_dashboard_metrics(expr: str) -> set[str]:
    stripped = QUOTED_LITERAL_RE.sub(" ", expr)
    return set(DASHBOARD_METRIC_RE.findall(stripped))


def _iter_panels(panels: list[Any]) -> list[dict[str, Any]]:
    collected: list[dict[str, Any]] = []
    for item in panels:
        if isinstance(item, dict):
            collected.append(item)
            nested = item.get("panels")
            if isinstance(nested, list):
                collected.extend(_iter_panels(nested))
    return collected


def validate_dashboard(path: Path, allowed_metrics: set[str] | None = None) -> list[RuleCheck]:
    label = f"Grafana dashboard ({path.name})"
    allowed = DASHBOARD_KNOWN_METRICS if allowed_metrics is None else allowed_metrics

    try:
        raw = path.read_text(encoding="utf-8")
        data = json.loads(raw)
    except (OSError, json.JSONDecodeError) as exc:
        return [RuleCheck(label, "fail", f"invalid JSON: {exc}")]

    if not isinstance(data, dict):
        return [RuleCheck(label, "fail", "dashboard root must be a JSON object")]

    title = data.get("title")
    if not isinstance(title, str) or not title.strip():
        return [RuleCheck(label, "fail", "missing or empty dashboard title")]

    raw_panels = data.get("panels")
    if not isinstance(raw_panels, list) or not raw_panels:
        return [RuleCheck(label, "fail", "missing or empty panels list")]

    panels = _iter_panels(raw_panels)
    if len(panels) != len(raw_panels) and not all(isinstance(p, dict) for p in raw_panels):
        return [RuleCheck(label, "fail", "panels list contains non-object entries")]

    untitled_panels = [
        idx for idx, panel in enumerate(panels)
        if not isinstance(panel.get("title"), str) or not str(panel.get("title")).strip()
    ]
    if untitled_panels:
        return [RuleCheck(label, "fail", f"panel(s) missing non-empty title at index {untitled_panels}")]

    expressions: list[str] = []
    referenced_metrics: set[str] = set()
    for panel in panels:
        targets = panel.get("targets")
        if not isinstance(targets, list):
            continue
        for target in targets:
            if not isinstance(target, dict):
                continue
            expr = target.get("expr")
            if isinstance(expr, str) and expr.strip():
                expressions.append(expr.strip())
                referenced_metrics.update(extract_dashboard_metrics(expr))

    if not expressions:
        return [RuleCheck(label, "fail", "no PromQL target expressions found in panels")]

    unknown_metrics = sorted(referenced_metrics - allowed)
    if unknown_metrics:
        return [
            RuleCheck(
                label,
                "fail",
                f"unknown metric(s) referenced: {','.join(unknown_metrics)}",
            )
        ]

    return [
        RuleCheck(
            label,
            "ok",
            f"title={title!r}, panels={len(panels)}, exprs={len(expressions)}, metrics={len(referenced_metrics)}",
        )
    ]


def validate_dashboards_dir(dashboards_dir: Path, allowed_metrics: set[str] | None = None) -> list[RuleCheck]:
    if not dashboards_dir.exists() or not dashboards_dir.is_dir():
        return [RuleCheck("Grafana dashboards", "fail", f"dashboards directory not found: {dashboards_dir}")]

    dashboard_files = sorted(dashboards_dir.glob("*.json"))
    if not dashboard_files:
        return [RuleCheck("Grafana dashboards", "fail", f"no *.json dashboards found in {dashboards_dir}")]

    checks: list[RuleCheck] = []
    for path in dashboard_files:
        checks.extend(validate_dashboard(path, allowed_metrics=allowed_metrics))
    return checks


def result_exit_code(results: list[RuleCheck]) -> int:
    return 1 if any(result.status == "fail" for result in results) else 0


def print_results(results: list[RuleCheck]) -> None:
    print("Confirmation lights:")
    for result in results:
        print(f"  {light(result.status)} {result.name}: {result.detail}")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Validate Vela Prometheus alert rules and Grafana dashboards.")
    parser.add_argument("command", choices=["check"], nargs="?", default="check")
    parser.add_argument("--rules", type=Path, default=DEFAULT_RULES)
    parser.add_argument("--dashboards-dir", type=Path, default=DEFAULT_DASHBOARDS_DIR)
    return parser


def main() -> int:
    args = build_parser().parse_args()
    content = read_rules(args.rules)
    results = validate_rules(content)
    results.extend(validate_dashboards_dir(args.dashboards_dir))
    print_results(results)
    return result_exit_code(results)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:
        print(f"{light('fail')} {exc}", file=sys.stderr)
        sys.exit(1)
