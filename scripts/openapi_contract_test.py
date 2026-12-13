"""Contract drift test between Conductor Go HTTP routes and docs/openapi.yaml.

Uses only the Python 3 standard library so it runs in every CI and local
environment without third-party YAML packages.
"""

from __future__ import annotations

import pathlib
import re
import unittest

REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent
API_DIR = REPO_ROOT / "conductor" / "internal" / "api"
OPENAPI_PATH = REPO_ROOT / "docs" / "openapi.yaml"

HTTP_METHODS = frozenset({"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"})
GO_ROUTE_RE = re.compile(r'mux\.HandleFunc\("([A-Z]+)\s+([^"]+)"')
LOCAL_REF_RE = re.compile(r"""\$ref\s*:\s*['"]?(#/components/([A-Za-z0-9_]+)/([A-Za-z0-9_.-]+))['"]?""")
OPERATION_ID_RE = re.compile(r"^      operationId:\s*([A-Za-z0-9_.-]+)\s*$")


def extract_go_routes(api_dir: pathlib.Path) -> tuple[set[tuple[str, str]], list[str]]:
    """Scan non-test Go files in api_dir for mux.HandleFunc("<METHOD> <PATH>", ...)."""
    routes: set[tuple[str, str]] = set()
    duplicates: list[str] = []
    for go_file in sorted(api_dir.glob("*.go")):
        if go_file.name.endswith("_test.go"):
            continue
        text = go_file.read_text(encoding="utf-8")
        for match in GO_ROUTE_RE.finditer(text):
            method, path = match.group(1).upper(), match.group(2)
            key = (method, path)
            if key in routes:
                duplicates.append(f"{method} {path} ({go_file.name})")
            routes.add(key)
    return routes, duplicates


def parse_openapi_contract(openapi_path: pathlib.Path) -> dict[str, object]:
    """Parse paths, operations, components, refs, and structural hygiene from OpenAPI YAML."""
    raw_bytes = openapi_path.read_bytes()
    has_crlf = b"\r\n" in raw_bytes
    text = raw_bytes.decode("utf-8")
    lines = text.splitlines()

    tab_lines: list[int] = []
    odd_indent_lines: list[tuple[int, str]] = []
    duplicate_paths: list[str] = []
    duplicate_operations: list[str] = []
    duplicate_operation_ids: list[str] = []
    duplicate_components: list[str] = []

    routes: set[tuple[str, str]] = set()
    seen_paths: set[str] = set()
    seen_operation_ids: set[str] = set()
    component_targets: dict[str, set[str]] = {}
    local_refs: list[tuple[int, str, str, str]] = []

    top_section: str | None = None
    current_path: str | None = None
    current_component_section: str | None = None
    block_scalar_indent: int | None = None

    for lineno, line in enumerate(lines, start=1):
        if "\t" in line:
            tab_lines.append(lineno)

        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue

        indent = len(line) - len(line.lstrip(" "))

        if block_scalar_indent is not None:
            if indent > block_scalar_indent:
                continue
            block_scalar_indent = None

        if indent % 2 != 0:
            odd_indent_lines.append((lineno, line))

        # Collect local $ref targets outside block scalars.
        for ref_match in LOCAL_REF_RE.finditer(line):
            local_refs.append((lineno, ref_match.group(1), ref_match.group(2), ref_match.group(3)))

        if indent == 0:
            section_match = re.match(r"^([A-Za-z0-9_-]+):", line)
            top_section = section_match.group(1) if section_match else None
            current_path = None
            current_component_section = None
        elif top_section == "paths":
            if indent == 2:
                path_match = re.match(r"^  (/[^:]+):\s*(?:#.*)?$", line)
                if path_match:
                    path_key = path_match.group(1).strip().strip("'\"")
                    if path_key in seen_paths:
                        duplicate_paths.append(f"{path_key} (line {lineno})")
                    seen_paths.add(path_key)
                    current_path = path_key
                else:
                    current_path = None
            elif indent == 4 and current_path is not None:
                method_match = re.match(r"^    ([a-z]+):\s*(?:#.*)?$", line)
                if method_match:
                    method = method_match.group(1).upper()
                    if method in HTTP_METHODS:
                        route = (method, current_path)
                        if route in routes:
                            duplicate_operations.append(f"{method} {current_path} (line {lineno})")
                        routes.add(route)
            elif indent == 6 and current_path is not None:
                op_match = OPERATION_ID_RE.match(line)
                if op_match:
                    op_id = op_match.group(1)
                    if op_id in seen_operation_ids:
                        duplicate_operation_ids.append(f"{op_id} (line {lineno})")
                    seen_operation_ids.add(op_id)
        elif top_section == "components":
            if indent == 2:
                comp_match = re.match(r"^  ([A-Za-z0-9_]+):\s*(?:#.*)?$", line)
                current_component_section = comp_match.group(1) if comp_match else None
                if current_component_section is not None:
                    component_targets.setdefault(current_component_section, set())
            elif indent == 4 and current_component_section is not None:
                item_match = re.match(r"^    ([A-Za-z0-9_.-]+):\s*(?:#.*)?$", line)
                if item_match:
                    item_name = item_match.group(1)
                    bucket = component_targets[current_component_section]
                    if item_name in bucket:
                        duplicate_components.append(
                            f"#/components/{current_component_section}/{item_name} (line {lineno})"
                        )
                    bucket.add(item_name)

        # Detect start of YAML block scalar (`|`, `>`, `|-`, `>-`, etc.).
        if re.search(r":\s*[|>][+-]?\s*(?:#.*)?$", line):
            block_scalar_indent = indent

    broken_refs: list[str] = []
    for lineno, full_ref, section, name in local_refs:
        if name not in component_targets.get(section, set()):
            broken_refs.append(f"{full_ref} (line {lineno})")

    return {
        "has_crlf": has_crlf,
        "tab_lines": tab_lines,
        "odd_indent_lines": odd_indent_lines,
        "duplicate_paths": duplicate_paths,
        "duplicate_operations": duplicate_operations,
        "duplicate_operation_ids": duplicate_operation_ids,
        "duplicate_components": duplicate_components,
        "broken_refs": broken_refs,
        "routes": routes,
        "component_targets": component_targets,
    }


