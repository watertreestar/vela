#!/usr/bin/env python3
"""Seed flow-validation data for local Vela testing."""

from __future__ import annotations

import argparse
import json
import sys
import urllib.error
import urllib.request
import uuid
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any


DEFAULT_API_URL = "http://127.0.0.1:8080"
DEFAULT_NAMESPACE = "flow-validation"


@dataclass
class CheckResult:
    name: str
    status: str
    detail: str


class Progress:
    def __init__(self, total: int) -> None:
        self.total = total
        self.current = 0

    def step(self, message: str) -> None:
        self.current += 1
        print(f"[{self.current:02d}/{self.total:02d}] {message}")


def light(status: str) -> str:
    if status == "ok":
        return "[OK]"
    if status == "warn":
        return "[WARN]"
    return "[FAIL]"


def utc_now() -> str:
    return datetime.now(timezone.utc).isoformat().replace("+00:00", "Z")


def request_json(api_url: str, method: str, path: str, body: dict[str, Any] | None = None) -> Any:
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body).encode("utf-8")
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(f"{api_url}{path}", data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=20) as response:
            payload = response.read()
            if not payload:
                return None
            return json.loads(payload.decode("utf-8"))
    except urllib.error.HTTPError as exc:
        payload = exc.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"{method} {path} failed: HTTP {exc.code}: {payload}") from exc
    except urllib.error.URLError as exc:
        raise RuntimeError(f"{method} {path} failed: {exc.reason}") from exc


def upload_seed_file(api_url: str, filename: str, content: str, path: str = "/api/uploads") -> dict[str, Any]:
    boundary = f"----packaging-seed-{uuid.uuid4().hex}"
    body = b"".join(
        [
            f"--{boundary}\r\n".encode(),
            f'Content-Disposition: form-data; name="file"; filename="{filename}"\r\n'.encode(),
            b"Content-Type: application/octet-stream\r\n\r\n",
            content.encode("utf-8"),
            b"\r\n",
            f"--{boundary}--\r\n".encode(),
        ]
    )
    request = urllib.request.Request(
        f"{api_url}{path}",
        data=body,
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        payload = exc.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"upload {filename} failed: HTTP {exc.code}: {payload}") from exc


def component_overrides(api_url: str, upload: dict[str, Any]) -> dict[str, Any]:
    return {
        "location-engine": {
            "kind": "fixed-url",
            "url": f"{api_url}/seed-artifacts/location-engine-1.0.0.tar.gz",
        },
        "location-guard": {
            "kind": "fixed-url",
            "url": f"{api_url}/seed-artifacts/location-guard-1.0.0.tar.gz",
        },
        "location-push": {
            "kind": "fixed-url",
            "url": f"{api_url}/seed-artifacts/location-push-1.0.0.tar.gz",
        },
        "ui": {
            "kind": "fixed-url",
            "url": f"{api_url}/seed-artifacts/ui-1.0.0.zip",
        },
        "license": {
            "kind": "manual-upload",
            "uploadId": upload["id"],
            "uri": upload["uri"],
        },
    }


def build_request(
    scenario: str,
    target: str,
    profile: str,
    version: str,
    namespace: str,
    overrides: dict[str, Any] | None,
) -> dict[str, Any]:
    return {
        "productId": "lsap",
        "target": target,
        "profile": profile,
        "customer": "example-customer",
        "version": version,
        "releaseChannel": "preview",
        "variables": {
            "seedNamespace": namespace,
            "seedScenario": scenario,
            "requestedBy": "seed_cli.py",
        },
        "configOverrides": {
            "installDir": "C:\\LSAP-Validation" if target == "windows" else "/opt/lsap-validation",
            "ports": {"web": 49100},
            "customer": {"name": "Validation Customer", "license": "enterprise"},
            "database": {"passwordPolicy": "strong"},
            "modules": {"camera": False, "push": True, "map": True},
        },
        "componentOverrides": overrides or {},
    }


def find_seed_build(builds: list[dict[str, Any]], namespace: str, scenario: str) -> dict[str, Any] | None:
    for build in builds:
        variables = build.get("variables") or {}
        if variables.get("seedNamespace") == namespace and variables.get("seedScenario") == scenario:
            return build
    return None


