import type { ReactNode } from "react";
import { Tooltip } from "antd";
import "./table-primitives.css";

export type StatusDotTone = "success" | "processing" | "warning" | "error" | "info" | "default";

const colorToToneMap: Record<string, StatusDotTone> = {
  success: "success",
  green: "success",
  processing: "processing",
  blue: "info",
  cyan: "info",
  geekblue: "info",
  warning: "warning",
  orange: "warning",
  gold: "warning",
  error: "error",
  red: "error",
  volcano: "error",
  default: "default",
};

export function toneFromColor(color?: string): StatusDotTone {
  if (!color) return "default";
  return colorToToneMap[color.trim().toLowerCase()] || "default";
}

export interface StatusDotProps {
  label?: ReactNode;
  tone?: StatusDotTone;
  color?: string;
  tip?: ReactNode;
  meta?: { label: string; color: string };
}

/**
 * Linear-inspired minimalist status indicator: 7px semantic dot + crisp text.
 * Accepts either explicit `tone`/`label`, AntD `color`, or a `{ label, color }` meta object.
 */
export function StatusDot({ label, tone, color, tip, meta }: StatusDotProps) {
  const resolvedLabel = meta ? meta.label : label;
  const resolvedTone: StatusDotTone = tone || toneFromColor(meta?.color || color);
  const node = (
    <span className={`vela-status-dot is-${resolvedTone}`}>
      <span className="vela-status-dot-indicator" aria-hidden="true" />
      <span className="vela-status-dot-label">{resolvedLabel}</span>
    </span>
  );
  return tip ? <Tooltip title={tip}>{node}</Tooltip> : node;
}

export interface PrimaryCellProps {
  /** First line: primary title or clickable link button (keeps exact accessible name). */
  title: ReactNode;
  /** Optional subtle inline badge beside line 1. */
  badge?: ReactNode;
  /** Second line: muted subtitle (identifier, path, owner, etc.). */
  subtitle?: ReactNode;
  /** Render subtitle in monospace font with tabular numbers and single-line ellipsis. */
  monoSubtitle?: boolean;
  /** Native tooltip for truncated subtitle text. */
  subtitleTitle?: string;
}

/**
 * Linear-inspired two-line primary table column:
 * Line 1 = strong entity name / clickable link;
 * Line 2 = muted (optionally monospace) secondary identifier with clean ellipsis.
 */
export function PrimaryCell({ title, badge, subtitle, monoSubtitle = false, subtitleTitle }: PrimaryCellProps) {
  return (
    <div className="vela-primary-cell">
      <div className="vela-primary-cell-main">
        <span className="vela-primary-cell-title">{title}</span>
        {badge ? <span className="vela-primary-cell-badge">{badge}</span> : null}
      </div>
      {subtitle !== undefined && subtitle !== null && subtitle !== "" ? (
        <span
          className={`vela-primary-cell-sub${monoSubtitle ? " is-mono" : ""}`}
          title={subtitleTitle || (typeof subtitle === "string" ? subtitle : undefined)}
        >
          {subtitle}
        </span>
      ) : null}
    </div>
  );
}

export interface TableCardProps {
  /** Optional integrated top toolbar rendered inside the Shadcn-style card header. */
  toolbar?: ReactNode;
  /** Optional extra className on the `.vela-table-surface` card container. */
  className?: string;
  children: ReactNode;
}

/**
 * Shadcn-inspired structured table card container.
 * Uses `.vela-table-surface` as the single bordered card root so global table styles
 * and layout invariants remain unified across every Vela Studio route.
 */
export function TableCard({ toolbar, className, children }: TableCardProps) {
  return (
    <div className={`vela-table-surface${className ? ` ${className}` : ""}`}>
      {toolbar ? <div className="vela-table-card-toolbar">{toolbar}</div> : null}
      {children}
    </div>
  );
}

export function MonoText({ children, title, className }: { children: ReactNode; title?: string; className?: string }) {
  return (
    <span className={`vela-mono-cell${className ? ` ${className}` : ""}`} title={title}>
      {children}
    </span>
  );
}

export function SubtleChip({ children, tone = "default" }: { children: ReactNode; tone?: "default" | "accent" | "info" }) {
  return <span className={`vela-subtle-chip is-${tone}`}>{children}</span>;
}
