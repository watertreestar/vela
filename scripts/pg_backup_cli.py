#!/usr/bin/env python3
"""PostgreSQL logical backup, integrity verification, and restore CLI for Vela."""

from __future__ import annotations

import argparse
import hashlib
import hmac
import json
import os
import re
import subprocess
import sys
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any, Mapping, Sequence
from urllib.parse import parse_qsl, quote, unquote, urlencode, urlsplit, urlunsplit


SCHEMA_VERSION = "vela.pg_backup/v1"
SHA256_RE = re.compile(r"^[0-9a-fA-F]{64}$")
LABEL_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$")
MANAGED_DUMP_GLOB = "vela-pg-*.dump"
BACKUP_STAMP_RE = re.compile(r"(?:^|-)(\d{8}T\d{6}Z)(?:-|\.|$)")
CHUNK_SIZE = 1024 * 1024


@dataclass(frozen=True)
class DatabaseTarget:
    sanitized_url: str
    password: str | None
    host: str
    port: int | None
    database: str
    user: str
    sslmode: str
    redaction_values: tuple[str, ...]

    def metadata_dict(self) -> dict[str, Any]:
        return {
            "host": self.host,
            "port": self.port,
            "name": self.database,
            "user": self.user,
            "sslmode": self.sslmode,
        }


def resolve_database_url(spec: str | None, env: Mapping[str, str] | None = None) -> str:
    source_env = os.environ if env is None else env
    raw = (spec or "").strip()
    if not raw:
        raw = "env:DATABASE_URL"
    if raw.startswith("env:"):
        env_name = raw[4:].strip()
        if not env_name:
            raise ValueError("database URL env reference is empty (expected env:<VAR_NAME>)")
        value = source_env.get(env_name, "").strip()
        if not value:
            raise ValueError(f"environment variable {env_name} is not set or empty")
        return value
    return raw


def parse_database_url(spec: str | None, env: Mapping[str, str] | None = None) -> DatabaseTarget:
    raw_url = resolve_database_url(spec, env=env)
    parsed = urlsplit(raw_url)
    scheme = (parsed.scheme or "").lower()
    if scheme not in ("postgres", "postgresql"):
        raise ValueError(f"unsupported database URL scheme {parsed.scheme!r}; expected postgres or postgresql")

    hostname = parsed.hostname or ""
    if not hostname:
        raise ValueError("database URL is missing host")
    try:
        port = parsed.port
    except ValueError as exc:
        raise ValueError("database URL contains an invalid port") from exc

    database = unquote((parsed.path or "").lstrip("/"))
    if not database:
        raise ValueError("database URL is missing database name")

    raw_user = parsed.username
    username = unquote(raw_user) if raw_user is not None else ""

    raw_netloc_password = parsed.password
    password: str | None = unquote(raw_netloc_password) if raw_netloc_password is not None else None

    filtered_query: list[tuple[str, str]] = []
    sslmode = ""
    query_passwords: list[str] = []
    for key, value in parse_qsl(parsed.query, keep_blank_values=True):
        lower_key = key.lower()
        if lower_key == "password":
            query_passwords.append(value)
            if password is None and value:
                password = value
            continue
        if lower_key == "sslmode":
            sslmode = value
        filtered_query.append((key, value))

    host_part = f"[{hostname}]" if ":" in hostname else hostname
    port_part = f":{port}" if port is not None else ""
    user_part = f"{quote(username, safe='')}@" if username else ""
    sanitized_netloc = f"{user_part}{host_part}{port_part}"
    sanitized_query = urlencode(filtered_query)
    sanitized_url = urlunsplit((scheme, sanitized_netloc, f"/{quote(database, safe='')}", sanitized_query, ""))

    secrets: list[str] = []
    if password is not None or query_passwords:
        secrets.append(raw_url)
    if password:
        secrets.append(password)
    if raw_netloc_password:
        secrets.append(raw_netloc_password)
    for qp in query_passwords:
        if qp:
            secrets.append(qp)
            secrets.append(quote(qp, safe=""))
    deduped_secrets = tuple(sorted({s for s in secrets if s}, key=len, reverse=True))

    return DatabaseTarget(
        sanitized_url=sanitized_url,
        password=password,
        host=hostname,
        port=port,
        database=database,
        user=username,
        sslmode=sslmode,
        redaction_values=deduped_secrets,
    )


