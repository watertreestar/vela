#!/usr/bin/env python3
"""Static UI consistency, single-library, and progressive-layout gate for Vela Studio."""

from __future__ import annotations

import argparse
import json
import re
import sys
from dataclasses import asdict, dataclass
from pathlib import Path

FORBIDDEN_UI_PACKAGES = (
    "lucide-react",
    "framer-motion",
    "@radix-ui/",
    "@mui/",
    "@chakra-ui/",
    "bootstrap",
    "tailwindcss",
)

RAW_CONTROL_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("raw <button>", re.compile(r"<button(?:\s|>)")),
    ("raw <textarea>", re.compile(r"<textarea(?:\s|>)")),
    ("raw <select>", re.compile(r"<select(?:\s|>)")),
    ("raw <table>", re.compile(r"<table(?:\s|>)")),
)

RAW_NON_FILE_INPUT_RE = re.compile(r"<input\b(?![^>]*type\s*=\s*['\"]file['\"])[^>]*>")
DIVIDER_RE = re.compile(r"<(?:Divider|hr)(?:\s|>|/)")
INFO_ALERT_RE = re.compile(r"<Alert\b[^>]*type\s*=\s*['\"]info['\"]")
ERROR_ALERT_RE = re.compile(r"<Alert\b[^>]*type\s*=\s*['\"]error['\"]")
DIRECTIONAL_BORDER_RE = re.compile(r"\bborder-(?:top|bottom|left|right)\s*:\s*[^;0][^;]*;")
SPLIT_PANE_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("split-pane 210px/1fr", re.compile(r"grid-template-columns\s*:\s*210px\s+minmax\(\s*0\s*,\s*1fr\s*\)")),
    ("split-pane 220-280px/1fr", re.compile(r"grid-template-columns\s*:\s*minmax\(\s*220px\s*,\s*280px\s*\)\s+minmax\(\s*0\s*,\s*1fr\s*\)")),
    ("split-pane 0.7fr/1.3fr", re.compile(r"grid-template-columns\s*:\s*minmax\(\s*220px\s*,\s*0\.7fr\s*\)\s+minmax\(\s*480px\s*,\s*1\.3fr\s*\)")),
    ("split-pane 270px/1fr", re.compile(r"grid-template-columns\s*:\s*270px\s+minmax\(\s*0\s*,\s*1fr\s*\)")),
)

MAX_DIRECTIONAL_BORDERS = 22
MAX_INFO_ALERTS = 6
HEX_COLOR_RE = re.compile(r"#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})\b")
RGB_COLOR_RE = re.compile(r"\brgba?\s*\(")
RAW_FONT_FAMILY_RE = re.compile(r"\bfont-family\s*:(?!\s*var\(--vela-font-)(?!\s*inherit\b)[^;\}]+")
RAW_PX_FONT_SIZE_RE = re.compile(r"\bfont-size\s*:\s*\d+(?:\.\d+)?px\b")
FONT_WEIGHT_650_RE = re.compile(r"\bfont-weight\s*:\s*650\b")
TS_TOKEN_ENTRY_RE = re.compile(r"""["'](--vela-[a-z0-9-]+)["']\s*:\s*(?:"([^"]+)"|'([^']+)')""")
CSS_TOKEN_ENTRY_RE = re.compile(r"^\s*(--vela-[a-z0-9-]+)\s*:\s*([^;]+);", re.MULTILINE)


@dataclass
class CheckItem:
    id: str
    passed: bool
    detail: str
    violations: list[str]


def is_forbidden_pkg(name: str) -> bool:
    for item in FORBIDDEN_UI_PACKAGES:
        if item.endswith("/"):
            if name.startswith(item):
                return True
        elif name == item:
            return True
    return False


