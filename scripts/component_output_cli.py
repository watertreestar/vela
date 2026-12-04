#!/usr/bin/env python3
"""Publish CI component files, then their v1 declaration; never call Vela.

Credentials come only from the environment. PUTs are conditional and never
retried: a failed run can leave files without a manifest, requiring operator
reconciliation rather than a blind rerun. Storage must enforce conditional PUT
(and Astrum repositories must use ALLOW_ONCE); this is not WORM storage.
"""

from __future__ import annotations

import argparse
import base64
from contextlib import ExitStack
from dataclasses import dataclass
from datetime import datetime, timezone
import hashlib
import hmac
import http.client
import io
import json
import os
from pathlib import Path
import re
import stat
import sys
from typing import BinaryIO, Mapping
import unicodedata
import urllib.error
import urllib.parse
import urllib.request


SCHEMA_VERSION = "vela.component-outputs/v1"
IDENTITY_FIELDS = ("componentId", "version", "platform")
CHUNK_SIZE = 1024 * 1024
MAX_MANIFEST_SIZE = 1024 * 1024
MAX_ID = (1 << 63) - 1


class UploadError(Exception):
    """An intentionally credential-free error suitable for CI logs."""


def has_control(value: str) -> bool:
    return any(unicodedata.category(char) == "Cc" for char in value)


def text(value: object, label: str) -> str:
    if not isinstance(value, str) or not value or value != value.strip() or has_control(value):
        raise UploadError(f"{label} must be a nonempty trimmed string without controls")
    try:
        value.encode("utf-8")
    except UnicodeEncodeError:
        raise UploadError(f"{label} must be valid Unicode") from None
    return value


def key(value: str, label: str, single: bool = False) -> str:
    text(value, label)
    if any(char in value for char in "\\%:*?[]#") or any(part in ("", ".", "..") for part in value.split("/")):
        raise UploadError(f"{label} must be an exact relative storage path")
    if single and "/" in value:
        raise UploadError(f"{label} must be a single exact name")
    return value


def prefix(value: str) -> str:
    if not value:
        return ""
    return key(value.removesuffix("/"), "output prefix") + "/"


def endpoint_url(value: str) -> str:
    text(value, "endpoint")
    if any(char in value for char in "\\%?#") or any(char.isspace() for char in value):
        raise UploadError("endpoint must be an HTTP(S) URL without credentials, query, or fragment")
    try:
        parsed = urllib.parse.urlsplit(value)
        valid = (parsed.scheme in ("http", "https") and parsed.hostname
                 and parsed.username is None and parsed.password is None)
        parsed.port  # Reject malformed ports before any request.
    except ValueError:
        valid = False
    if not valid:
        raise UploadError("endpoint must be an HTTP(S) URL without credentials, query, or fragment")
    if parsed.path not in ("", "/"):
        key(parsed.path.removeprefix("/").removesuffix("/"), "endpoint path")
    return value.removesuffix("/")


def positive_id(env: Mapping[str, str], name: str) -> int:
    raw = env.get(name, "")
    if not re.fullmatch(r"[1-9][0-9]{0,18}", raw) or int(raw) > MAX_ID:
        raise UploadError(f"{name} must be a positive 64-bit integer")
    return int(raw)


def unique_object(pairs: list[tuple[str, object]]) -> dict[str, object]:
    result: dict[str, object] = {}
    for name, value in pairs:
        if name in result:
            raise UploadError("VELA_COMPONENT_OUTPUTS contains a duplicate JSON field")
        result[name] = value
    return result