def redact_secrets(text: str, secrets: Sequence[str]) -> str:
    result = text
    for secret in sorted({s for s in secrets if s}, key=len, reverse=True):
        result = result.replace(secret, "***")
    return result


def build_child_env(target: DatabaseTarget, base_env: Mapping[str, str] | None = None) -> dict[str, str]:
    env = dict(os.environ if base_env is None else base_env)
    env.pop("DATABASE_URL", None)
    if target.password is not None:
        env["PGPASSWORD"] = target.password
    return env


def compute_sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        while True:
            chunk = handle.read(CHUNK_SIZE)
            if not chunk:
                break
            digest.update(chunk)
    return digest.hexdigest()


def parse_sha256_file(path: Path) -> str:
    content = path.read_text(encoding="utf-8").strip()
    if not content:
        raise ValueError(f"checksum file is empty: {path}")
    first_line = content.splitlines()[0].strip()
    token = first_line.split()[0] if first_line else ""
    if not SHA256_RE.match(token):
        raise ValueError(f"invalid SHA-256 digest in {path}")
    return token.lower()


def validate_label(label: str | None) -> str:
    if label is None:
        return ""
    cleaned = label.strip()
    if not cleaned:
        return ""
    if ".." in cleaned or not LABEL_RE.match(cleaned):
        raise ValueError(
            "invalid --label: must start with alphanumeric and contain only [A-Za-z0-9._-] without '..'"
        )
    return cleaned


def safe_db_slug(name: str) -> str:
    slug = re.sub(r"[^A-Za-z0-9._-]+", "-", name).strip(".-")
    return slug or "postgres"


def default_checksum_path(backup_file: Path) -> Path:
    return Path(f"{backup_file}.sha256")


def default_meta_path(backup_file: Path) -> Path:
    if backup_file.suffix == ".dump":
        return backup_file.with_suffix(".meta.json")
    return Path(f"{backup_file}.meta.json")


def run_pg_command(
    cmd: list[str],
    *,
    env: Mapping[str, str] | None = None,
    redaction_values: Sequence[str] = (),
) -> subprocess.CompletedProcess[str]:
    try:
        completed = subprocess.run(
            cmd,
            env=dict(env) if env is not None else None,
            capture_output=True,
            text=True,
            check=False,
        )
    except FileNotFoundError as exc:
        raise RuntimeError(f"required PostgreSQL client binary not found: {cmd[0]}") from exc
    if completed.returncode != 0:
        detail = (completed.stderr or completed.stdout or f"exit code {completed.returncode}").strip()
        safe_detail = redact_secrets(detail, redaction_values)
        raise RuntimeError(f"{cmd[0]} failed (exit {completed.returncode}): {safe_detail}")
    return completed