class OpenAPIContractTest(unittest.TestCase):
    def test_openapi_matches_conductor_routes_exactly(self) -> None:
        go_routes, go_duplicates = extract_go_routes(API_DIR)
        self.assertEqual(go_duplicates, [], f"Duplicate Go route registrations: {go_duplicates}")
        self.assertGreater(len(go_routes), 0, "Expected Conductor Go routes to be discovered")

        parsed = parse_openapi_contract(OPENAPI_PATH)
        openapi_routes: set[tuple[str, str]] = parsed["routes"]  # type: ignore[assignment]

        missing = sorted(go_routes - openapi_routes)
        extra = sorted(openapi_routes - go_routes)

        self.assertEqual(
            missing,
            [],
            "Routes registered in conductor/internal/api/*.go but missing from docs/openapi.yaml:\n"
            + "\n".join(f"  - {m} {p}" for m, p in missing),
        )
        self.assertEqual(
            extra,
            [],
            "Ghost routes present in docs/openapi.yaml but not registered in conductor/internal/api/*.go:\n"
            + "\n".join(f"  - {m} {p}" for m, p in extra),
        )
        self.assertEqual(len(openapi_routes), len(go_routes))

    def test_openapi_yaml_hygiene_and_local_refs(self) -> None:
        parsed = parse_openapi_contract(OPENAPI_PATH)
        self.assertFalse(parsed["has_crlf"], "docs/openapi.yaml must use LF line endings only")
        self.assertEqual(parsed["tab_lines"], [], f"Tab characters found on lines: {parsed['tab_lines']}")
        self.assertEqual(
            parsed["odd_indent_lines"],
            [],
            f"Unexpected odd indentation in docs/openapi.yaml: {parsed['odd_indent_lines'][:10]}",
        )
        self.assertEqual(
            parsed["duplicate_paths"],
            [],
            f"Duplicate OpenAPI path entries: {parsed['duplicate_paths']}",
        )
        self.assertEqual(
            parsed["duplicate_operations"],
            [],
            f"Duplicate OpenAPI (method, path) entries: {parsed['duplicate_operations']}",
        )
        self.assertEqual(
            parsed["duplicate_operation_ids"],
            [],
            f"Duplicate OpenAPI operationId values: {parsed['duplicate_operation_ids']}",
        )
        self.assertEqual(
            parsed["duplicate_components"],
            [],
            f"Duplicate OpenAPI component definitions: {parsed['duplicate_components']}",
        )
        self.assertEqual(
            parsed["broken_refs"],
            [],
            f"Broken local $ref targets in docs/openapi.yaml: {parsed['broken_refs']}",
        )


if __name__ == "__main__":
    unittest.main()