def expected_identities(raw: str) -> set[tuple[str, str, str]]:
    try:
        encoded_size = len(raw.encode("utf-8"))
    except UnicodeEncodeError:
        raise UploadError("VELA_COMPONENT_OUTPUTS must be valid Unicode") from None
    if encoded_size > MAX_MANIFEST_SIZE:
        raise UploadError("VELA_COMPONENT_OUTPUTS is too large")
    try:
        expected = json.loads(raw, object_pairs_hook=unique_object)
    except (ValueError, RecursionError):
        raise UploadError("VELA_COMPONENT_OUTPUTS must be an array of exact output identities") from None
    if not isinstance(expected, list) or not 1 <= len(expected) <= 100:
        raise UploadError("VELA_COMPONENT_OUTPUTS must contain 1 to 100 output identities")
    result = set()
    for entry in expected:
        if not isinstance(entry, dict) or set(entry) != set(IDENTITY_FIELDS):
            raise UploadError("each expected output must contain only componentId, version, and platform")
        identity = tuple(text(entry[name], "expected identity") for name in IDENTITY_FIELDS)
        if identity in result:
            raise UploadError("VELA_COMPONENT_OUTPUTS contains a duplicate identity")
        result.add(identity)
    return result


@dataclass
class Source:
    identity: tuple[str, str, str]
    file: BinaryIO
    object_key: str
    size: int
    sha256: str


def prepare_sources(outputs: list[list[str]], expected: set[tuple[str, str, str]],
                    root: str, stack: ExitStack) -> list[Source]:
    if not 1 <= len(outputs) <= 100:
        raise UploadError("provide 1 to 100 --output values")
    identities = set()
    names = set()
    planned = []
    for component, version, platform, filename in outputs:
        identity = tuple(text(value, "output identity") for value in (component, version, platform))
        if identity in identities:
            raise UploadError("duplicate output identity")
        identities.add(identity)
        path = Path(filename)
        name = key(path.name, "output filename", single=True)
        if name == "outputs.json" or name in names:
            raise UploadError("duplicate or reserved output filename")
        names.add(name)
        planned.append((identity, path, key(root + name, "output key")))
    if identities != expected:
        raise UploadError("--output identities must exactly match VELA_COMPONENT_OUTPUTS")
    sources = []
    for identity, path, object_key in planned:
        try:
            # Nonblocking open avoids hanging on a FIFO; fstat rejects all non-files.
            fd = os.open(path, os.O_RDONLY | getattr(os, "O_BINARY", 0) | getattr(os, "O_NONBLOCK", 0))
            handle = stack.enter_context(os.fdopen(fd, "rb"))
            info = os.fstat(handle.fileno())
            if not stat.S_ISREG(info.st_mode) or not 0 < info.st_size <= MAX_ID:
                raise UploadError("every output source must be a nonempty regular file")
            digest = hashlib.sha256()
            size = 0
            while chunk := handle.read(CHUNK_SIZE):
                digest.update(chunk)
                size += len(chunk)
            if size != info.st_size:
                raise UploadError("an output source changed while hashing")
            handle.seek(0)
        except OSError:
            raise UploadError("an output source could not be opened or read") from None
        sources.append(Source(identity, handle, object_key, size, digest.hexdigest()))
    return sources


class UploadStream:
    """Bound the request body to the previously hashed size and verify sent bytes."""

    def __init__(self, source: Source):
        self.source = source
        self.remaining = source.size
        self.digest = hashlib.sha256()

    def read(self, size: int = -1) -> bytes:
        count = min(self.remaining, CHUNK_SIZE, size if size >= 0 else CHUNK_SIZE)
        data = self.source.file.read(count) if count else b""
        self.remaining -= len(data)
        self.digest.update(data)
        return data

    def verify(self) -> None:
        if (self.remaining or self.digest.hexdigest() != self.source.sha256
                or self.source.file.read(1)):
            raise UploadError("an output source changed during upload; manifest was not published")


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def credential(env: Mapping[str, str], name: str, ascii_only: bool = True) -> str:
    value = env.get(name, "")
    text(value, name)
    if ascii_only and not value.isascii():
        raise UploadError(f"{name} must contain only ASCII characters")
    return value