def backup_database(
    *,
    database_url: str | None,
    output_dir: Path,
    label: str | None = None,
    pg_dump_bin: str = "pg_dump",
    now: datetime | None = None,
    env: Mapping[str, str] | None = None,
) -> dict[str, Any]:
    target = parse_database_url(database_url, env=env)
    clean_label = validate_label(label)
    timestamp_dt = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    created_at = timestamp_dt.strftime("%Y-%m-%dT%H:%M:%SZ")
    stamp = timestamp_dt.strftime("%Y%m%dT%H%M%SZ")

    output_dir.mkdir(parents=True, exist_ok=True)
    db_slug = safe_db_slug(target.database)
    stem = f"vela-pg-{db_slug}-{stamp}"
    if clean_label:
        stem = f"{stem}-{clean_label}"

    dump_path = output_dir / f"{stem}.dump"
    checksum_path = default_checksum_path(dump_path)
    meta_path = default_meta_path(dump_path)

    cmd = [
        pg_dump_bin,
        "--format=custom",
        "--no-owner",
        "--no-privileges",
        "--file",
        str(dump_path),
        "--dbname",
        target.sanitized_url,
    ]
    child_env = build_child_env(target, base_env=env)

    try:
        run_pg_command(cmd, env=child_env, redaction_values=target.redaction_values)
        if not dump_path.is_file() or dump_path.stat().st_size == 0:
            raise RuntimeError(f"pg_dump did not produce a non-empty backup file: {dump_path}")
    except Exception:
        if dump_path.exists():
            try:
                dump_path.unlink()
            except OSError:
                pass
        raise

    size_bytes = dump_path.stat().st_size
    sha256_hex = compute_sha256(dump_path)

    checksum_path.write_text(f"{sha256_hex}  {dump_path.name}\n", encoding="utf-8")

    metadata: dict[str, Any] = {
        "schemaVersion": SCHEMA_VERSION,
        "createdAt": created_at,
        "label": clean_label,
        "backupFile": dump_path.name,
        "checksumFile": checksum_path.name,
        "format": "custom",
        "sha256": sha256_hex,
        "sizeBytes": size_bytes,
        "database": target.metadata_dict(),
    }
    meta_path.write_text(json.dumps(metadata, indent=2, sort_keys=False) + "\n", encoding="utf-8")

    return {
        "ok": True,
        "schemaVersion": SCHEMA_VERSION,
        "createdAt": created_at,
        "label": clean_label,
        "backupFile": str(dump_path),
        "checksumFile": str(checksum_path),
        "metadataFile": str(meta_path),
        "sha256": sha256_hex,
        "sizeBytes": size_bytes,
        "database": target.metadata_dict(),
    }


def verify_backup(
    *,
    backup_file: Path,
    sha256_file: Path | None = None,
    meta_file: Path | None = None,
    pg_restore_bin: str = "pg_restore",
) -> dict[str, Any]:
    errors: list[str] = []
    checksum_path = sha256_file or default_checksum_path(backup_file)
    explicit_meta = meta_file is not None
    resolved_meta_path = meta_file or default_meta_path(backup_file)

    size_bytes = 0
    actual_sha256 = ""
    expected_sha256 = ""
    toc_entries = 0
    metadata_verified = False

    if not backup_file.is_file():
        errors.append(f"backup file does not exist: {backup_file}")
    else:
        size_bytes = backup_file.stat().st_size
        if size_bytes <= 0:
            errors.append(f"backup file is empty: {backup_file}")
        else:
            actual_sha256 = compute_sha256(backup_file)

    if not checksum_path.is_file():
        errors.append(f"checksum file does not exist: {checksum_path}")
    else:
        try:
            expected_sha256 = parse_sha256_file(checksum_path)
            if actual_sha256 and not hmac.compare_digest(actual_sha256, expected_sha256):
                errors.append(
                    f"SHA-256 mismatch: expected {expected_sha256}, actual {actual_sha256}"
                )
        except ValueError as exc:
            errors.append(str(exc))

    if resolved_meta_path.is_file():
        try:
            meta = json.loads(resolved_meta_path.read_text(encoding="utf-8"))
            if not isinstance(meta, dict):
                raise ValueError("metadata root must be a JSON object")
            if meta.get("schemaVersion") != SCHEMA_VERSION:
                errors.append(
                    f"unexpected metadata schemaVersion: {meta.get('schemaVersion')!r} (expected {SCHEMA_VERSION!r})"
                )
            meta_sha = str(meta.get("sha256") or "").lower()
            if actual_sha256 and meta_sha and not hmac.compare_digest(actual_sha256, meta_sha):
                errors.append(f"metadata SHA-256 mismatch: metadata has {meta_sha}, actual {actual_sha256}")
            meta_size = meta.get("sizeBytes")
            if size_bytes and isinstance(meta_size, int) and meta_size != size_bytes:
                errors.append(f"metadata sizeBytes mismatch: metadata has {meta_size}, actual {size_bytes}")
            if not errors:
                metadata_verified = True
        except (OSError, ValueError, json.JSONDecodeError) as exc:
            errors.append(f"failed to parse metadata file {resolved_meta_path}: {exc}")
    elif explicit_meta:
        errors.append(f"metadata file does not exist: {resolved_meta_path}")

    if not errors:
        try:
            completed = run_pg_command([pg_restore_bin, "--list", str(backup_file)])
            toc_lines = [
                line.strip()
                for line in (completed.stdout or "").splitlines()
                if line.strip() and not line.lstrip().startswith(";")
            ]
            toc_entries = len(toc_lines)
            if not (completed.stdout or "").strip():
                errors.append("pg_restore --list returned empty output")
        except RuntimeError as exc:
            errors.append(str(exc))

    return {
        "ok": len(errors) == 0,
        "backupFile": str(backup_file),
        "checksumFile": str(checksum_path),
        "metadataFile": str(resolved_meta_path) if resolved_meta_path.is_file() else "",
        "metadataVerified": metadata_verified,
        "sha256": actual_sha256,
        "expectedSha256": expected_sha256,
        "sizeBytes": size_bytes,
        "tocEntries": toc_entries,
        "errors": errors,
    }


