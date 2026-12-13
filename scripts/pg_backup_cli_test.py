from __future__ import annotations

import contextlib
import hashlib
import io
import json
import os
import subprocess
import tempfile
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from unittest import mock

from scripts import pg_backup_cli


class DatabaseUrlParsingTests(unittest.TestCase):
    def test_strips_netloc_password_and_decodes_for_pgpassword(self) -> None:
        target = pg_backup_cli.parse_database_url(
            "postgresql://vela_user:s3cr%40t%3Apass@db.internal:5433/vela_prod?sslmode=require&connect_timeout=10"
        )
        self.assertEqual(
            target.sanitized_url,
            "postgresql://vela_user@db.internal:5433/vela_prod?sslmode=require&connect_timeout=10",
        )
        self.assertEqual(target.password, "s3cr@t:pass")
        self.assertEqual(target.host, "db.internal")
        self.assertEqual(target.port, 5433)
        self.assertEqual(target.database, "vela_prod")
        self.assertEqual(target.user, "vela_user")
        self.assertEqual(target.sslmode, "require")
        self.assertNotIn("s3cr", target.sanitized_url)
        self.assertNotIn("pass", target.sanitized_url)

    def test_strips_query_password_and_preserves_ipv6(self) -> None:
        target = pg_backup_cli.parse_database_url(
            "postgres://admin@[::1]:5432/packaging?sslmode=disable&password=top-secret-query-pw"
        )
        self.assertEqual(target.sanitized_url, "postgres://admin@[::1]:5432/packaging?sslmode=disable")
        self.assertEqual(target.password, "top-secret-query-pw")
        self.assertNotIn("top-secret-query-pw", target.sanitized_url)

    def test_resolves_env_reference_and_rejects_missing(self) -> None:
        target = pg_backup_cli.parse_database_url(
            "env:CUSTOM_PG_URL",
            env={"CUSTOM_PG_URL": "postgres://u:pw123@127.0.0.1:5432/vela"},
        )
        self.assertEqual(target.database, "vela")
        self.assertEqual(target.password, "pw123")
        self.assertEqual(target.sanitized_url, "postgres://u@127.0.0.1:5432/vela")

        with self.assertRaises(ValueError):
            pg_backup_cli.parse_database_url("env:MISSING_PG_URL", env={})

    def test_rejects_unsupported_scheme(self) -> None:
        with self.assertRaises(ValueError):
            pg_backup_cli.parse_database_url("mysql://user:pw@localhost:3306/vela")

    def test_build_child_env_sets_pgpassword_and_drops_database_url(self) -> None:
        target = pg_backup_cli.parse_database_url("postgres://u:secret-xyz@localhost:5432/vela")
        child_env = pg_backup_cli.build_child_env(
            target,
            base_env={"PATH": "/usr/bin", "DATABASE_URL": "postgres://u:secret-xyz@localhost:5432/vela"},
        )
        self.assertEqual(child_env.get("PGPASSWORD"), "secret-xyz")
        self.assertNotIn("DATABASE_URL", child_env)

        no_pw_target = pg_backup_cli.parse_database_url("postgres://u@localhost:5432/vela")
        no_pw_env = pg_backup_cli.build_child_env(no_pw_target, base_env={"PATH": "/usr/bin"})
        self.assertNotIn("PGPASSWORD", no_pw_env)


class BackupVerifyRestoreTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.tmp_dir = Path(self._tmp.name)
        self.secret_password = "UltraSecretPGPassword!2026"
        self.db_url = f"postgres://packaging:{self.secret_password}@pg.internal:5432/packaging?sslmode=require"
        self.fake_dump_bytes = b"PGDMP\x01\x0e\x00fake-custom-format-payload-vela-test"

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _make_pg_dump_mock(self, payload: bytes | None = None):
        data = self.fake_dump_bytes if payload is None else payload

        def fake_run(cmd, env=None, capture_output=True, text=True, check=False):
            file_idx = cmd.index("--file")
            dump_path = Path(cmd[file_idx + 1])
            dump_path.write_bytes(data)
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

        return fake_run

    def test_backup_creates_dump_sha256_meta_without_leaking_secret(self) -> None:
        captured: list[tuple[list[str], dict[str, str] | None]] = []

        def fake_run(cmd, env=None, capture_output=True, text=True, check=False):
            captured.append((list(cmd), dict(env) if env is not None else None))
            return self._make_pg_dump_mock()(cmd, env=env, capture_output=capture_output, text=text, check=check)

        fixed_now = datetime(2026, 12, 13, 7, 30, 0, tzinfo=timezone.utc)
        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=fake_run):
            result = pg_backup_cli.backup_database(
                database_url=self.db_url,
                output_dir=self.tmp_dir / "backups",
                label="pre-release",
                now=fixed_now,
                env={"PATH": os.environ.get("PATH", "")},
            )

        self.assertTrue(result["ok"])
        self.assertEqual(len(captured), 1)
        cmd, child_env = captured[0]

        self.assertEqual(cmd[0], "pg_dump")
        self.assertIn("--format=custom", cmd)
        self.assertIn("--no-owner", cmd)
        self.assertIn("--no-privileges", cmd)
        self.assertIn("--dbname", cmd)
        dbname_arg = cmd[cmd.index("--dbname") + 1]
        self.assertEqual(dbname_arg, "postgres://packaging@pg.internal:5432/packaging?sslmode=require")
        self.assertNotIn(self.secret_password, " ".join(cmd))
        self.assertIsNotNone(child_env)
        assert child_env is not None
        self.assertEqual(child_env.get("PGPASSWORD"), self.secret_password)

        dump_path = Path(result["backupFile"])
        sha_path = Path(result["checksumFile"])
        meta_path = Path(result["metadataFile"])
        self.assertTrue(dump_path.is_file())
        self.assertTrue(sha_path.is_file())
        self.assertTrue(meta_path.is_file())
        self.assertEqual(dump_path.name, "vela-pg-packaging-20261213T073000Z-pre-release.dump")

        expected_sha = hashlib.sha256(self.fake_dump_bytes).hexdigest()
        self.assertEqual(result["sha256"], expected_sha)
        self.assertEqual(result["sizeBytes"], len(self.fake_dump_bytes))
        self.assertEqual(sha_path.read_text(encoding="utf-8"), f"{expected_sha}  {dump_path.name}\n")

        meta_raw = meta_path.read_text(encoding="utf-8")
        self.assertNotIn(self.secret_password, meta_raw)
        self.assertNotIn(self.secret_password, json.dumps(result))

        meta = json.loads(meta_raw)
        self.assertEqual(meta["schemaVersion"], "vela.pg_backup/v1")
        self.assertEqual(meta["createdAt"], "2026-12-13T07:30:00Z")
        self.assertEqual(meta["label"], "pre-release")
        self.assertEqual(meta["sha256"], expected_sha)
        self.assertEqual(meta["sizeBytes"], len(self.fake_dump_bytes))
        self.assertEqual(
            meta["database"],
            {"host": "pg.internal", "port": 5432, "name": "packaging", "user": "packaging", "sslmode": "require"},
        )

    def test_backup_rejects_unsafe_label(self) -> None:
        with self.assertRaises(ValueError):
            pg_backup_cli.backup_database(
                database_url=self.db_url,
                output_dir=self.tmp_dir,
                label="../escape",
            )

    def test_backup_removes_partial_dump_and_redacts_stderr_on_failure(self) -> None:
        def failing_run(cmd, env=None, capture_output=True, text=True, check=False):
            dump_path = Path(cmd[cmd.index("--file") + 1])
            dump_path.write_bytes(b"partial")
            return subprocess.CompletedProcess(
                cmd,
                1,
                stdout="",
                stderr=f"pg_dump: error connecting with {self.db_url} (pw={self.secret_password})",
            )

        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=failing_run):
            with self.assertRaises(RuntimeError) as ctx:
                pg_backup_cli.backup_database(
                    database_url=self.db_url,
                    output_dir=self.tmp_dir,
                )

        self.assertNotIn(self.secret_password, str(ctx.exception))
        self.assertIn("***", str(ctx.exception))
        self.assertEqual(list(self.tmp_dir.glob("*.dump")), [])

    def test_verify_passes_and_detects_tampering_and_pg_restore_errors(self) -> None:
        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=self._make_pg_dump_mock()):
            created = pg_backup_cli.backup_database(
                database_url=self.db_url,
                output_dir=self.tmp_dir,
            )

        dump_path = Path(created["backupFile"])
        list_stdout = "; Archive created at 2026-12-13\n1; 1259 16384 TABLE public builds packaging\n2; 1259 16385 TABLE public uploads packaging\n"

        with mock.patch(
            "scripts.pg_backup_cli.subprocess.run",
            return_value=subprocess.CompletedProcess(["pg_restore", "--list", str(dump_path)], 0, stdout=list_stdout, stderr=""),
        ) as run_mock:
            verified = pg_backup_cli.verify_backup(backup_file=dump_path)

        self.assertTrue(verified["ok"])
        self.assertTrue(verified["metadataVerified"])
        self.assertEqual(verified["tocEntries"], 2)
        run_mock.assert_called_once()
        self.assertEqual(run_mock.call_args.args[0], ["pg_restore", "--list", str(dump_path)])

        # Corrupt pg_restore --list failure
        with mock.patch(
            "scripts.pg_backup_cli.subprocess.run",
            return_value=subprocess.CompletedProcess(["pg_restore"], 1, stdout="", stderr="input file is corrupted"),
        ):
            failed_list = pg_backup_cli.verify_backup(backup_file=dump_path)
        self.assertFalse(failed_list["ok"])
        self.assertTrue(any("corrupted" in err for err in failed_list["errors"]))

        # Tamper with dump file bytes -> SHA-256 mismatch, must NOT invoke pg_restore
        dump_path.write_bytes(self.fake_dump_bytes + b"tampered")
        with mock.patch("scripts.pg_backup_cli.subprocess.run") as should_not_run:
            tampered = pg_backup_cli.verify_backup(backup_file=dump_path)
        self.assertFalse(tampered["ok"])
        self.assertTrue(any("SHA-256 mismatch" in err for err in tampered["errors"]))
        should_not_run.assert_not_called()

    def test_restore_refuses_without_yes_flag(self) -> None:
        with mock.patch("scripts.pg_backup_cli.subprocess.run") as run_mock:
            with self.assertRaises(ValueError) as ctx:
                pg_backup_cli.restore_database(
                    backup_file=self.tmp_dir / "any.dump",
                    database_url=self.db_url,
                    yes=False,
                )
        self.assertIn("--yes", str(ctx.exception))
        run_mock.assert_not_called()

    def test_restore_verifies_then_restores_with_clean_and_no_secret_leak(self) -> None:
        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=self._make_pg_dump_mock()):
            created = pg_backup_cli.backup_database(
                database_url=self.db_url,
                output_dir=self.tmp_dir,
            )

        dump_path = Path(created["backupFile"])
        calls: list[tuple[list[str], dict[str, str] | None]] = []

        def fake_restore_run(cmd, env=None, capture_output=True, text=True, check=False):
            calls.append((list(cmd), dict(env) if env is not None else None))
            if "--list" in cmd:
                return subprocess.CompletedProcess(cmd, 0, stdout="1; 1259 16384 TABLE public builds\n", stderr="")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=fake_restore_run):
            result = pg_backup_cli.restore_database(
                backup_file=dump_path,
                database_url=self.db_url,
                yes=True,
                clean=True,
                env={"PATH": os.environ.get("PATH", "")},
            )

        self.assertTrue(result["ok"])
        self.assertTrue(result["clean"])
        self.assertNotIn(self.secret_password, json.dumps(result))
        self.assertEqual(len(calls), 2)

        list_cmd, _ = calls[0]
        self.assertEqual(list_cmd, ["pg_restore", "--list", str(dump_path)])

        restore_cmd, restore_env = calls[1]
        self.assertEqual(
            restore_cmd,
            [
                "pg_restore",
                "--no-owner",
                "--no-privileges",
                "--clean",
                "--if-exists",
                "--dbname",
                "postgres://packaging@pg.internal:5432/packaging?sslmode=require",
                str(dump_path),
            ],
        )
        self.assertNotIn(self.secret_password, " ".join(restore_cmd))
        self.assertIsNotNone(restore_env)
        assert restore_env is not None
        self.assertEqual(restore_env.get("PGPASSWORD"), self.secret_password)

    def test_restore_aborts_when_verification_fails(self) -> None:
        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=self._make_pg_dump_mock()):
            created = pg_backup_cli.backup_database(
                database_url=self.db_url,
                output_dir=self.tmp_dir,
            )

        dump_path = Path(created["backupFile"])
        dump_path.write_bytes(b"corrupted-after-backup")

        with mock.patch("scripts.pg_backup_cli.subprocess.run") as run_mock:
            with self.assertRaises(RuntimeError) as ctx:
                pg_backup_cli.restore_database(
                    backup_file=dump_path,
                    database_url=self.db_url,
                    yes=True,
                )
        self.assertIn("pre-restore verification failed", str(ctx.exception))
        run_mock.assert_not_called()

    def test_cli_main_json_flow_and_error_redaction(self) -> None:
        out_dir = self.tmp_dir / "cli-out"
        stdout_buf = io.StringIO()
        stderr_buf = io.StringIO()

        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=self._make_pg_dump_mock()):
            with contextlib.redirect_stdout(stdout_buf), contextlib.redirect_stderr(stderr_buf):
                rc = pg_backup_cli.main(
                    [
                        "backup",
                        "--database-url",
                        self.db_url,
                        "--output-dir",
                        str(out_dir),
                        "--label",
                        "nightly",
                        "--json",
                    ]
                )
        self.assertEqual(rc, 0)
        self.assertNotIn(self.secret_password, stdout_buf.getvalue())
        self.assertNotIn(self.secret_password, stderr_buf.getvalue())
        backup_payload = json.loads(stdout_buf.getvalue())
        self.assertEqual(backup_payload["schemaVersion"], "vela.pg_backup/v1")

        # Verify via CLI --json
        stdout_buf = io.StringIO()
        with mock.patch(
            "scripts.pg_backup_cli.subprocess.run",
            return_value=subprocess.CompletedProcess(["pg_restore"], 0, stdout="1; TABLE public builds\n", stderr=""),
        ):
            with contextlib.redirect_stdout(stdout_buf):
                rc = pg_backup_cli.main(["verify", "--backup-file", backup_payload["backupFile"], "--json"])
        self.assertEqual(rc, 0)
        verify_payload = json.loads(stdout_buf.getvalue())
        self.assertTrue(verify_payload["ok"])
        self.assertEqual(verify_payload["tocEntries"], 1)

        # Restore without --yes via CLI --json returns 1
        stdout_buf = io.StringIO()
        with contextlib.redirect_stdout(stdout_buf):
            rc = pg_backup_cli.main(
                [
                    "restore",
                    "--backup-file",
                    backup_payload["backupFile"],
                    "--database-url",
                    self.db_url,
                    "--json",
                ]
            )
        self.assertEqual(rc, 1)
        refusal_payload = json.loads(stdout_buf.getvalue())
        self.assertFalse(refusal_payload["ok"])
        self.assertIn("--yes", refusal_payload["error"])
        self.assertNotIn(self.secret_password, stdout_buf.getvalue())

        # Restore failure redacts password in JSON error output
        def fail_on_restore(cmd, env=None, capture_output=True, text=True, check=False):
            if "--list" in cmd:
                return subprocess.CompletedProcess(cmd, 0, stdout="1; TABLE public builds\n", stderr="")
            return subprocess.CompletedProcess(
                cmd,
                1,
                stdout="",
                stderr=f"pg_restore: password auth failed for {self.secret_password}",
            )

        stdout_buf = io.StringIO()
        with mock.patch("scripts.pg_backup_cli.subprocess.run", side_effect=fail_on_restore):
            with contextlib.redirect_stdout(stdout_buf):
                rc = pg_backup_cli.main(
                    [
                        "restore",
                        "--backup-file",
                        backup_payload["backupFile"],
                        "--database-url",
                        self.db_url,
                        "--yes",
                        "--json",
                    ]
                )
        self.assertEqual(rc, 1)
        self.assertNotIn(self.secret_password, stdout_buf.getvalue())
        err_payload = json.loads(stdout_buf.getvalue())
        self.assertFalse(err_payload["ok"])
        self.assertIn("***", err_payload["error"])


class PruneBackupsTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.tmp_dir = Path(self._tmp.name)
        self.fixed_now = datetime(2026, 12, 13, 12, 0, 0, tzinfo=timezone.utc)

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _create_backup_set(self, age_days: int, *, label: str = "daily", with_sidecars: bool = True) -> Path:
        dt = self.fixed_now - timedelta(days=age_days)
        stamp = dt.strftime("%Y%m%dT%H%M%SZ")
        stem = f"vela-pg-packaging-{stamp}-{label}" if label else f"vela-pg-packaging-{stamp}"
        dump_path = self.tmp_dir / f"{stem}.dump"
        dump_path.write_bytes(f"dump-{age_days}".encode("utf-8"))
        if with_sidecars:
            Path(f"{dump_path}.sha256").write_text(f"{'a' * 64}  {dump_path.name}\n", encoding="utf-8")
            dump_path.with_suffix(".meta.json").write_text(json.dumps({"ageDays": age_days}) + "\n", encoding="utf-8")
        return dump_path

    def test_prune_dry_run_then_apply_respects_retain_days_and_ignores_unrelated_files(self) -> None:
        kept_dumps = [
            self._create_backup_set(1),
            self._create_backup_set(5),
            self._create_backup_set(10),
        ]
        old_dumps = [
            self._create_backup_set(35),
            self._create_backup_set(45),
            self._create_backup_set(60, with_sidecars=False),
        ]

        unrelated_txt = self.tmp_dir / "notes.txt"
        unrelated_txt.write_text("keep me\n", encoding="utf-8")
        unrelated_dump = self.tmp_dir / "other-pg-20200101T000000Z.dump"
        unrelated_dump.write_bytes(b"unrelated")
        stray_dir = self.tmp_dir / "vela-pg-subdir.dump"
        stray_dir.mkdir()

        dry = pg_backup_cli.prune_backups(
            backup_dir=self.tmp_dir,
            retain_days=30,
            retain_count=2,
            dry_run=True,
            now=self.fixed_now,
        )
        self.assertTrue(dry["ok"])
        self.assertTrue(dry["dryRun"])
        self.assertEqual(dry["scannedSets"], 6)
        self.assertEqual(dry["keptCount"], 3)
        self.assertEqual(dry["deletedCount"], 3)
        self.assertGreater(dry["reclaimedBytes"], 0)
        self.assertEqual(
            {item["backupFile"] for item in dry["deleted"]},
            {str(p) for p in old_dumps},
        )
        # Dry run must not remove any file
        for dump in old_dumps:
            self.assertTrue(dump.exists())

        applied = pg_backup_cli.prune_backups(
            backup_dir=self.tmp_dir,
            retain_days=30,
            retain_count=2,
            dry_run=False,
            now=self.fixed_now,
        )
        self.assertTrue(applied["ok"])
        self.assertFalse(applied["dryRun"])
        self.assertEqual(applied["deletedCount"], 3)
        self.assertEqual(applied["keptCount"], 3)

        for dump in kept_dumps:
            self.assertTrue(dump.exists())
            self.assertTrue(Path(f"{dump}.sha256").exists())
            self.assertTrue(dump.with_suffix(".meta.json").exists())

        for dump in old_dumps:
            self.assertFalse(dump.exists())
            self.assertFalse(Path(f"{dump}.sha256").exists())
            self.assertFalse(dump.with_suffix(".meta.json").exists())

        self.assertTrue(unrelated_txt.exists())
        self.assertTrue(unrelated_dump.exists())
        self.assertTrue(stray_dir.is_dir())

    def test_prune_always_protects_newest_retain_count_even_when_all_exceed_retain_days(self) -> None:
        d40 = self._create_backup_set(40)
        d50 = self._create_backup_set(50)
        d60 = self._create_backup_set(60)
        d70 = self._create_backup_set(70)

        result = pg_backup_cli.prune_backups(
            backup_dir=self.tmp_dir,
            retain_days=30,
            retain_count=2,
            dry_run=False,
            now=self.fixed_now,
        )
        self.assertEqual(result["keptCount"], 2)
        self.assertEqual(result["deletedCount"], 2)
        self.assertTrue(d40.exists())
        self.assertTrue(d50.exists())
        self.assertFalse(d60.exists())
        self.assertFalse(d70.exists())

    def test_prune_with_retain_days_zero_prunes_everything_beyond_retain_count(self) -> None:
        d1 = self._create_backup_set(1)
        d2 = self._create_backup_set(2)
        d3 = self._create_backup_set(3)
        d4 = self._create_backup_set(4)

        result = pg_backup_cli.prune_backups(
            backup_dir=self.tmp_dir,
            retain_days=0,
            retain_count=2,
            dry_run=False,
            now=self.fixed_now,
        )
        self.assertEqual(result["keptCount"], 2)
        self.assertEqual(result["deletedCount"], 2)
        self.assertTrue(d1.exists())
        self.assertTrue(d2.exists())
        self.assertFalse(d3.exists())
        self.assertFalse(d4.exists())

    def test_prune_falls_back_to_mtime_when_filename_has_no_utc_stamp(self) -> None:
        newer = self.tmp_dir / "vela-pg-legacy-newer.dump"
        older = self.tmp_dir / "vela-pg-legacy-older.dump"
        newer.write_bytes(b"newer")
        older.write_bytes(b"older")

        newer_ts = (self.fixed_now - timedelta(days=2)).timestamp()
        older_ts = (self.fixed_now - timedelta(days=45)).timestamp()
        os.utime(newer, (newer_ts, newer_ts))
        os.utime(older, (older_ts, older_ts))

        result = pg_backup_cli.prune_backups(
            backup_dir=self.tmp_dir,
            retain_days=30,
            retain_count=1,
            dry_run=False,
            now=self.fixed_now,
        )
        self.assertEqual(result["keptCount"], 1)
        self.assertEqual(result["deletedCount"], 1)
        self.assertTrue(newer.exists())
        self.assertFalse(older.exists())

    def test_prune_validates_inputs_and_cli_json(self) -> None:
        with self.assertRaises(ValueError):
            pg_backup_cli.prune_backups(backup_dir=self.tmp_dir / "missing")
        with self.assertRaises(ValueError):
            pg_backup_cli.prune_backups(backup_dir=self.tmp_dir, retain_count=0)
        with self.assertRaises(ValueError):
            pg_backup_cli.prune_backups(backup_dir=self.tmp_dir, retain_days=-1)

        old_dump = self._create_backup_set(90)
        new_dump = self._create_backup_set(1)
        stdout_buf = io.StringIO()
        with contextlib.redirect_stdout(stdout_buf):
            rc = pg_backup_cli.main(
                [
                    "prune",
                    "--backup-dir",
                    str(self.tmp_dir),
                    "--retain-days",
                    "30",
                    "--retain-count",
                    "1",
                    "--dry-run",
                    "--json",
                ]
            )
        self.assertEqual(rc, 0)
        payload = json.loads(stdout_buf.getvalue())
        self.assertTrue(payload["ok"])
        self.assertTrue(payload["dryRun"])
        self.assertEqual(payload["command"], "prune")
        self.assertEqual(payload["deletedCount"], 1)
        self.assertTrue(old_dump.exists())
        self.assertTrue(new_dump.exists())


if __name__ == "__main__":
    unittest.main()
