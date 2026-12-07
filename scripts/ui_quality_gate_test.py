from __future__ import annotations

import json
import tempfile
import unittest
from pathlib import Path

from scripts.ui_quality_gate import check_studio_ui


class UIQualityGateTest(unittest.TestCase):
    def test_clean_studio_passes_all_checks(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "studio" / "src" / "theme").mkdir(parents=True)
            (root / "studio" / "package.json").write_text(
                json.dumps({"dependencies": {"antd": "^5.29.3", "@ant-design/icons": "^5.6.1", "react": "^18.3.1"}}),
                encoding="utf-8",
            )
            (root / "studio" / "src" / "theme" / "tokens.ts").write_text(
                'export const semanticCssVars = { "--vela-bg-canvas": "#ffffff", "--vela-border-default": "#e1e3e6" } as const;\n',
                encoding="utf-8",
            )
            (root / "studio" / "src" / "theme" / "tokens.css").write_text(
                ":root {\n  --vela-bg-canvas: #ffffff;\n  --vela-border-default: #e1e3e6;\n  --vela-line: var(--vela-border-default);\n}\n",
                encoding="utf-8",
            )
            (root / "studio" / "src" / "App.tsx").write_text(
                'import { Button, Drawer, Table } from "antd";\nexport default function App() { return <><Table /><Drawer /><Button>Ok</Button></>; }\n',
                encoding="utf-8",
            )
            (root / "studio" / "src" / "styles.css").write_text(
                ".panel { padding: 16px; border: 1px solid var(--vela-border-default); background: var(--vela-bg-canvas); }\n",
                encoding="utf-8",
            )
            report = check_studio_ui(root)
            self.assertEqual(report["status"], "ok")
            self.assertEqual(report["summary"]["fail"], 0)

    def test_detects_mixed_library_raw_controls_split_pane_and_token_drift(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "studio" / "src" / "theme").mkdir(parents=True)
            (root / "studio" / "package.json").write_text(
                json.dumps({"dependencies": {"antd": "^5.29.3", "lucide-react": "^1.0.0", "framer-motion": "^12.0.0"}}),
                encoding="utf-8",
            )
            (root / "studio" / "src" / "theme" / "tokens.ts").write_text(
                'export const semanticCssVars = { "--vela-brand-primary": "#245fa6" } as const;\n',
                encoding="utf-8",
            )
            (root / "studio" / "src" / "theme" / "tokens.css").write_text(
                ":root {\n  --vela-brand-primary: #111111;\n}\n",
                encoding="utf-8",
            )
            (root / "studio" / "src" / "Bad.tsx").write_text(
                'import { X } from "lucide-react";\nexport function Bad() { return <><button>Hi</button><Divider /><Alert type="error" message="boom" /></>; }\n',
                encoding="utf-8",
            )
            (root / "studio" / "src" / "bad.css").write_text(
                ".split { grid-template-columns: 270px minmax(0,1fr); color: #ff0000; font-family: Arial; font-size: 11px; font-weight: 650; }\n",
                encoding="utf-8",
            )
            report = check_studio_ui(root)
            self.assertEqual(report["status"], "fail")
            failed_ids = {c["id"] for c in report["checks"] if not c["passed"]}
            self.assertIn("ui.single-library", failed_ids)
            self.assertIn("ui.no-raw-html-controls", failed_ids)
            self.assertIn("ui.no-split-pane-list-editor", failed_ids)
            self.assertIn("ui.low-divider-budget", failed_ids)
            self.assertIn("ui.no-loud-error-alerts", failed_ids)
            self.assertIn("ui.semantic-tokens-only", failed_ids)
            self.assertIn("ui.token-ssot-sync", failed_ids)
            self.assertIn("ui.font-family-tokens-only", failed_ids)
            self.assertIn("ui.typography-scale-discipline", failed_ids)


if __name__ == "__main__":
    unittest.main()