def auth_headers(backend: str, env: Mapping[str, str]) -> dict[str, str]:
    if backend == "s3":
        credential(env, "AWS_ACCESS_KEY_ID")
        credential(env, "AWS_SECRET_ACCESS_KEY")
        if env.get("AWS_SESSION_TOKEN"):
            credential(env, "AWS_SESSION_TOKEN")
        return {}
    token = env.get("ASTRUM_TOKEN", "")
    if token and (env.get("ASTRUM_USERNAME") or env.get("ASTRUM_PASSWORD")):
        raise UploadError("choose Astrum Bearer or Basic credentials, not both")
    if token:
        return {"Authorization": "Bearer " + credential(env, "ASTRUM_TOKEN")}
    username = credential(env, "ASTRUM_USERNAME", ascii_only=False)
    password = credential(env, "ASTRUM_PASSWORD", ascii_only=False)
    if ":" in username:
        raise UploadError("ASTRUM_USERNAME must not contain a colon")
    encoded = base64.b64encode(f"{username}:{password}".encode("utf-8")).decode("ascii")
    return {"Authorization": "Basic " + encoded}


def sign_s3(url: str, headers: dict[str, str], digest: str, region: str,
            env: Mapping[str, str], now: datetime | None = None) -> None:
    moment = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    timestamp = moment.strftime("%Y%m%dT%H%M%SZ")
    day = moment.strftime("%Y%m%d")
    parsed = urllib.parse.urlsplit(url)
    headers["Host"] = parsed.netloc
    headers["X-Amz-Date"] = timestamp
    headers["X-Amz-Content-Sha256"] = digest
    if env.get("AWS_SESSION_TOKEN"):
        headers["X-Amz-Security-Token"] = env["AWS_SESSION_TOKEN"]
    canonical = {name.lower(): " ".join(value.split()) for name, value in headers.items()}
    signed = ";".join(sorted(canonical))
    canonical_headers = "".join(f"{name}:{canonical[name]}\n" for name in sorted(canonical))
    request = f"PUT\n{parsed.path}\n\n{canonical_headers}\n{signed}\n{digest}"
    scope = f"{day}/{region}/s3/aws4_request"
    to_sign = f"AWS4-HMAC-SHA256\n{timestamp}\n{scope}\n{hashlib.sha256(request.encode('utf-8')).hexdigest()}"
    signing_key = ("AWS4" + env["AWS_SECRET_ACCESS_KEY"]).encode("ascii")
    for part in (day, region, "s3", "aws4_request"):
        signing_key = hmac.new(signing_key, part.encode("ascii"), hashlib.sha256).digest()
    signature = hmac.new(signing_key, to_sign.encode("ascii"), hashlib.sha256).hexdigest()
    headers["Authorization"] = (f"AWS4-HMAC-SHA256 Credential={env['AWS_ACCESS_KEY_ID']}/{scope}, "
                                f"SignedHeaders={signed}, Signature={signature}")


def put(opener, url: str, body, size: int, digest: str, content_type: str,
        args: argparse.Namespace, env: Mapping[str, str], auth: dict[str, str]) -> str:
    headers = {"Content-Type": content_type, "Content-Length": str(size),
               "If-None-Match": "*", **auth}
    if args.backend == "s3":
        sign_s3(url, headers, digest, args.region, env)
    request = urllib.request.Request(url, data=body, headers=headers, method="PUT")
    try:
        with opener.open(request, timeout=args.timeout) as response:
            if response.status not in (200, 201, 204):
                raise UploadError("storage returned an unexpected upload status")
            version = response.headers.get("x-amz-version-id", "") if args.backend == "s3" else ""
            if version:
                text(version, "storage version ID")
            return version
    except urllib.error.HTTPError as error:
        code = error.code
        error.close()
        if code in (409, 412):
            raise UploadError("storage object conflict; refusing to overwrite or retry") from None
        if 300 <= code < 400:
            raise UploadError("storage redirect refused; credentials were not forwarded") from None
        raise UploadError(f"storage upload failed (HTTP {code}); no retry was attempted") from None
    except (OSError, ValueError, urllib.error.URLError, http.client.HTTPException):
        raise UploadError("storage upload failed; no retry was attempted") from None


def manifest_bytes(manifest: dict) -> bytes:
    payload = (json.dumps(manifest, ensure_ascii=True, separators=(",", ":")) + "\n").encode("utf-8")
    if len(payload) > MAX_MANIFEST_SIZE:
        raise UploadError("output manifest exceeds the 1 MiB limit")
    return payload