def ensure_build(
    api_url: str,
    existing: list[dict[str, Any]],
    namespace: str,
    scenario: str,
    body: dict[str, Any],
) -> dict[str, Any]:
    found = find_seed_build(existing, namespace, scenario)
    if found:
        print(f"    {light('ok')} exists {scenario}: {found['id']} [{found['status']}]")
        return found
    created = request_json(api_url, "POST", "/api/builds", body)
    if not isinstance(created, dict):
        raise RuntimeError(f"unexpected create build response for {scenario}: {created!r}")
    print(f"    {light('ok')} created {scenario}: {created['id']} [{created['status']}]")
    return created


def approve_build(api_url: str, build: dict[str, Any]) -> dict[str, Any]:
    if build["status"] in {"queued", "running", "succeeded"}:
        return build
    updated = request_json(api_url, "POST", f"/api/builds/{build['id']}/approve", {})
    if not isinstance(updated, dict):
        raise RuntimeError(f"approve returned unexpected response for {build['id']}: {updated!r}")
    return updated


def append_log(api_url: str, build_id: str, source: str, message: str) -> None:
    request_json(api_url, "POST", f"/api/builds/{build_id}/logs", {"source": source, "message": message})


def claim_build(api_url: str, build: dict[str, Any], runner_id: str) -> dict[str, Any]:
    if build["status"] in {"running", "succeeded", "failed"}:
        return build
    claimed = request_json(
        api_url,
        "POST",
        "/api/runner/tasks/claim",
        {"runnerId": runner_id, "target": build["target"]},
    )
    if not isinstance(claimed, dict):
        raise RuntimeError(f"runner {runner_id} did not claim a queued {build['target']} build")
    if claimed["id"] != build["id"]:
        raise RuntimeError(
            f"runner {runner_id} claimed {claimed['id']} instead of seed build {build['id']}; "
            "clear queued non-seed builds before running seed"
        )
    append_log(api_url, build["id"], runner_id, "flow-validation runner claimed build")
    return claimed


def complete_build(
    api_url: str,
    build: dict[str, Any],
    status: str,
    artifact: dict[str, Any] | None = None,
    error: str = "",
) -> dict[str, Any]:
    if build["status"] in {"succeeded", "failed"}:
        return build
    body: dict[str, Any] = {"status": status}
    if status == "succeeded" and artifact:
        final = upload_seed_file(api_url, artifact["fileName"], artifact["content"], f"/api/runner/tasks/{build['id']}/artifacts/final")
        upload_seed_file(api_url, artifact["fileName"] + ".sha256", f"{final['sha256']}  {artifact['fileName']}\n", f"/api/runner/tasks/{build['id']}/artifacts/checksum")
    if status == "failed":
        body["error"] = error or "seed: component checksum mismatch"
    updated = request_json(api_url, "POST", f"/api/runner/tasks/{build['id']}/complete", body)
    if not isinstance(updated, dict):
        raise RuntimeError(f"complete returned unexpected response for {build['id']}: {updated!r}")
    return updated


def qualify_candidate(api_url: str, build: dict[str, Any]) -> dict[str, Any]:
    if (build.get("qaQualification") or {}).get("status") == "release_eligible":
        return build
    updated = request_json(api_url, "PUT", f"/api/builds/{build['id']}/qa-qualification", {
        "status": "release_eligible", "eligibleChannels": ["beta", "rc", "stable"],
        "summary": "Local control-plane fixture: output readback and checksum verified; not production QA.",
    })
    if not isinstance(updated, dict):
        raise RuntimeError(f"QA qualification returned unexpected response for {build['id']}: {updated!r}")
    return updated


def run_to_terminal_state(
    api_url: str,
    build: dict[str, Any],
    runner_id: str,
    terminal_status: str,
    artifact: dict[str, Any] | None = None,
    error: str = "",
    validate: bool = False,
) -> dict[str, Any]:
    if build["status"] == "pending_approval":
        build = approve_build(api_url, build)
    if build["status"] == "queued":
        build = claim_build(api_url, build, runner_id)
    if build["status"] == "running":
        build = complete_build(api_url, build, terminal_status, artifact, error)
    if validate and build["status"] == "succeeded" and build.get("version") != "latest":
        build = qualify_candidate(api_url, build)
    return build


def queued_non_seed_builds(builds: list[dict[str, Any]], namespace: str) -> list[dict[str, Any]]:
    result = []
    for build in builds:
        variables = build.get("variables") or {}
        if build.get("status") == "queued" and variables.get("seedNamespace") != namespace:
            result.append(build)
    return result


