"""Narrow PUT-only transport for the ubuntu-a acceptance networks. Holds no secret."""
import hashlib
from http.client import HTTPConnection, HTTPException
from http.server import BaseHTTPRequestHandler, HTTPServer
import os
import re
import socket

HOST = "vela-ci-input:8080"
PATH = re.compile(r"/vela-collab-inputs/requests/cr-[a-f0-9]{12}/[1-9][0-9]{0,18}/(outputs\.json|(?:api|web)-[0-9]{1,3}\.zip)")
HEADERS = ("Host", "Content-Type", "Content-Length", "If-None-Match",
           "X-Amz-Date", "X-Amz-Content-Sha256", "Authorization")


class Handler(BaseHTTPRequestHandler):
    timeout = 15

    def log_message(self, *args):
        pass

    def do_PUT(self):
        if not PATH.fullmatch(self.path) or self.headers.get("Transfer-Encoding") is not None:
            return self.send_error(403)
        if any(len(self.headers.get_all(key, [])) != 1 for key in HEADERS):
            return self.send_error(400)
        headers = {k: self.headers[k] for k in HEADERS}
        if (headers["Host"] != HOST or headers["If-None-Match"] != "*" or
                not headers["Authorization"].startswith("AWS4-HMAC-SHA256 Credential=" + os.environ["WRITER_ID"] + "/")):
            return self.send_error(403)
        size = headers["Content-Length"]
        if not re.fullmatch("[1-9][0-9]{0,6}", size) or int(size) > 1048576:
            return self.send_error(413)
        payload = self.rfile.read(int(size))
        if len(payload) != int(size) or hashlib.sha256(payload).hexdigest() != headers["X-Amz-Content-Sha256"]:
            return self.send_error(400)
        upstream = HTTPConnection("vela-artifact-rustfs", 9000, timeout=15)
        try:
            upstream.request("PUT", self.path, payload, headers)
            response = upstream.getresponse()
            self.send_response(response.status)
            if version := response.getheader("x-amz-version-id"):
                self.send_header("x-amz-version-id", version)
            self.send_header("Content-Length", "0")
            self.end_headers()
        except (OSError, HTTPException):
            self.send_error(502)
        finally:
            upstream.close()


if __name__ == "__main__":
    HTTPServer((socket.gethostbyname("vela-ci-input"), 8080), Handler).serve_forever()