def upload(args: argparse.Namespace, env: Mapping[str, str]) -> dict:
    endpoint = endpoint_url(args.endpoint)
    if args.backend == "astrum":
        if not args.repository or args.bucket:
            raise UploadError("Astrum requires --repository and does not accept --bucket")
        container = "repository/" + key(args.repository, "repository", single=True)
    else:
        if not args.bucket or args.repository:
            raise UploadError("S3 requires --bucket and does not accept --repository")
        container = key(args.bucket, "bucket", single=True)
    if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", args.region):
        raise UploadError("region must be a lowercase AWS region name")
    if not 1 <= args.timeout <= 300:
        raise UploadError("timeout must be between 1 and 300 seconds")
    request_id = text(env.get("VELA_COMPONENT_REQUEST_ID", ""), "VELA_COMPONENT_REQUEST_ID")
    claim = {"projectId": positive_id(env, "CI_PROJECT_ID"),
             "commit": env.get("CI_COMMIT_SHA", ""),
             "pipelineId": positive_id(env, "CI_PIPELINE_ID"),
             "jobId": positive_id(env, "CI_JOB_ID")}
    if not re.fullmatch(r"(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})", claim["commit"]):
        raise UploadError("CI_COMMIT_SHA must be a full 40- or 64-character hex commit")
    claim["commit"] = claim["commit"].lower()
    expected = expected_identities(env.get("VELA_COMPONENT_OUTPUTS", ""))
    root = prefix(args.prefix if args.prefix is not None else env.get("VELA_COMPONENT_OUTPUT_PREFIX", ""))
    root += str(claim["pipelineId"]) + "/"
    auth = auth_headers(args.backend, env)
    # Ignore ambient proxies, which can route CI credentials outside the endpoint.
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def object_url(object_key: str) -> str:
        return endpoint + "/" + urllib.parse.quote(container + "/" + object_key, safe="/-._~")

    with ExitStack() as stack:
        sources = prepare_sources(args.output, expected, root, stack)
        outputs = [dict(zip(IDENTITY_FIELDS, source.identity), objectKey=source.object_key,
                        sha256=source.sha256, size=source.size) for source in sources]
        manifest = {"schemaVersion": SCHEMA_VERSION, "requestId": request_id,
                    "gitlab": claim, "outputs": outputs}
        manifest_bytes(manifest)  # Reject oversized declarations before publishing files.
        for source, output in zip(sources, outputs):
            stream = UploadStream(source)
            version = put(opener, object_url(source.object_key), stream, source.size,
                          source.sha256, "application/octet-stream", args, env, auth)
            stream.verify()
            if version:
                output["versionId"] = version
        payload = manifest_bytes(manifest)
        put(opener, object_url(root + "outputs.json"), io.BytesIO(payload), len(payload),
            hashlib.sha256(payload).hexdigest(), "application/json", args, env, auth)
        return manifest


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--backend", choices=("astrum", "s3"), required=True)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--repository", help="Astrum repository name")
    parser.add_argument("--bucket", help="S3 bucket name (path-style addressing)")
    parser.add_argument("--prefix", help="defaults to VELA_COMPONENT_OUTPUT_PREFIX")
    parser.add_argument("--region", default="us-east-1", help="S3 signing region (default: us-east-1)")
    parser.add_argument("--timeout", type=int, default=60, help="socket timeout in seconds, 1-300 (default: 60)")
    parser.add_argument("--output", nargs=4, action="append", required=True,
                        metavar=("COMPONENT", "VERSION", "PLATFORM", "FILE"))
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        manifest = upload(args, os.environ)
    except (UploadError, OSError) as error:
        # Never include transport exception text, URLs, file paths, or response bodies.
        message = str(error) if isinstance(error, UploadError) else "an output source could not be read"
        print(f"component output upload failed: {message}", file=sys.stderr)
        return 1
    print(f"Uploaded {len(manifest['outputs'])} component outputs and outputs.json.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