def run_checks(api_url: str, namespace: str) -> list[CheckResult]:
    results: list[CheckResult] = []
    try:
        health = request_json(api_url, "GET", "/api/health")
        status = "ok" if isinstance(health, dict) and health.get("status") == "ok" else "fail"
        results.append(CheckResult("Packaging API health", status, f"{api_url}/api/health"))
    except Exception as exc:
        results.append(CheckResult("Packaging API health", "fail", str(exc)))

    try:
        products = request_json(api_url, "GET", "/api/products")
        has_lsap = isinstance(products, list) and any(product.get("id") == "lsap" for product in products)
        results.append(CheckResult("Product manifest lsap", "ok" if has_lsap else "fail", "product lsap is loaded"))
    except Exception as exc:
        results.append(CheckResult("Product manifest lsap", "fail", str(exc)))

    try:
        builds = request_json(api_url, "GET", "/api/builds")
        ok = isinstance(builds, list)
        results.append(CheckResult("Build API", "ok" if ok else "fail", "list builds endpoint is reachable"))
        if ok:
            external_queued = queued_non_seed_builds(builds, namespace)
            status = "warn" if external_queued else "ok"
            detail = (
                "no non-seed queued builds"
                if not external_queued
                else f"{len(external_queued)} non-seed queued build(s) may be claimed by runner APIs"
            )
            results.append(CheckResult("Runner claim queue isolation", status, detail))
    except Exception as exc:
        results.append(CheckResult("Build API", "fail", str(exc)))

    return results


def print_checks(results: list[CheckResult]) -> None:
    print("\nConfirmation lights:")
    for result in results:
        print(f"  {light(result.status)} {result.name}: {result.detail}")


def ensure_preflight(api_url: str, namespace: str, strict_queue: bool = False) -> None:
    checks = run_checks(api_url, namespace)
    print_checks(checks)
    failed = [item for item in checks if item.status == "fail"]
    if failed:
        raise RuntimeError("preflight checks failed; fix the failed items before seeding")
    if strict_queue:
        queue_warnings = [
            item
            for item in checks
            if item.name == "Runner claim queue isolation" and item.status == "warn"
        ]
        if queue_warnings:
            raise RuntimeError(
                "queued non-seed builds may be claimed by runner APIs; "
                "clear or cancel them before running seed"
            )


def seed(args: argparse.Namespace) -> int:
    progress = Progress(total=6)

    progress.step("Run environment checks")
    ensure_preflight(args.api_url, args.namespace, strict_queue=True)

    progress.step("Upload validation input files")
    license_upload = upload_seed_file(args.api_url, "validation-license.lic", "license for flow validation")
    package_upload = {"fileName": "preview-package.tar.gz", "content": "local control-plane fixture package payload"}
    windows_upload = {"fileName": "windows-setup.exe", "content": "local control-plane fixture setup payload"}
    overrides = component_overrides(args.api_url, license_upload)

    progress.step("Load existing build records")
    existing = request_json(args.api_url, "GET", "/api/builds")
    if not isinstance(existing, list):
        raise RuntimeError(f"unexpected builds response: {existing!r}")

    progress.step("Create or reuse scenario builds")
    builds_by_scenario: dict[str, dict[str, Any]] = {}

    workflow_specs = [
        ("03-succeeded preview", "linux", "qa", "1.0.0", overrides, "succeeded", "seed-linux-runner-01", package_upload, "", False),
        (
            "04-validated release-ready",
            "linux",
            "prod",
            "1.0.0",
            overrides,
            "succeeded",
            "seed-linux-runner-02",
            package_upload,
            "",
            True,
        ),
        (
            "05-release blocked latest",
            "linux",
            "qa",
            "latest",
            None,
            "succeeded",
            "seed-linux-runner-03",
            package_upload,
            "",
            True,
        ),
        (
            "06-windows preview succeeded",
            "windows",
            "qa",
            "1.0.0",
            overrides,
            "succeeded",
            "seed-windows-runner-01",
            windows_upload,
            "",
            False,
        ),
        (
            "07-failed retryable",
            "linux",
            "qa",
            "1.0.0",
            overrides,
            "failed",
            "seed-linux-runner-04",
            None,
            "seed: component checksum mismatch",
            False,
        ),
    ]

    for scenario, target, profile, version, item_overrides, terminal_status, runner_id, artifact, error, should_validate in workflow_specs:
        body = build_request(scenario, target, profile, version, args.namespace, item_overrides)
        build = ensure_build(args.api_url, existing, args.namespace, scenario, body)
        build = run_to_terminal_state(
            args.api_url,
            build,
            runner_id,
            terminal_status,
            artifact,
            error,
            validate=should_validate,
        )
        builds_by_scenario[scenario] = build

    pending_scenario = "01-pending preview"
    pending_body = build_request(pending_scenario, "linux", "qa", "1.0.0", args.namespace, overrides)
    builds_by_scenario[pending_scenario] = ensure_build(args.api_url, existing, args.namespace, pending_scenario, pending_body)

    queued_scenario = "02-queued linux"
    queued_body = build_request(queued_scenario, "linux", "qa", "1.0.0", args.namespace, overrides)
    queued_build = ensure_build(args.api_url, existing, args.namespace, queued_scenario, queued_body)
    builds_by_scenario[queued_scenario] = approve_build(args.api_url, queued_build)

    scenario_order = [
        "01-pending preview",
        "02-queued linux",
        "03-succeeded preview",
        "04-validated release-ready",
        "05-release blocked latest",
        "06-windows preview succeeded",
        "07-failed retryable",
    ]
    builds = [builds_by_scenario[scenario] for scenario in scenario_order]

    progress.step("Verify release gates")
    gate_results: list[CheckResult] = []
    for build in builds:
        check = request_json(args.api_url, "GET", f"/api/builds/{build['id']}/release-check")
        scenario = build["variables"]["seedScenario"]
        expected_status = "warn" if scenario == "05-release blocked latest" else "ok"
        if scenario == "04-validated release-ready" and not check["releaseReady"]:
            expected_status = "fail"
        if scenario == "05-release blocked latest" and check["releaseReady"]:
            expected_status = "fail"
        gate_results.append(
            CheckResult(
                scenario,
                expected_status,
                f"status={build['status']} preview={check['previewReady']} "
                f"release={check['releaseReady']} blocking={check['blockingCount']}",
            )
        )

    progress.step("Print confirmation lights")
    print_checks(gate_results)
    print(f"\nSeed namespace: {args.namespace}")
    print(f"API: {args.api_url}")
    return 0 if all(item.status != "fail" for item in gate_results) else 1