def check_studio_ui(root: Path) -> dict:
    studio_dir = root / "studio"
    src_dir = studio_dir / "src"
    pkg_file = studio_dir / "package.json"

    checks: list[CheckItem] = []

    # 1. Single UI library check (package.json + imports)
    lib_violations: list[str] = []
    if pkg_file.exists():
        pkg = json.loads(pkg_file.read_text(encoding="utf-8"))
        for section in ("dependencies", "devDependencies"):
            for dep in sorted((pkg.get(section) or {}).keys()):
                if is_forbidden_pkg(dep):
                    lib_violations.append(f"studio/package.json:{section}:{dep}")
    import_re = re.compile(r"""from\s+['"]([^'"]+)['"]""")
    if src_dir.exists():
        for path in sorted(src_dir.rglob("*.ts*")):
            if ".test." in path.name:
                continue
            text = path.read_text(encoding="utf-8")
            for match in import_re.finditer(text):
                mod = match.group(1)
                if is_forbidden_pkg(mod):
                    rel = path.relative_to(root).as_posix()
                    lib_violations.append(f"{rel} imports {mod}")
    checks.append(CheckItem(
        id="ui.single-library",
        passed=len(lib_violations) == 0,
        detail="Ant Design 5 + @ant-design/icons only" if not lib_violations else f"{len(lib_violations)} forbidden UI/icon/motion dependency or import(s)",
        violations=lib_violations,
    ))

    # 2. Raw HTML interactive control escape check
    raw_violations: list[str] = []
    divider_violations: list[str] = []
    info_alerts: list[str] = []
    error_alerts: list[str] = []
    if src_dir.exists():
        for path in sorted(src_dir.rglob("*.tsx")):
            if ".test." in path.name:
                continue
            rel = path.relative_to(root).as_posix()
            text = path.read_text(encoding="utf-8")
            for label, rx in RAW_CONTROL_PATTERNS:
                hits = rx.findall(text)
                if hits:
                    raw_violations.append(f"{rel}: {label} ({len(hits)})")
            non_file_inputs = RAW_NON_FILE_INPUT_RE.findall(text)
            if non_file_inputs:
                raw_violations.append(f"{rel}: raw <input> ({len(non_file_inputs)})")
            div_hits = DIVIDER_RE.findall(text)
            if div_hits:
                divider_violations.append(f"{rel}: <Divider>/<hr> ({len(div_hits)})")
            for _ in INFO_ALERT_RE.findall(text):
                info_alerts.append(rel)
            err_hits = ERROR_ALERT_RE.findall(text)
            if err_hits:
                error_alerts.append(f"{rel}: <Alert type=\"error\"> ({len(err_hits)})")

    checks.append(CheckItem(
        id="ui.no-raw-html-controls",
        passed=len(raw_violations) == 0,
        detail="0 raw HTML buttons/inputs/selects/tables" if not raw_violations else f"{len(raw_violations)} file(s) with raw HTML controls",
        violations=raw_violations,
    ))

    # 3. Split-pane list+editor & directional border budget check
    split_violations: list[str] = []
    directional_border_total = 0
    if src_dir.exists():
        for path in sorted(src_dir.rglob("*.css")):
            rel = path.relative_to(root).as_posix()
            text = path.read_text(encoding="utf-8")
            for label, rx in SPLIT_PANE_PATTERNS:
                if rx.search(text):
                    split_violations.append(f"{rel}: {label}")
            directional_border_total += len(DIRECTIONAL_BORDER_RE.findall(text))

    checks.append(CheckItem(
        id="ui.no-split-pane-list-editor",
        passed=len(split_violations) == 0,
        detail="0 list+editor split-pane CSS grids" if not split_violations else f"{len(split_violations)} split-pane grid(s) found",
        violations=split_violations,
    ))

    border_violations = list(divider_violations)
    if directional_border_total > MAX_DIRECTIONAL_BORDERS:
        border_violations.append(f"directional CSS borders={directional_border_total} exceeds budget={MAX_DIRECTIONAL_BORDERS}")
    checks.append(CheckItem(
        id="ui.low-divider-budget",
        passed=len(border_violations) == 0,
        detail=f"dividers=0, directionalBorders={directional_border_total}/{MAX_DIRECTIONAL_BORDERS}",
        violations=border_violations,
    ))

    checks.append(CheckItem(
        id="ui.low-info-prose-budget",
        passed=len(info_alerts) <= MAX_INFO_ALERTS,
        detail=f"infoAlerts={len(info_alerts)}/{MAX_INFO_ALERTS}",
        violations=[] if len(info_alerts) <= MAX_INFO_ALERTS else [f"info alerts={len(info_alerts)} exceeds budget={MAX_INFO_ALERTS}: {', '.join(sorted(set(info_alerts)))}"],
    ))

    checks.append(CheckItem(
        id="ui.no-loud-error-alerts",
        passed=len(error_alerts) == 0,
        detail="0 loud <Alert type=\"error\"> banners (use low-weight InlineNotice)" if not error_alerts else f"{len(error_alerts)} file(s) with loud error Alert banners",
        violations=error_alerts,
    ))

    # 4. Semantic tokens only (zero hardcoded hex/rgb outside studio/src/theme/)
    raw_color_violations: list[str] = []
    if src_dir.exists():
        theme_dir = src_dir / "theme"
        for ext in ("*.css", "*.ts", "*.tsx"):
            for path in sorted(src_dir.rglob(ext)):
                if ".test." in path.name:
                    continue
                if theme_dir in path.parents:
                    continue
                rel = path.relative_to(root).as_posix()
                text = path.read_text(encoding="utf-8")
                hex_hits = HEX_COLOR_RE.findall(text)
                rgb_hits = RGB_COLOR_RE.findall(text)
                if hex_hits or rgb_hits:
                    raw_color_violations.append(f"{rel}: hex={len(hex_hits)}, rgb={len(rgb_hits)}")
    checks.append(CheckItem(
        id="ui.semantic-tokens-only",
        passed=len(raw_color_violations) == 0,
        detail="0 hardcoded hex/rgb color literals outside studio/src/theme/" if not raw_color_violations else f"{len(raw_color_violations)} file(s) with raw color literals",
        violations=raw_color_violations,
    ))

    # 5. Semantic token SSOT parity (tokens.ts <-> tokens.css)
    sync_violations: list[str] = []
    ts_tokens_path = src_dir / "theme" / "tokens.ts"
    css_tokens_path = src_dir / "theme" / "tokens.css"
    ts_tokens: dict[str, str] = {}
    css_tokens: dict[str, str] = {}
    if not ts_tokens_path.exists():
        sync_violations.append("missing studio/src/theme/tokens.ts")
    else:
        for match in TS_TOKEN_ENTRY_RE.finditer(ts_tokens_path.read_text(encoding="utf-8")):
            ts_tokens[match.group(1)] = (match.group(2) if match.group(2) is not None else match.group(3)).strip()
    if not css_tokens_path.exists():
        sync_violations.append("missing studio/src/theme/tokens.css")
    else:
        for match in CSS_TOKEN_ENTRY_RE.finditer(css_tokens_path.read_text(encoding="utf-8")):
            val = match.group(2).strip()
            if val.startswith("var("):
                continue
            css_tokens[match.group(1)] = val
    if ts_tokens_path.exists() and css_tokens_path.exists():
        if not ts_tokens:
            sync_violations.append("studio/src/theme/tokens.ts declares 0 semantic CSS vars")
        for key, val in sorted(ts_tokens.items()):
            if key not in css_tokens:
                sync_violations.append(f"tokens.css missing {key}")
            elif css_tokens[key] != val:
                sync_violations.append(f"drift on {key}: tokens.ts={val!r} vs tokens.css={css_tokens[key]!r}")
        for key in sorted(css_tokens.keys()):
            if key not in ts_tokens:
                sync_violations.append(f"tokens.css defines undeclared token {key} missing from tokens.ts")
    checks.append(CheckItem(
        id="ui.token-ssot-sync",
        passed=len(sync_violations) == 0,
        detail=f"{len(ts_tokens)} semantic tokens synced 1:1 between tokens.ts and tokens.css" if not sync_violations else f"{len(sync_violations)} token SSOT drift issue(s)",
        violations=sync_violations,
    ))

    # 6. Typography token discipline (zero hardcoded font-family, raw px font-size, or pseudo-bold 650 outside theme/)
    font_family_violations: list[str] = []
    typography_scale_violations: list[str] = []
    if src_dir.exists():
        theme_dir = src_dir / "theme"
        for path in sorted(src_dir.rglob("*.css")):
            if theme_dir in path.parents:
                continue
            rel = path.relative_to(root).as_posix()
            text = path.read_text(encoding="utf-8")
            ff_hits = RAW_FONT_FAMILY_RE.findall(text)
            if ff_hits:
                font_family_violations.append(f"{rel}: hardcoded font-family ({len(ff_hits)})")
            px_hits = RAW_PX_FONT_SIZE_RE.findall(text)
            w650_hits = FONT_WEIGHT_650_RE.findall(text)
            if px_hits or w650_hits:
                typography_scale_violations.append(f"{rel}: rawPxFontSize={len(px_hits)}, weight650={len(w650_hits)}")
    checks.append(CheckItem(
        id="ui.font-family-tokens-only",
        passed=len(font_family_violations) == 0,
        detail="0 hardcoded font-family declarations outside studio/src/theme/" if not font_family_violations else f"{len(font_family_violations)} file(s) with hardcoded font-family",
        violations=font_family_violations,
    ))
    checks.append(CheckItem(
        id="ui.typography-scale-discipline",
        passed=len(typography_scale_violations) == 0,
        detail="4-step semantic typography tokens only (0 raw px font-size, 0 weight 650)" if not typography_scale_violations else f"{len(typography_scale_violations)} file(s) violating typography scale discipline",
        violations=typography_scale_violations,
    ))

    failed = [c for c in checks if not c.passed]
    return {
        "schema": "vela.ui-quality-gate/v1",
        "status": "ok" if not failed else "fail",
        "summary": {"ok": len(checks) - len(failed), "fail": len(failed)},
        "checks": [asdict(c) for c in checks],
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Check Studio UI consistency and layout guardrails.")
    parser.add_argument("action", choices=["check"], nargs="?", default="check")
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)

    report = check_studio_ui(args.root)
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        for item in report["checks"]:
            tag = "OK" if item["passed"] else "FAIL"
            print(f"[{tag}] {item['id']}: {item['detail']}")
            for v in item["violations"][:8]:
                print(f"       - {v}")
    return 0 if report["status"] == "ok" else 1


if __name__ == "__main__":
    raise SystemExit(main())
