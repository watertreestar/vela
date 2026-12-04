import base64
from contextlib import contextmanager, redirect_stderr, ExitStack
from datetime import datetime, timezone
import hashlib
import hmac
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import io
import json
from pathlib import Path
import sys
import tempfile
import threading
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import component_output_cli as cli


@contextmanager
def storage_fixture(statuses=(), version=""):
    """Loopback-only storage, recording requests without using real credentials."""
    requests = []
    responses = list(statuses)

    class Handler(BaseHTTPRequestHandler):
        def do_PUT(self):
            body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
            requests.append((self.path, dict(self.headers), body))
            status = responses.pop(0) if responses else 201
            self.send_response(status)
            if 300 <= status < 400:
                self.send_header("Location", "/must-not-follow")
            if version:
                self.send_header("x-amz-version-id", version)
            self.send_header("Content-Length", "0")
            self.end_headers()

        def log_message(self, *args):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    worker = threading.Thread(target=server.serve_forever, daemon=True)
    worker.start()
    try:
        yield f"http://127.0.0.1:{server.server_port}", requests
    finally:
        server.shutdown()
        server.server_close()
        worker.join()


class ComponentOutputCLITest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="vela-output-fixture-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.first = self.root / "engine file.bin"
        self.second = self.root / "checksums.txt"
        self.first.write_bytes(b"fixture component\x00bytes")
        self.second.write_bytes(b"fixture checksums\n")
        self.identities = [
            {"componentId": "engine", "version": "1.2.3", "platform": "linux-amd64"},
            {"componentId": "checksums", "version": "1.2.3", "platform": "any"},
        ]
        self.env = {
            "VELA_COMPONENT_REQUEST_ID": "request-fixture",
            "VELA_COMPONENT_OUTPUT_PREFIX": "trusted/requests/request-fixture/",
            "VELA_COMPONENT_OUTPUTS": json.dumps(self.identities),
            "CI_PROJECT_ID": "12", "CI_COMMIT_SHA": "a" * 40,
            "CI_PIPELINE_ID": "101", "CI_JOB_ID": "202",
            "ASTRUM_USERNAME": "fixture-user", "ASTRUM_PASSWORD": "fixture-password",
        }

    def argv(self, endpoint, backend="astrum"):
        container = ["--repository", "components"] if backend == "astrum" else ["--bucket", "components"]
        return ["--backend", backend, "--endpoint", endpoint, *container,
                "--output", "engine", "1.2.3", "linux-amd64", str(self.first),
                "--output", "checksums", "1.2.3", "any", str(self.second)]

    def args(self, endpoint="http://127.0.0.1:1", backend="astrum"):
        return cli.build_parser().parse_args(self.argv(endpoint, backend))

    def test_astrum_uploads_files_then_exact_manifest(self):
        with storage_fixture() as (endpoint, requests):
            manifest = cli.upload(self.args(endpoint), self.env)
        root = "/repository/components/trusted/requests/request-fixture/101/"
        self.assertEqual([item[0] for item in requests],
                         [root + "engine%20file.bin", root + "checksums.txt", root + "outputs.json"])
        self.assertEqual([item[2] for item in requests[:2]],
                         [self.first.read_bytes(), self.second.read_bytes()])
        auth = "Basic " + base64.b64encode(b"fixture-user:fixture-password").decode("ascii")
        for _, headers, body in requests:
            self.assertEqual(headers["Authorization"], auth)
            self.assertEqual(headers["If-None-Match"], "*")
            self.assertEqual(int(headers["Content-Length"]), len(body))
            self.assertNotIn("Transfer-Encoding", headers)
        self.assertEqual(set(manifest), {"schemaVersion", "requestId", "gitlab", "outputs"})
        self.assertEqual(manifest["schemaVersion"], "vela.component-outputs/v1")
        self.assertEqual(manifest["requestId"], "request-fixture")
        self.assertEqual(manifest["gitlab"], {"projectId": 12, "commit": "a" * 40,
                                              "pipelineId": 101, "jobId": 202})
        for index, output in enumerate(manifest["outputs"]):
            self.assertEqual(set(output), {"componentId", "version", "platform", "objectKey", "sha256", "size"})
            self.assertEqual({name: output[name] for name in cli.IDENTITY_FIELDS}, self.identities[index])
            self.assertEqual(output["sha256"], hashlib.sha256(requests[index][2]).hexdigest())
            self.assertEqual(output["size"], len(requests[index][2]))
        self.assertEqual(json.loads(requests[-1][2]), manifest)
        self.assertEqual(requests[-1][1]["Content-Type"], "application/json")
        self.assertNotIn(b"fixture-password", requests[-1][2])
        self.assertNotIn(endpoint.encode(), requests[-1][2])

    def test_bearer_and_explicit_prefix_override(self):
        env = {name: value for name, value in self.env.items() if not name.startswith("ASTRUM_")}
        env["ASTRUM_TOKEN"] = "fixture-bearer"
        args = self.args()
        args.prefix = "override"
        with storage_fixture() as (endpoint, requests):
            args.endpoint = endpoint
            cli.upload(args, env)
        self.assertEqual(requests[0][0], "/repository/components/override/101/engine%20file.bin")
        self.assertTrue(all(headers["Authorization"] == "Bearer fixture-bearer" for _, headers, _ in requests))

    def test_source_claim_validation_precedes_network(self):
        cases = [
            ("VELA_COMPONENT_REQUEST_ID", ""), ("VELA_COMPONENT_REQUEST_ID", "request\nsecret"),
            ("CI_PROJECT_ID", "0"), ("CI_PIPELINE_ID", "101/other"), ("CI_JOB_ID", "-1"),
            ("CI_PROJECT_ID", str(1 << 63)), ("CI_COMMIT_SHA", "a" * 39),
            ("CI_COMMIT_SHA", "g" * 40), ("CI_COMMIT_SHA", "a" * 41),
        ]
        for name, value in cases:
            with self.subTest(name=name, value=value), mock.patch.object(cli.urllib.request, "build_opener") as opener:
                env = {**self.env, name: value}
                with self.assertRaises(cli.UploadError):
                    cli.upload(self.args(), env)
                opener.assert_not_called()

    def test_expected_identities_are_exact_and_unique(self):
        invalid = ["", "{}", "[]", "not-json", json.dumps(self.identities[:1]),
                   json.dumps(self.identities + [self.identities[0]]),
                   json.dumps([{**self.identities[0], "url": "untrusted"}, self.identities[1]]),
                   json.dumps([{**self.identities[0], "version": "other"}, self.identities[1]]),
                   json.dumps([{**self.identities[0], "platform": 1}, self.identities[1]]),
                   '[{"componentId":"engine","componentId":"engine","version":"1.2.3","platform":"linux-amd64"}]']
        for raw in invalid:
            with self.subTest(raw=raw), mock.patch.object(cli.urllib.request, "build_opener") as opener:
                with self.assertRaises(cli.UploadError):
                    cli.upload(self.args(), {**self.env, "VELA_COMPONENT_OUTPUTS": raw})
                opener.return_value.open.assert_not_called()

    def test_unsafe_paths_are_rejected_without_network(self):
        bad_prefixes = ["/absolute", "../escape", "a/../b", "a/./b", "a//b", "a//", "a\\b",
                        "a%2fb", "a*b", "a?b", "a[b", "a]b", "a#b", "a:b", "a\x00b", "a\x7fb", " a", "a/ "]
        for value in bad_prefixes:
            with self.subTest(prefix=value), mock.patch.object(cli.urllib.request, "build_opener") as opener:
                args = self.args()
                args.prefix = value
                with self.assertRaises(cli.UploadError):
                    cli.upload(args, self.env)
                opener.return_value.open.assert_not_called()
        for value in ["http://user:password@localhost", "http://localhost/a/../b", "http://localhost/%61",
                      "http://localhost?token=secret", "http://localhost/#part", "ftp://localhost", "http://localhost:bad"]:
            with self.subTest(endpoint=value):
                with self.assertRaises(cli.UploadError):
                    cli.endpoint_url(value)
        for value in ["../repository", "a/b", "a*b", "a%20b"]:
            args = self.args()
            args.repository = value
            with self.subTest(repository=value), self.assertRaises(cli.UploadError):
                cli.upload(args, self.env)

    def test_missing_empty_directory_duplicate_and_reserved_files(self):
        empty = self.root / "empty.bin"
        empty.touch()
        reserved = self.root / "outputs.json"
        reserved.write_bytes(b"reserved")
        duplicate = self.root / "nested"
        duplicate.mkdir()
        (duplicate / self.first.name).write_bytes(b"duplicate")
        for filename in [self.root / "missing.bin", empty, self.root, reserved, duplicate / self.first.name]:
            with self.subTest(filename=filename), mock.patch.object(cli.urllib.request, "build_opener") as opener:
                args = self.args()
                args.output[1][3] = str(filename)
                with self.assertRaises(cli.UploadError):
                    cli.upload(args, self.env)
                opener.return_value.open.assert_not_called()
        args = self.args()
        args.output[1][:3] = args.output[0][:3]
        with self.assertRaisesRegex(cli.UploadError, "duplicate output identity"):
            cli.upload(args, self.env)

    def test_unsafe_filenames_are_rejected_before_open(self):
        for name in ["wild*.bin", "encoded%2e.bin", "control\x7f.bin"]:
            with self.subTest(name=name), mock.patch.object(cli.urllib.request, "build_opener") as opener:
                args = self.args()
                # Use raw names: even on Windows these must fail before filesystem access.
                args.output[1][3] = name
                with self.assertRaises(cli.UploadError):
                    cli.upload(args, self.env)
                opener.return_value.open.assert_not_called()
        with self.assertRaises(cli.UploadError):
            cli.key("back\\slash.bin", "output filename", single=True)

    def test_stream_reads_are_bounded_and_detect_short_sources(self):
        data = b"x" * (cli.CHUNK_SIZE + 3)
        source = cli.Source(("engine", "1", "any"), io.BytesIO(data), "101/file.bin",
                            len(data), hashlib.sha256(data).hexdigest())
        stream = cli.UploadStream(source)
        self.assertEqual(len(stream.read()), cli.CHUNK_SIZE)
        self.assertEqual(stream.read(), b"xxx")
        self.assertEqual(stream.read(), b"")
        stream.verify()
        source.file = io.BytesIO(b"short")
        stream = cli.UploadStream(source)
        stream.read()
        with self.assertRaises(cli.UploadError):
            stream.verify()

    def test_conflicts_and_redirects_stop_without_retry_or_manifest(self):
        for status in [409, 412, 301, 302, 303, 307, 308, 403, 500]:
            with self.subTest(status=status), storage_fixture([status]) as (endpoint, requests):
                with self.assertRaises(cli.UploadError):
                    cli.upload(self.args(endpoint), self.env)
                self.assertEqual(len(requests), 1)
        with storage_fixture([201, 412]) as (endpoint, requests):
            with self.assertRaisesRegex(cli.UploadError, "conflict"):
                cli.upload(self.args(endpoint), self.env)
            self.assertEqual(len(requests), 2)
            self.assertFalse(any(path.endswith("outputs.json") for path, _, _ in requests))
        with storage_fixture([201, 201, 412]) as (endpoint, requests):
            with self.assertRaisesRegex(cli.UploadError, "conflict"):
                cli.upload(self.args(endpoint), self.env)
            self.assertEqual(len(requests), 3)

    def test_s3_signed_requests_and_version_ids(self):
        env = {**self.env, "AWS_ACCESS_KEY_ID": "fixture-access", "AWS_SECRET_ACCESS_KEY": "fixture-secret",
               "AWS_SESSION_TOKEN": "fixture-session"}
        fixed_time = datetime(2026, 1, 2, 3, 4, 5, tzinfo=timezone.utc)
        with storage_fixture(version="version-fixture") as (endpoint, requests), mock.patch.object(cli, "datetime") as clock:
            clock.now.return_value = fixed_time
            manifest = cli.upload(self.args(endpoint, "s3"), env)
        self.assertEqual(requests[0][0], "/components/trusted/requests/request-fixture/101/engine%20file.bin")
        for path, headers, body in requests:
            lower = {name.lower(): value for name, value in headers.items()}
            digest = hashlib.sha256(body).hexdigest()
            self.assertEqual(lower["x-amz-content-sha256"], digest)
            self.assertEqual(lower["x-amz-date"], "20260102T030405Z")
            self.assertEqual(lower["x-amz-security-token"], "fixture-session")
            self.assertEqual(lower["if-none-match"], "*")
            auth = lower["authorization"]
            self.assertIn("Credential=fixture-access/20260102/us-east-1/s3/aws4_request", auth)
            signed = auth.split("SignedHeaders=", 1)[1].split(",", 1)[0]
            names = signed.split(";")
            self.assertIn("if-none-match", names)
            self.assertIn("x-amz-security-token", names)
            canonical_headers = "".join(name + ":" + " ".join(lower[name].split()) + "\n" for name in names)
            canonical_request = "\n".join(["PUT", path, "", canonical_headers, signed, digest])
            scope = "20260102/us-east-1/s3/aws4_request"
            to_sign = "\n".join(["AWS4-HMAC-SHA256", "20260102T030405Z", scope,
                                  hashlib.sha256(canonical_request.encode()).hexdigest()])
            secret = b"AWS4fixture-secret"
            for part in [b"20260102", b"us-east-1", b"s3", b"aws4_request"]:
                secret = hmac.digest(secret, part, "sha256")
            self.assertEqual(auth.split("Signature=", 1)[1], hmac.new(secret, to_sign.encode(), hashlib.sha256).hexdigest())
            self.assertNotIn("fixture-secret", auth)
        self.assertTrue(all(output["versionId"] == "version-fixture" for output in manifest["outputs"]))
        self.assertEqual(json.loads(requests[-1][2]), manifest)
        self.assertEqual(set(manifest), {"schemaVersion", "requestId", "gitlab", "outputs"})

    def test_s3_without_session_or_version_and_custom_region(self):
        env = {**self.env, "AWS_ACCESS_KEY_ID": "fixture-access", "AWS_SECRET_ACCESS_KEY": "fixture-secret",
               "CI_COMMIT_SHA": "B" * 64}
        args = self.args(backend="s3")
        args.region = "eu-west-2"
        args.prefix = ""
        with storage_fixture() as (endpoint, requests):
            args.endpoint = endpoint
            manifest = cli.upload(args, env)
        self.assertEqual(manifest["gitlab"]["commit"], "b" * 64)
        self.assertEqual(requests[0][0], "/components/101/engine%20file.bin")
        self.assertIn("/eu-west-2/s3/aws4_request", requests[0][1]["Authorization"])
        self.assertNotIn("X-Amz-Security-Token", requests[0][1])
        self.assertTrue(all("versionId" not in output for output in manifest["outputs"]))

    def test_changed_source_is_detected_before_manifest(self):
        args = self.args()
        with ExitStack() as stack:
            sources = cli.prepare_sources(args.output, cli.expected_identities(self.env["VELA_COMPONENT_OUTPUTS"]), "101/", stack)
            self.first.write_bytes(b"changed bytes")
            stream = cli.UploadStream(sources[0])
            while stream.read(3):
                pass
            with self.assertRaisesRegex(cli.UploadError, "changed during upload"):
                stream.verify()

    def test_timeout_and_backend_argument_validation(self):
        for timeout in [0, 301]:
            args = self.args()
            args.timeout = timeout
            with self.subTest(timeout=timeout), self.assertRaises(cli.UploadError):
                cli.upload(args, self.env)
        for backend, repository, bucket in [("astrum", None, None), ("astrum", "r", "b"),
                                             ("s3", None, None), ("s3", "r", "b")]:
            args = self.args(backend=backend)
            args.repository, args.bucket = repository, bucket
            with self.subTest(backend=backend), self.assertRaises(cli.UploadError):
                cli.upload(args, self.env)

    def test_errors_do_not_leak_credentials_or_response_details(self):
        for name, value in [("ASTRUM_PASSWORD", "credential-secret\ninvalid"),
                            ("ASTRUM_USERNAME", "user:credential-secret"),
                            ("ASTRUM_TOKEN", "credential-secret")]:
            env = {**self.env, name: value}
            stderr = io.StringIO()
            with mock.patch.dict(cli.os.environ, env, clear=True), redirect_stderr(stderr):
                self.assertEqual(cli.main(self.argv("http://127.0.0.1:1")), 1)
            self.assertNotIn("credential-secret", stderr.getvalue())
            self.assertNotIn("fixture-password", stderr.getvalue())
        stderr = io.StringIO()
        with mock.patch.dict(cli.os.environ, self.env, clear=True), redirect_stderr(stderr):
            self.assertEqual(cli.main(self.argv("http://user:credential-secret@localhost")), 1)
        self.assertNotIn("credential-secret", stderr.getvalue())


if __name__ == "__main__":
    unittest.main()
