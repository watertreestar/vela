import json
import http.server
import os
import pathlib
import shutil
import ssl
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

ROOT = pathlib.Path(__file__).resolve().parent
CLI = ROOT / "runner_e2e_cli.py"
sys.path.insert(0, str(ROOT))

import runner_e2e_cli
import windows_runner_check_cli


class RunnerE2ECliTest(unittest.TestCase):
    def run_cli(self, *args, env=None):
        return subprocess.run([sys.executable, str(CLI), *args], text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=30, env=env)

    def test_nomad_https_sends_client_identity_only_to_nomad(self):
        nomad = shutil.which("nomad") or (r"C:\tools\nomad\nomad.exe" if pathlib.Path(r"C:\tools\nomad\nomad.exe").is_file() else None)
        if not nomad:
            self.skipTest("Nomad TLS certificate generator is not installed")
        allocation = {
            "ID": "alloc-1", "JobID": "job-1", "TaskGroup": "builder", "DesiredStatus": "run",
            "Job": {"Meta": {"packaging.build_id": "build-1", "packaging.attempt": "1", "packaging.runner_id": "runner-1"}},
            "TaskStates": {"package": {"Failed": False}},
        }
        peers = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                peers.append(bool(self.connection.getpeercert()))
                payload = json.dumps(allocation if self.path.startswith("/v1/allocation/") else {"status": "ok"}).encode()
                self.send_response(200)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *args):
                pass

        with tempfile.TemporaryDirectory(prefix="vela-nomad-mtls-test-") as directory:
            root = pathlib.Path(directory)
            for args in [["tls", "ca", "create", "-days=1"], ["tls", "cert", "create", "-server", "-days=1"], ["tls", "cert", "create", "-cli", "-days=1"]]:
                subprocess.run([nomad, *args], cwd=root, check=True, capture_output=True, timeout=30)
            ca = str(root / "nomad-agent-ca.pem")
            server_context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            server_context.load_cert_chain(str(root / "global-server-nomad.pem"), str(root / "global-server-nomad-key.pem"))
            server_context.load_verify_locations(cafile=ca)
            server_context.verify_mode = ssl.CERT_REQUIRED
            server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
            server.socket = server_context.wrap_socket(server.socket, server_side=True)
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            url = f"https://127.0.0.1:{server.server_port}"
            env = {"NOMAD_CACERT": ca, "NOMAD_CLIENT_CERT": str(root / "global-cli-nomad.pem"), "NOMAD_CLIENT_KEY": str(root / "global-cli-nomad-key.pem")}
            try:
                with patch.dict(os.environ, env):
                    adapter = runner_e2e_cli.HttpAdapter(url, "operator", url, "nomad-read")
                    self.assertEqual(adapter.nomad_get("/v1/status/leader"), {"status": "ok"})
                    self.assertEqual(windows_runner_check_cli.nomad_allocation_check(url, "nomad-read", "alloc-1", "build-1", "job-1").status, "ok")
                    self.assertEqual(peers, [True, True])
                    # Conductor uses its own default trust/identity, never Nomad's client key.
                    with patch("urllib.request.urlopen") as opened:
                        opened.return_value.__enter__.return_value.read.return_value = b'{"status":"ok"}'
                        self.assertEqual(adapter.health(), {"status": "ok"})
                        self.assertIsNone(opened.call_args.kwargs["context"])
                with patch.dict(os.environ, {**env, "NOMAD_CLIENT_CERT": "", "NOMAD_CLIENT_KEY": ""}):
                    with self.assertRaises((RuntimeError, OSError)):
                        adapter.nomad_get("/v1/status/leader")
                    self.assertEqual(windows_runner_check_cli.nomad_allocation_check(url, "nomad-read", "alloc-1", "build-1", "job-1").status, "fail")
                self.assertEqual(peers, [True, True], "certificate-less requests must never reach HTTP handler")
            finally:
                server.shutdown()
                server.server_close()
                thread.join(timeout=5)

    def test_fixture_report_is_contract_shaped_and_not_live_success(self):
        result = self.run_cli("check", "--fixture", "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        payload = json.loads(result.stdout)
        self.assertEqual(payload["schema"], "packaging.runner_e2e.report/v1")
        self.assertEqual(payload["mode"], "fixture")
        self.assertEqual(payload["status"], "warn")
        self.assertTrue(any(item["name"] == "Deployment boundary" and item["status"] == "warn" for item in payload["gates"]))

    def test_live_requires_nomad_url_and_read_token_without_echoing_operator_token(self):
        result = self.run_cli("check", "--live", "--api-url", "https://api.example.test", "--build-id", "build-1", "--nomad-job-id", "job-1")
        self.assertEqual(result.returncode, 1)
        self.assertIn("PACKAGING_OPERATOR_TOKEN", result.stderr)
        self.assertNotIn("human-token", result.stderr)

    def test_refuses_runner_secret_environment_without_echoing_value(self):
        env = dict(__import__("os").environ, AUTH_RUNNER_TOKEN="runner-secret-sentinel")
        result = self.run_cli("check", "--fixture", "--json", env=env)
        self.assertEqual(result.returncode, 1)
        self.assertIn("runner credential environment", result.stderr)
        self.assertNotIn("runner-secret-sentinel", result.stderr)

    def test_report_redacts_secret_like_adapter_detail(self):
        payload = runner_e2e_cli.report([runner_e2e_cli.CheckResult("x", "fail", "Authorization=Bearer-secret capability=opaque")], "fixture")
        rendered = json.dumps(payload)
        self.assertNotIn("Bearer-secret", rendered)
        self.assertNotIn("opaque", rendered)

    def test_evidence_binding_rejects_mismatched_runner_output(self):
        evidence = runner_e2e_cli.FixtureAdapter().evidence("build-1")
        evidence["checksumRunnerId"] = "other-runner"
        self.assertFalse(runner_e2e_cli.evidence_binding_ok(evidence, "build-1"))

    def test_allocation_completion_requires_bound_terminal_package_task(self):
        complete = {"JobID": "job-1", "TaskGroup": "builder", "DesiredStatus": "run", "ClientStatus": "complete", "TaskStates": {"package": {"State": "dead", "Failed": False}}}
        self.assertTrue(runner_e2e_cli.allocation_complete(complete, "job-1"))
        self.assertFalse(runner_e2e_cli.allocation_complete({**complete, "JobID": "other-job"}, "job-1"))
        self.assertFalse(runner_e2e_cli.allocation_complete({**complete, "DesiredStatus": "stop"}, "job-1"))
        self.assertFalse(runner_e2e_cli.allocation_complete({**complete, "TaskStates": {}}, "job-1"))

    def test_live_check_compares_conductor_and_nomad_evidence(self):
        class Adapter(runner_e2e_cli.FixtureAdapter):
            def evidence(self, build_id):
                result = super().evidence(build_id)
                result["nomadJobId"] = "different-job"
                return result

        results = runner_e2e_cli.checks(Adapter(), "build-1", "job-1", live=True)
        mismatch = next(item for item in results if item.name == "Conductor-to-Nomad job binding")
        self.assertEqual(mismatch.status, "fail")

    def test_live_check_rejects_multiple_active_allocations(self):
        class Adapter(runner_e2e_cli.FixtureAdapter):
            def allocations(self, job_id):
                good = super().allocations(job_id)[0]
                return [good, {**good, "ClientStatus": "running"}]

        results = runner_e2e_cli.checks(Adapter(), "build-1", "job-1", live=True)
        allocation_gate = next(item for item in results if item.name == "Nomad allocation completion")
        self.assertEqual(allocation_gate.status, "fail")

    def test_live_check_rejects_job_with_wrong_dispatch_metadata(self):
        class Adapter(runner_e2e_cli.FixtureAdapter):
            def nomad_job(self, job_id):
                result = super().nomad_job(job_id)
                result["Meta"]["packaging.build_id"] = "other-build"
                return result

        results = runner_e2e_cli.checks(Adapter(), "build-1", "job-1", live=True)
        job_gate = next(item for item in results if item.name == "Nomad batch job evidence")
        self.assertEqual(job_gate.status, "fail")


if __name__ == "__main__":
    unittest.main()