def restore_database(
    *,
    backup_file: Path,
    database_url: str | None,
    yes: bool,
    clean: bool = False,
    sha256_file: Path | None = None,
    meta_file: Path | None = None,
    pg_restore_bin: str = "pg_restore",
    env: Mapping[str, str] | None = None,
) -> dict[str, Any]:
    if not yes:
        raise ValueError("restore refused: pass --yes to confirm restoring into the target database")

    target = parse_database_url(database_url, env=env)
    verification = verify_backup(
        backup_file=backup_file,
        sha256_file=sha256_file,
        meta_file=meta_file,
        pg_restore_bin=pg_restore_bin,
    )
    if not verification["ok"]:
        joined = "; ".join(verification["errors"])
        raise RuntimeError(f"pre-restore verification failed: {joined}")

    cmd = [pg_restore_bin, "--no-owner", "--no-privileges"]
    if clean:
        cmd.extend(["--clean", "--if-exists"])
    cmd.extend(["--dbname", target.sanitized_url, str(backup_file)])

    child_env = build_child_env(target, base_env=env)
    run_pg_command(cmd, env=child_env, redaction_values=target.redaction_values)

    return {
        "ok": True,
        "backupFile": str(backup_file),
        "sha256": verification["sha256"],
        "sizeBytes": verification["sizeBytes"],
        "tocEntries": verification["tocEntries"],
        "clean": clean,
        "database": target.metadata_dict(),
    }


@dataclass(frozen=True)
class BackupSet:
    dump_path: Path
    files: tuple[Path, ...]
    timestamp: datetime
    size_bytes: int

    def to_dict(self) -> dict[str, Any]:
        return {
            "backupFile": str(self.dump_path),
            "timestamp": self.timestamp.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "files": [str(path) for path in self.files],
            "sizeBytes": self.size_bytes,
        }


def _extract_backup_timestamp(dump_path: Path) -> datetime:
    matches = BACKUP_STAMP_RE.findall(dump_path.name)
    for token in reversed(matches):
        try:
            return datetime.strptime(token, "%Y%m%dT%H%M%SZ").replace(tzinfo=timezone.utc)
        except ValueError:
            continue
    return datetime.fromtimestamp(dump_path.stat().st_mtime, tz=timezone.utc)


def discover_backup_sets(backup_dir: Path) -> list[BackupSet]:
    sets: list[BackupSet] = []
    for dump_path in backup_dir.glob(MANAGED_DUMP_GLOB):
        if not dump_path.is_file():
            continue
        files: list[Path] = [dump_path]
        checksum_path = default_checksum_path(dump_path)
        if checksum_path.is_file():
            files.append(checksum_path)
        meta_path = default_meta_path(dump_path)
        if meta_path.is_file():
            files.append(meta_path)
        size_bytes = sum(path.stat().st_size for path in files)
        sets.append(
            BackupSet(
                dump_path=dump_path,
                files=tuple(files),
                timestamp=_extract_backup_timestamp(dump_path),
                size_bytes=size_bytes,
            )
        )
    sets.sort(key=lambda item: (item.timestamp, item.dump_path.name), reverse=True)
    return sets


