"""Contract checks for the isolated ubuntu-a component upload path."""
import hashlib
import http.client
import json
from pathlib import Path
import sys
import threading
import unittest
from unittest import mock
from zipfile import ZipFile

sys.path.insert(0, str(Path(__file__).resolve().parent))
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "infra/ci/ubuntu-a"))
import acceptance
import relay


class AcceptanceTest(unittest.TestCase):
    def test_requested_outputs_only(self):
        env = dict(CI_PROJECT_ID="1", CI_COMMIT_BRANCH="vela-mvp-acceptance",
                   CI_COMMIT_REF_PROTECTED="true", CI_COMMIT_SHA="b" * 40,
                   VELA_COMPONENT_REQUEST_ID="cr-123456789abc",
                   VELA_COMPONENT_OUTPUT_PREFIX="requests/cr-123456789abc/",
                   VELA_COMPONENT_OUTPUTS=json.dumps([
                       dict(componentId=name, platform="linux/amd64", version="1.2.3")
                       for name in ("web", "api")]))
        def check(args):
            outputs = acceptance.cli.build_parser().parse_args(args).output
            self.assertEqual([x[0] for x in outputs], ["api", "web"])
            for name, version, platform, file in outputs:
                with ZipFile(file) as archive:
                    item = json.loads(archive.read("acceptance.json"))
                    self.assertEqual(item["component"], name)
                    self.assertEqual(item["version"], version)
                    self.assertEqual(item["platform"], platform)
                    self.assertEqual(item["commit"], env["CI_COMMIT_SHA"])
            return 0

        with mock.patch.object(acceptance.cli, "main", side_effect=check) as upload:
            self.assertEqual(acceptance.main(env), 0)
            for key in ("CI_PROJECT_ID", "CI_COMMIT_REF_PROTECTED", "CI_COMMIT_BRANCH",
                        "VELA_COMPONENT_OUTPUT_PREFIX", "VELA_COMPONENT_REQUEST_ID"):
                with self.assertRaises(ValueError):
                    acceptance.main({**env, key: "different"})
            upload.assert_called_once()

    @mock.patch.dict(relay.os.environ, {"WRITER_ID": "example"})
    @mock.patch.object(relay, "HTTPConnection")
    def test_only_signed_conditional_component_puts_are_forwarded(self, upstream):
        server = relay.HTTPServer(("127.0.0.1", 0), relay.Handler)
        self.addCleanup(server.server_close)
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        self.addCleanup(server.shutdown)
        upstream.return_value.getresponse.return_value.status = 200
        upstream.return_value.getresponse.return_value.getheader.return_value = None
        location = "/vela-collab-inputs/requests/cr-123456789abc/40/api-0.zip"
        headers = {"Host": relay.HOST, "If-None-Match": "*", "Content-Type": "application/octet-stream"}
        acceptance.cli.sign_s3("http://" + relay.HOST + location, headers, hashlib.sha256(b"sample").hexdigest(),
                               "us-east-1", {"AWS_ACCESS_KEY_ID": "example", "AWS_SECRET_ACCESS_KEY": "test"})
        def send(path, extra, body=None):
            client = http.client.HTTPConnection(*server.server_address, timeout=2)
            try:
                client.request("PUT", path, body, {**headers, "Content-Length": "6", **extra})
                response = client.getresponse()
                response.read()
                return response.status
            finally:
                client.close()

        for path in (location.replace("inputs", "artifacts"), location + "?extra", "/other"):
            self.assertEqual(send(path, {}), 403)
        for key in ("Host", "Authorization", "If-None-Match"):
            self.assertEqual(send(location, {key: "different"}), 403)
        self.assertEqual(send(location, {"Content-Length": "1048577"}), 413)
        self.assertEqual(send(location, {"X-Amz-Content-Sha256": "0"*64}, b"sample"), 400)
        upstream.assert_not_called()
        self.assertEqual(send(location, {}, b"sample"), 200)
        upstream.assert_called_once_with("vela-artifact-rustfs", 9000, timeout=15)
        self.assertEqual(upstream.return_value.request.call_args.args[:3], ("PUT", location, b"sample"))
