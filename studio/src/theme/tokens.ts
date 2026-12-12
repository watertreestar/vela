import type { ThemeConfig } from "antd";

/**
 * Vela Studio Semantic Design Token Single Source of Truth (SSOT).
 *
 * Rules:
 * 1. All visual colors, radii, fonts, and shadows are defined ONLY here and mirrored 1:1 in `tokens.css`.
 * 2. Feature/component `.css`, `.ts`, and `.tsx` files MUST consume `var(--vela-*)` semantic tokens
 *    or Ant Design components configured by `velaAntdTheme` — raw hex/rgb literals are rejected by
 *    `scripts/ui_quality_gate.py`.
 */
export const semanticCssVars = {
  // Surface
  "--vela-bg-workspace": "#f4f7fd",
  "--vela-bg-canvas": "#ffffff",
  "--vela-bg-surface": "#ffffff",
  "--vela-bg-subtle": "#f8faff",
  "--vela-bg-hover": "#f0f5ff",
  "--vela-bg-selected": "#e7efff",
  "--vela-bg-code": "#20252b",
  "--vela-bg-code-header": "#17212b",
  "--vela-bg-code-light": "#fbfcfd",
  "--vela-bg-code-gutter": "#f3f5f7",
  "--vela-surface-overlay": "rgb(255 255 255 / 72%)",
  "--vela-code-hover-bg": "rgb(255 255 255 / 8%)",

  // Text / Foreground
  "--vela-text-primary": "#19243a",
  "--vela-text-secondary": "#40506b",
  "--vela-text-muted": "#59677f",
  "--vela-text-subtle": "#7b8794",
  "--vela-text-inverse": "#ffffff",
  "--vela-text-code": "#e6edf3",
  "--vela-text-code-muted": "#aebdca",

  // Border
  "--vela-border-default": "#dae2f0",
  "--vela-border-subtle": "#edf1f8",
  "--vela-border-strong": "#c3cfe1",
  "--vela-border-code": "#263442",
  "--vela-border-code-light": "#dfe4ea",

  // Brand & Interactive
  "--vela-brand-primary": "#2458d5",
  "--vela-brand-hover": "#1944af",
  "--vela-brand-soft": "#edf3ff",
  "--vela-brand-border": "#93aff2",
  "--vela-focus-ring": "rgb(36 88 213 / 72%)",
  "--vela-focus-glow": "rgb(36 88 213 / 14%)",
  "--vela-selection-bg": "rgb(36 88 213 / 20%)",
  "--vela-neutral-glow": "rgb(77 91 107 / 10%)",

  // Status Semantic
  "--vela-status-success": "#27835f",
  "--vela-status-success-text": "#176b4f",
  "--vela-status-success-bg": "#edf8f2",
  "--vela-status-success-border": "#9ad0b5",

  "--vela-status-warning": "#c56a1a",
  "--vela-status-warning-text": "#975013",
  "--vela-status-warning-bg": "#fff6e9",
  "--vela-status-warning-border": "#e8be8c",

  "--vela-status-danger": "#c2413b",
  "--vela-status-danger-text": "#a4332f",
  "--vela-status-danger-bg": "#fdf0ef",
  "--vela-status-danger-border": "#e0b5b2",
  "--vela-danger-glow": "rgb(194 65 59 / 10%)",

  "--vela-status-accent": "#a96816",
  "--vela-status-accent-hover": "#875312",
  "--vela-status-accent-bg": "#fff7e8",
  "--vela-status-accent-border": "#efc69e",

  "--vela-status-neutral": "#8b949d",
  "--vela-status-neutral-bg": "#f0f2f4",

  // Runtime Accent
  "--vela-runtime-docker": "#168aad",
  "--vela-runtime-systemd": "#7654a5",

  // Code Syntax (Light Editor)
  "--vela-syntax-key": "#315f91",
  "--vela-syntax-string": "#287052",
  "--vela-syntax-number": "#a14c13",
  "--vela-syntax-boolean": "#6e4aa1",
  "--vela-syntax-null": "#7b8794",

  // Code Syntax (Dark Viewer)
  "--vela-syntax-dark-key": "#79b8ff",
  "--vela-syntax-dark-string": "#8ed1a5",
  "--vela-syntax-dark-number": "#f2a65a",
  "--vela-syntax-dark-boolean": "#c9a7ff",
  "--vela-syntax-dark-null": "#9aa8b5",

  // Typography
  "--vela-font-sans": '"Inter Variable", "Noto Sans SC Variable", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei UI", system-ui, sans-serif',
  "--vela-font-mono": '"JetBrains Mono Variable", "SFMono-Regular", Consolas, ui-monospace, monospace',
  "--vela-text-page": "20px",
  "--vela-text-section": "15px",
  "--vela-text-body": "13px",
  "--vela-text-meta": "12px",

  // Radius & Elevation & Scrollbar
  "--vela-radius-sm": "4px",
  "--vela-radius-md": "5px",
  "--vela-radius-lg": "10px",
  "--vela-shadow-card": "0 1px 3px rgb(28 52 95 / 4%), 0 6px 22px rgb(28 52 95 / 4%)",
  "--vela-shadow-popover": "0 2px 6px rgb(28 52 95 / 5%), 0 12px 36px rgb(28 52 95 / 10%)",
  "--vela-scrollbar-thumb": "#b9bec5",
  "--vela-scrollbar-thumb-hover": "#929aa4",
} as const;

export const velaAntdTheme: ThemeConfig = {
  token: {
    motion: false,
    colorPrimary: semanticCssVars["--vela-brand-primary"],
    colorInfo: semanticCssVars["--vela-brand-primary"],
    colorSuccess: semanticCssVars["--vela-status-success"],
    colorWarning: semanticCssVars["--vela-status-warning"],
    colorError: semanticCssVars["--vela-status-danger"],
    colorText: semanticCssVars["--vela-text-primary"],
    colorTextSecondary: semanticCssVars["--vela-text-muted"],
    colorBorder: semanticCssVars["--vela-border-default"],
    colorBgLayout: semanticCssVars["--vela-bg-canvas"],
    colorBgContainer: semanticCssVars["--vela-bg-surface"],
    colorBorderSecondary: semanticCssVars["--vela-border-subtle"],
    colorSplit: semanticCssVars["--vela-border-subtle"],
    boxShadow: semanticCssVars["--vela-shadow-popover"],
    boxShadowSecondary: semanticCssVars["--vela-shadow-popover"],
    borderRadius: 6,
    borderRadiusLG: 10,
    controlHeight: 32,
    fontSize: 13,
    fontFamily: semanticCssVars["--vela-font-sans"],
    fontFamilyCode: semanticCssVars["--vela-font-mono"],
  },
  components: {
    Menu: {
      itemHeight: 34,
      itemBorderRadius: 4,
      itemSelectedBg: semanticCssVars["--vela-bg-selected"],
      itemSelectedColor: semanticCssVars["--vela-brand-primary"],
    },
    Button: {
      defaultShadow: "none",
      primaryShadow: "none",
    },
    Tabs: {
      horizontalItemGutter: 24,
      titleFontSize: 13,
    },
    Table: {
      headerBg: semanticCssVars["--vela-bg-subtle"],
      headerColor: semanticCssVars["--vela-text-muted"],
      rowHoverBg: semanticCssVars["--vela-bg-hover"],
      cellPaddingBlockSM: 9,
      cellPaddingInlineSM: 12,
      cellPaddingBlock: 10,
      cellPaddingInline: 12,
    },
  },
};