def prune_backups(
    *,
    backup_dir: Path,
    retain_days: int = 30,
    retain_count: int = 7,
    dry_run: bool = False,
    now: datetime | None = None,
) -> dict[str, Any]:
    if not backup_dir.exists() or not backup_dir.is_dir():
        raise ValueError(f"backup directory does not exist or is not a directory: {backup_dir}")
    if retain_days < 0:
        raise ValueError("--retain-days must be >= 0")
    if retain_count < 1:
        raise ValueError("--retain-count must be >= 1")

    ref_now = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    cutoff = ref_now - timedelta(days=retain_days) if retain_days > 0 else None

    discovered = discover_backup_sets(backup_dir)
    kept: list[BackupSet] = []
    deleted: list[BackupSet] = []

    for index, item in enumerate(discovered):
        if index < retain_count:
            kept.append(item)
            continue
        if cutoff is None or item.timestamp < cutoff:
            deleted.append(item)
        else:
            kept.append(item)

    if not dry_run:
        for item in deleted:
            for path in item.files:
                if path.exists():
                    path.unlink()

    reclaimed_bytes = sum(item.size_bytes for item in deleted)
    return {
        "ok": True,
        "schemaVersion": SCHEMA_VERSION,
        "command": "prune",
        "backupDir": str(backup_dir),
        "dryRun": dry_run,
        "retainDays": retain_days,
        "retainCount": retain_count,
        "cutoff": cutoff.strftime("%Y-%m-%dT%H:%M:%SZ") if cutoff is not None else "",
        "scannedSets": len(discovered),
        "keptCount": len(kept),
        "deletedCount": len(deleted),
        "reclaimedBytes": reclaimed_bytes,
        "kept": [item.to_dict() for item in kept],
        "deleted": [item.to_dict() for item in deleted],
    }


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="pg_backup_cli.py",
        description="Vela PostgreSQL backup, verification, and restore utility.",
    )
    subparsers = parser.add_subparsers(dest="command", required=True)

    backup_p = subparsers.add_parser("backup", help="Create a verified custom-format PostgreSQL dump.")
    backup_p.add_argument(
        "--database-url",
        default="env:DATABASE_URL",
        help="PostgreSQL connection URL or env:<VAR_NAME> (default: env:DATABASE_URL).",
    )
    backup_p.add_argument("--output-dir", required=True, help="Directory where backup artifacts will be written.")
    backup_p.add_argument("--label", default="", help="Optional alphanumeric label suffix for backup files.")
    backup_p.add_argument("--pg-dump-bin", default="pg_dump", help="Path to pg_dump executable.")
    backup_p.add_argument("--json", action="store_true", help="Output JSON report.")

    verify_p = subparsers.add_parser("verify", help="Verify backup SHA-256 sidecar, metadata, and pg_restore TOC.")
    verify_p.add_argument("--backup-file", required=True, help="Path to the .dump backup file.")
    verify_p.add_argument("--sha256-file", default="", help="Optional path to .sha256 sidecar file.")
    verify_p.add_argument("--meta-file", default="", help="Optional path to .meta.json metadata file.")
    verify_p.add_argument("--pg-restore-bin", default="pg_restore", help="Path to pg_restore executable.")
    verify_p.add_argument("--json", action="store_true", help="Output JSON report.")

    restore_p = subparsers.add_parser("restore", help="Verify and restore a custom-format PostgreSQL dump.")
    restore_p.add_argument("--backup-file", required=True, help="Path to the .dump backup file.")
    restore_p.add_argument(
        "--database-url",
        default="env:DATABASE_URL",
        help="Target PostgreSQL connection URL or env:<VAR_NAME> (default: env:DATABASE_URL).",
    )
    restore_p.add_argument("--yes", action="store_true", help="Required safety confirmation to perform restore.")
    restore_p.add_argument(
        "--clean",
        action="store_true",
        help="Pass --clean --if-exists to pg_restore before recreating database objects.",
    )
    restore_p.add_argument("--sha256-file", default="", help="Optional path to .sha256 sidecar file.")
    restore_p.add_argument("--meta-file", default="", help="Optional path to .meta.json metadata file.")
    restore_p.add_argument("--pg-restore-bin", default="pg_restore", help="Path to pg_restore executable.")
    restore_p.add_argument("--json", action="store_true", help="Output JSON report.")

    prune_p = subparsers.add_parser(
        "prune",
        help="Prune old managed vela-pg-*.dump backup sets while preserving at least --retain-count newest backups.",
    )
    prune_p.add_argument("--backup-dir", required=True, help="Directory containing vela-pg-*.dump backup sets.")
    prune_p.add_argument(
        "--retain-days",
        type=int,
        default=30,
        help="Keep backups newer than N days; set 0 to prune everything beyond --retain-count (default: 30).",
    )
    prune_p.add_argument(
        "--retain-count",
        type=int,
        default=7,
        help="Always retain at least the newest N backup sets regardless of age (minimum: 1, default: 7).",
    )
    prune_p.add_argument(
        "--dry-run",
        action="store_true",
        help="Report backup sets that would be deleted without removing any files.",
    )
    prune_p.add_argument("--json", action="store_true", help="Output JSON report.")

    return parser