def check(args: argparse.Namespace) -> int:
    results = run_checks(args.api_url, args.namespace)
    print_checks(results)
    return 0 if all(item.status != "fail" for item in results) else 1


def try_request(api_url: str, method: str, path: str, body: dict[str, Any] | None = None) -> tuple[bool, Any]:
    try:
        return True, request_json(api_url, method, path, body)
    except Exception as exc:
        return False, str(exc)


def seed_demo(args: argparse.Namespace) -> int:
    """Seed rich realistic data across artifacts, builds, releases, users, registries, secrets, runners, and workflows."""
    api_url = args.api_url.rstrip("/")
    namespace = args.namespace or "demo-acceptance"
    progress = Progress(total=9)

    progress.step("Run preflight health & manifest checks")
    ensure_preflight(api_url, namespace, strict_queue=False)

    progress.step("Seed built-in local accounts (5 roles)")
    demo_users = [
        ("admin", "系统管理员", "admin", "VelaDemo!2026"),
        ("ops.chen", "陈明 · 交付运维", "operator", "VelaDemo!2026"),
        ("qa.lin", "林静 · 质量测试", "qa", "VelaDemo!2026"),
        ("pm.wang", "王磊 · 产品经理", "product", "VelaDemo!2026"),
        ("viewer.zhou", "周敏 · 只读审计", "viewer", "VelaDemo!2026"),
    ]
    existing_users_ok, existing_users_resp = try_request(api_url, "GET", "/api/users")
    existing_usernames = {
        u.get("username")
        for u in ((existing_users_resp or {}).get("items") or [])
        if isinstance(u, dict)
    } if existing_users_ok else set()
    for username, display_name, role, password in demo_users:
        if username in existing_usernames:
            print(f"    {light('ok')} user exists: {username} ({role})")
            continue
        ok, res = try_request(api_url, "POST", "/api/users", {
            "username": username,
            "displayName": display_name,
            "role": role,
            "password": password,
            "enabled": True,
        })
        print(f"    {light('ok' if ok else 'warn')} user {username} ({role}): {'created' if ok else res}")

    progress.step("Seed product overlays (profiles & customers)")
    overlays = [
        ("profiles", "staging", {"ports": {"web": 48100}, "database": {"passwordPolicy": "strong"}, "modules": {"camera": True, "push": True, "map": True}}),
        ("customers", "city-bank", {"customer": {"name": "城市商业银行", "license": "enterprise"}, "ports": {"web": 49200}, "database": {"passwordPolicy": "strong"}}),
        ("customers", "north-grid", {"customer": {"name": "北方电网专网", "license": "offline-enterprise"}, "ports": {"web": 49300}, "modules": {"camera": False, "push": True, "map": True}}),
    ]
    for kind, name, payload in overlays:
        ok, res = try_request(api_url, "PUT", f"/api/products/lsap/overlays/{kind}/{name}", payload)
        print(f"    {light('ok' if ok else 'warn')} overlay {kind}/{name}: {'saved' if ok else res}")

    progress.step("Seed secret references & verify resolution")
    secrets = [
        ("rustfs-access", "RustFS Access Key", "secret:storage/rustfs-access", "组件输入/输出 S3 访问键", "platform-infra"),
        ("rustfs-secret", "RustFS Secret Key", "secret:storage/rustfs-secret", "组件输入/输出 S3 密钥", "platform-infra"),
        ("harbor-oci-pull", "Harbor 镜像拉取凭据", "secret:oci/harbor-pull", "OCI 容器镜像仓库只读凭据", "release-ops"),
        ("gitlab-corp-pat", "GitLab 组织只读 Token", "secret:gitlab/corp-pat", "GitLab 项目与流水线查询", "release-ops"),
        ("ops-webhook-url", "运维通知 Webhook", "secret:notify/ops-webhook", "构建与发布事件外部通知", "sre-team"),
        ("release-stable-token", "Stable 通道分发令牌", "secret:release/stable-token", "客户受控下载通道认证", "release-ops"),
    ]
    existing_secrets_ok, existing_secrets = try_request(api_url, "GET", "/api/secret-references")
    existing_secret_ids = {s.get("id") for s in (existing_secrets or []) if isinstance(s, dict)} if existing_secrets_ok else set()
    for sid, name, ref, purpose, owner in secrets:
        if sid not in existing_secret_ids:
            ok, res = try_request(api_url, "POST", "/api/secret-references", {
                "id": sid,
                "name": name,
                "secretRef": ref,
                "purpose": purpose,
                "owner": owner,
                "status": "enabled",
                "version": "v1",
            })
            print(f"    {light('ok' if ok else 'warn')} secret {sid}: {'created' if ok else res}")
        v_ok, _ = try_request(api_url, "POST", f"/api/secret-references/{sid}/verify", {})
        if v_ok:
            print(f"    {light('ok')} secret verified: {sid}")

    progress.step("Seed OCI registries & manual artifact uploads")
    registries = [
        {
            "id": "corp-harbor",
            "name": "企业 Harbor 镜像仓库",
            "driver": "harbor",
            "endpoint": "https://harbor.internal.example.com",
            "authMode": "basic",
            "username": "vela-puller",
            "secretRef": "secret:oci/harbor-pull",
            "allowedRepositories": ["lsap/*", "platform/*"],
            "enabled": True,
        },
        {
            "id": "gitlab-registry",
            "name": "GitLab Container Registry",
            "driver": "gitlab",
            "endpoint": "https://registry.gitlab.example.com",
            "authMode": "bearer-robot",
            "username": "gitlab-ci-token",
            "secretRef": "secret:gitlab/corp-pat",
            "allowedRepositories": ["platform/*"],
            "enabled": True,
        },
        {
            "id": "offline-mirror",
            "name": "内网离线镜像缓存",
            "driver": "registry-v2",
            "endpoint": "https://mirror.registry.internal",
            "authMode": "anonymous",
            "allowedRepositories": ["library/*", "lsap/*"],
            "enabled": False,
        },
    ]
    reg_ok, reg_page = try_request(api_url, "GET", "/api/oci-registries")
    existing_reg_ids = {r.get("id") for r in ((reg_page or {}).get("items") or []) if isinstance(r, dict)} if reg_ok else set()
    for reg in registries:
        if reg["id"] in existing_reg_ids:
            print(f"    {light('ok')} registry exists: {reg['id']}")
            continue
        ok, res = try_request(api_url, "POST", "/api/oci-registries", reg)
        print(f"    {light('ok' if ok else 'warn')} registry {reg['id']}: {'created' if ok else res}")

    upload_specs = [
        ("lsap-enterprise-license-2026.lic", "VELA-ENTERPRISE-LICENSE-2026-CITY-BANK\nvalidUntil=2027-12-31\n"),
        ("city-bank-root-ca.pem", "-----BEGIN CERTIFICATE-----\nDEMO-CITY-BANK-ROOT-CA\n-----END CERTIFICATE-----\n"),
        ("location-engine-2.4.0-linux-amd64.tar.gz", "demo tarball payload for location-engine 2.4.0 linux/amd64\n" * 64),
        ("location-guard-2.4.0-linux-amd64.tar.gz", "demo tarball payload for location-guard 2.4.0 linux/amd64\n" * 48),
        ("lsap-ui-bundle-2.4.0.zip", "demo zip bundle payload for lsap-ui 2.4.0\n" * 40),
        ("north-grid-offline-config-pack.tar.gz", "demo offline config pack for north-grid\n" * 32),
    ]
    existing_uploads_ok, existing_uploads = try_request(api_url, "GET", "/api/uploads")
    existing_upload_names = {u.get("fileName") for u in (existing_uploads or []) if isinstance(u, dict)} if existing_uploads_ok else set()
    license_upload = None
    for fname, content in upload_specs:
        if fname in existing_upload_names:
            found_u = next((u for u in (existing_uploads or []) if u.get("fileName") == fname), None)
            if fname == "lsap-enterprise-license-2026.lic":
                license_upload = found_u
            print(f"    {light('ok')} upload exists: {fname}")
            continue
        uploaded = upload_seed_file(api_url, fname, content)
        if fname == "lsap-enterprise-license-2026.lic":
            license_upload = uploaded
        print(f"    {light('ok')} uploaded: {fname} -> {uploaded.get('id')}")
    if not license_upload:
        license_upload = upload_seed_file(api_url, "validation-license.lic", "license for demo")
    overrides = component_overrides(api_url, license_upload)
    overrides["location-worker"] = {
        "kind": "fixed-url",
        "url": f"{api_url}/seed-artifacts/location-worker-2.4.0.tar.gz",
    }

    progress.step("Prepare runner telemetry via build executions")
    print(f"    {light('ok')} runners will be populated via real claim + heartbeat lifecycle")

    progress.step("Seed 12 installer builds across full lifecycle (Linux & Windows)")
    existing = request_json(api_url, "GET", "/api/builds")
    if not isinstance(existing, list):
        raise RuntimeError(f"unexpected builds response: {existing!r}")

    linux_pkg_240 = {"fileName": "lsap-2.4.0-linux-amd64-installer.tar.gz", "content": "LSAP 2.4.0 Linux Offline Installer Archive\n" * 256}
    win_pkg_240 = {"fileName": "lsap-2.4.0-windows-x64-setup.exe", "content": "LSAP 2.4.0 Windows Setup Binary Fixture\n" * 256}
    linux_pkg_230 = {"fileName": "lsap-2.3.0-linux-amd64-installer.tar.gz", "content": "LSAP 2.3.0 Linux Offline Installer Archive\n" * 200}
    linux_pkg_250 = {"fileName": "lsap-2.5.0-linux-amd64-candidate.tar.gz", "content": "LSAP 2.5.0 Linux Candidate Installer Archive\n" * 220}
    win_pkg_250 = {"fileName": "lsap-2.5.0-windows-x64-candidate.exe", "content": "LSAP 2.5.0 Windows Candidate Setup Fixture\n" * 220}

    terminal_specs = [
        ("demo-07-qa-eligible-240-linux", "linux", "prod", "2.4.0", "city-bank", overrides, "succeeded", "linux-packager-01", linux_pkg_240, "", True),
        ("demo-08-qa-eligible-240-windows", "windows", "prod", "2.4.0", "city-bank", overrides, "succeeded", "windows-packager-01", win_pkg_240, "", True),
        ("demo-09-qa-eligible-230-linux", "linux", "prod", "2.3.0", "example-customer", overrides, "succeeded", "linux-packager-02", linux_pkg_230, "", True),
        ("demo-05-succeeded-unverified-linux", "linux", "qa", "2.5.0", "example-customer", overrides, "succeeded", "linux-packager-01", linux_pkg_250, "", False),
        ("demo-06-succeeded-unverified-windows", "windows", "qa", "2.5.0", "north-grid", overrides, "succeeded", "windows-packager-01", win_pkg_250, "", False),
        ("demo-10-blocked-latest", "linux", "qa", "latest", "example-customer", overrides, "succeeded", "linux-packager-02", linux_pkg_250, "", False),
        ("demo-11-failed-retryable", "linux", "qa", "2.4.1", "city-bank", overrides, "failed", "linux-packager-02", None, "component location-guard sha256 verification failed: expected 9f8a... got 3b1c...", False),
    ]
    builds_map: dict[str, dict[str, Any]] = {}
    for scenario, target, profile, version, customer, item_overrides, term_status, runner_id, artifact, err_msg, do_qualify in terminal_specs:
        body = build_request(scenario, target, profile, version, namespace, item_overrides)
        body["customer"] = customer
        build = ensure_build(api_url, existing, namespace, scenario, body)
        was_new = build["status"] in {"pending_approval", "queued"}
        build = run_to_terminal_state(api_url, build, runner_id, term_status, artifact, err_msg, validate=do_qualify)
        if was_new:
            append_log(api_url, build["id"], runner_id, f"[stage:resolve] locked 5 components for lsap {version} ({target})")
            append_log(api_url, build["id"], runner_id, f"[stage:package] assembled installer payload for customer={customer}")
            if term_status == "succeeded":
                append_log(api_url, build["id"], runner_id, "[stage:verify] sha256 manifest verified and uploaded to artifact storage")
            else:
                append_log(api_url, build["id"], runner_id, f"[stage:error] {err_msg}")
        builds_map[scenario] = build

    # Active running build with real-time logs
    running_body = build_request("demo-04-running-linux", "linux", "qa", "2.5.0", namespace, overrides)
    running_build = ensure_build(api_url, existing, namespace, "demo-04-running-linux", running_body)
    if running_build["status"] == "pending_approval":
        running_build = approve_build(api_url, running_build)
    if running_build["status"] == "queued":
        running_build = claim_build(api_url, running_build, "linux-packager-01")
        try_request(api_url, "POST", f"/api/runner/tasks/{running_build['id']}/heartbeat", {
            "runnerId": "linux-packager-01",
            "message": "heartbeat stage=package progress=68%",
        })
        append_log(api_url, running_build["id"], "linux-packager-01", "[stage:resolve] BuildLock verified (6/6 components cached)")
        append_log(api_url, running_build["id"], "linux-packager-01", "[stage:package] compressing runtime bundle (68%)...")
    builds_map["demo-04-running-linux"] = running_build

    # Rejected build
    rejected_body = build_request("demo-12-rejected", "linux", "prod", "2.4.0-hotfix", namespace, overrides)
    rejected_build = ensure_build(api_url, existing, namespace, "demo-12-rejected", rejected_body)
    if rejected_build["status"] == "pending_approval":
        try_request(api_url, "POST", f"/api/builds/{rejected_build['id']}/reject", {"reason": "待补充压测报告后再审批"})
    builds_map["demo-12-rejected"] = rejected_build

    # Pending & queued builds for interactive manual approval / claim testing
    for scenario, target, profile, version, customer, do_approve in [
        ("demo-01-pending-linux", "linux", "prod", "2.5.0", "city-bank", False),
        ("demo-02-pending-windows", "windows", "qa", "2.5.0", "north-grid", False),
        ("demo-03-queued-linux", "linux", "staging", "2.5.0", "example-customer", True),
    ]:
        body = build_request(scenario, target, profile, version, namespace, overrides)
        body["customer"] = customer
        build = ensure_build(api_url, existing, namespace, scenario, body)
        if do_approve and build["status"] == "pending_approval":
            build = approve_build(api_url, build)
        builds_map[scenario] = build

    progress.step("Seed product releases (2.4.0 beta/rc & 2.5.0 stable)")
    rel_ok, existing_rels = try_request(api_url, "GET", "/api/product-releases?productId=lsap")
    existing_rel_keys = {
        (r.get("version"), r.get("targetChannel"))
        for r in (existing_rels or [])
        if isinstance(r, dict)
    } if rel_ok else set()

    release_specs = [
        ("2.4.0", "beta", ["linux", "windows"], True),
        ("2.4.0", "rc", ["linux"], False),
        ("2.5.0", "stable", ["linux", "windows"], False),
    ]
    for version, channel, platforms, fill_notes in release_specs:
        if (version, channel) in existing_rel_keys:
            print(f"    {light('ok')} release exists: {version} / {channel}")
            continue
        ok, rel = try_request(api_url, "POST", "/api/product-releases", {
            "productId": "lsap",
            "version": version,
            "targetChannel": channel,
            "targetPlatforms": platforms,
        })
        if not ok or not isinstance(rel, dict):
            print(f"    {light('warn')} release {version}/{channel}: {rel}")
            continue
        print(f"    {light('ok')} created release: {version} / {channel} ({rel['id']})")
        if version == "2.4.0":
            for key_name in ("demo-07-qa-eligible-240-linux", "demo-08-qa-eligible-240-windows"):
                if key_name.endswith("windows") and "windows" not in platforms:
                    continue
                src_build = builds_map.get(key_name)
                if src_build:
                    b_ok, b_res = try_request(api_url, "POST", f"/api/product-releases/{rel['id']}/bind-build", {
                        "expectedRevision": rel["revision"],
                        "buildId": src_build["id"],
                    })
                    if b_ok and isinstance(b_res, dict):
                        rel = b_res
        if fill_notes:
            p_ok, p_res = try_request(api_url, "PUT", f"/api/product-releases/{rel['id']}/product-notes", {
                "expectedProductNotesRevision": rel["productNotesRevision"],
                "releaseTitle": f"LSAP {version} {channel.upper()} 交付版本",
                "releaseNotesMarkdown": "## 本次更新\n- 支持离线安装包一键部署与 SHA-256 校验\n- 强化组件核验目录与多平台并发构建能力\n",
                "upgradeNotice": "升级前请确认 PostgreSQL 16 已完成备份。",
                "audience": "企业版与专网交付客户",
                "changeItems": [
                    {"type": "feature", "text": "新增离线安装包 SHA-256 证据归档"},
                    {"type": "fix", "text": "修复 Windows 安装包路径转义问题"},
                ],
                "confirmed": True,
            })
            if p_ok and isinstance(p_res, dict):
                rel = p_res
            try_request(api_url, "PUT", f"/api/product-releases/{rel['id']}/engineering-notes", {
                "expectedEngineeringNotesRevision": rel["engineeringNotesRevision"],
                "migrationGuide": "",
                "noMigrationRequired": True,
                "breakingChanges": [],
                "noBreakingChanges": True,
                "rollbackGuide": "通过通道回滚切回 2.3.0 稳定指针即可，无需改动历史对象。",
                "minDependencies": "Docker 24+, PostgreSQL 16",
                "baselineComponentCommits": {"location-engine": "a1b2c3d4", "location-guard": "e5f60718"},
                "confirmed": True,
            })

    progress.step("Seed notification routing & automation workflow DAG")
    try_request(api_url, "PUT", "/api/settings/notification-routing", {
        "enabled": True,
        "routes": [
            {
                "id": "route-ops-webhook",
                "name": "运维发布 Webhook",
                "kind": "webhook",
                "enabled": True,
                "endpointSecretRef": "secret:notify/ops-webhook",
                "eventTypes": ["build.failed", "product_release.published"],
                "severities": ["critical", "error", "warning"],
            },
        ],
    })
    try_request(api_url, "PUT", "/api/automation/workflow", {
        "version": 1,
        "nodes": [
            {"id": "n-trigger", "kind": "build_trigger", "name": "安装包构建触发", "config": {}},
            {"id": "n-approve", "kind": "approval", "name": "运维审批门禁", "config": {}},
            {"id": "n-qa", "kind": "preview_validation", "name": "QA 质量验收", "config": {}},
            {"id": "n-notify", "kind": "notify", "name": "发布通知投递", "config": {"routeId": "route-ops-webhook"}},
        ],
        "edges": [
            {"id": "e-1", "source": "n-trigger", "target": "n-approve"},
            {"id": "e-2", "source": "n-approve", "target": "n-qa"},
            {"id": "e-3", "source": "n-qa", "target": "n-notify"},
        ],
    })

    print(f"\n{light('ok')} Demo acceptance dataset ready at {api_url} (namespace={namespace})")
    print("Demo built-in accounts (password: VelaDemo!2026): admin, ops.chen, qa.lin, pm.wang, viewer.zhou")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Vela seed CLI.")
    parser.add_argument("--api-url", default=DEFAULT_API_URL)
    parser.add_argument("--namespace", default=DEFAULT_NAMESPACE)

    subparsers = parser.add_subparsers(dest="command")
    subparsers.add_parser("seed", help="create flow-validation seed records")
    subparsers.add_parser("demo", help="seed rich realistic manual-acceptance dataset")
    subparsers.add_parser("check", help="run preflight checks only")
    return parser


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    if args.command in {None, "seed"}:
        return seed(args)
    if args.command == "demo":
        return seed_demo(args)
    if args.command == "check":
        return check(args)
    parser.error(f"unknown command: {args.command}")
    return 2


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:
        print(f"{light('fail')} {exc}", file=sys.stderr)
        sys.exit(1)