def emit_result(payload: dict[str, Any], as_json: bool) -> None:
    if as_json:
        print(json.dumps(payload, indent=2, ensure_ascii=False))
        return
    if payload.get("ok"):
        if payload.get("command") == "prune":
            mode = "dry-run" if payload.get("dryRun") else "applied"
            print(
                f"[OK] prune ({mode}): dir={payload['backupDir']} "
                f"scanned={payload['scannedSets']} kept={payload['keptCount']} "
                f"deleted={payload['deletedCount']} reclaimed={payload['reclaimedBytes']} bytes"
            )
        elif "metadataFile" in payload and "createdAt" in payload:
            db = payload.get("database") or {}
            print(
                f"[OK] backup created: {payload['backupFile']} "
                f"({payload['sizeBytes']} bytes, sha256={payload['sha256']}, "
                f"db={db.get('name')}@{db.get('host')})"
            )
        elif "clean" in payload:
            db = payload.get("database") or {}
            print(
                f"[OK] restore completed: {payload['backupFile']} -> "
                f"{db.get('name')}@{db.get('host')} (clean={payload['clean']})"
            )
        else:
            print(
                f"[OK] backup verified: {payload['backupFile']} "
                f"(size={payload['sizeBytes']}, sha256={payload['sha256']}, tocEntries={payload['tocEntries']})"
            )
    else:
        errors = payload.get("errors") or [payload.get("error") or "operation failed"]
        print(f"[FAIL] {'; '.join(str(item) for item in errors)}", file=sys.stderr)


def main(argv: Sequence[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    as_json = bool(getattr(args, "json", False))

    try:
        if args.command == "backup":
            result = backup_database(
                database_url=args.database_url,
                output_dir=Path(args.output_dir),
                label=args.label or None,
                pg_dump_bin=args.pg_dump_bin,
            )
            emit_result(result, as_json)
            return 0

        if args.command == "verify":
            result = verify_backup(
                backup_file=Path(args.backup_file),
                sha256_file=Path(args.sha256_file) if args.sha256_file else None,
                meta_file=Path(args.meta_file) if args.meta_file else None,
                pg_restore_bin=args.pg_restore_bin,
            )
            emit_result(result, as_json)
            return 0 if result["ok"] else 1

        if args.command == "restore":
            result = restore_database(
                backup_file=Path(args.backup_file),
                database_url=args.database_url,
                yes=bool(args.yes),
                clean=bool(args.clean),
                sha256_file=Path(args.sha256_file) if args.sha256_file else None,
                meta_file=Path(args.meta_file) if args.meta_file else None,
                pg_restore_bin=args.pg_restore_bin,
            )
            emit_result(result, as_json)
            return 0

        if args.command == "prune":
            result = prune_backups(
                backup_dir=Path(args.backup_dir),
                retain_days=int(args.retain_days),
                retain_count=int(args.retain_count),
                dry_run=bool(args.dry_run),
            )
            emit_result(result, as_json)
            return 0

        parser.error(f"unknown command: {args.command}")
        return 2
    except (ValueError, RuntimeError) as exc:
        err_payload = {"ok": False, "command": args.command, "error": str(exc)}
        if as_json:
            print(json.dumps(err_payload, indent=2, ensure_ascii=False))
        else:
            print(f"[FAIL] {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
