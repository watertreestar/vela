import { useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode, type UIEvent } from "react";
import { Button, Input } from "antd";
import { CopyOutlined } from "@ant-design/icons";
import type { JSONObject } from "../types/vela";

export function asJson(value: unknown): string {
  return JSON.stringify(value ?? {}, null, 2);
}

export type JsonInspectionResult =
  | { valid: true; value: unknown }
  | { valid: false; message: string; line: number; column: number };

export function inspectJson(text: string, requireObject = true): JsonInspectionResult {
  try {
    const value: unknown = JSON.parse(text || "");
    if (requireObject && (!value || Array.isArray(value) || typeof value !== "object")) {
      return { valid: false, message: "顶层必须是 JSON 对象", line: 1, column: 1 };
    }
    return { valid: true, value };
  } catch (error) {
    const source = String(text || "");
    const messageText = error instanceof Error ? error.message : String(error);
    const lineMatch = messageText.match(/line\s+(\d+)/i);
    const columnMatch = messageText.match(/column\s+(\d+)/i);
    const positionMatch = messageText.match(/position\s+(\d+)/i);
    const position = positionMatch ? Number(positionMatch[1]) : source.length;
    const before = source.slice(0, Math.max(0, position));
    const line = lineMatch ? Number(lineMatch[1]) : before.split("\n").length;
    const column = columnMatch ? Number(columnMatch[1]) : before.length - before.lastIndexOf("\n");
    return { valid: false, message: `第 ${line} 行，第 ${column} 列附近无法解析`, line, column };
  }
}

export function highlightJson(text: string): ReactNode[] {
  const source = String(text || "");
  const tokenPattern = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
  const nodes: ReactNode[] = [];
  let cursor = 0;
  let match: RegExpExecArray | null;
  while ((match = tokenPattern.exec(source))) {
    if (match.index > cursor) nodes.push(source.slice(cursor, match.index));
    const token = match[0];
    const className = match[1]
      ? match[2]
        ? "token-key"
        : "token-string"
      : /^(true|false)$/.test(token)
        ? "token-boolean"
        : token === "null"
          ? "token-null"
          : "token-number";
    nodes.push(
      <span className={className} key={`${match.index}-${token}`}>
        {token}
      </span>,
    );
    cursor = match.index + token.length;
  }
  if (cursor < source.length) nodes.push(source.slice(cursor));
  return nodes;
}

export function JsonEditor({
  label,
  value,
  onChange,
  rows = 16,
  requireObject = true,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  rows?: number;
  requireObject?: boolean;
}) {
  const inspection = useMemo(() => inspectJson(value, requireObject), [value, requireObject]);
  const highlightRef = useRef<HTMLPreElement | null>(null);
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const lineCount = Math.max(1, String(value || "").split("\n").length);
  const height = Math.max(150, Math.min(560, rows * 21 + 30));
  const syncScroll = (event: UIEvent<HTMLTextAreaElement>) => {
    if (highlightRef.current) {
      highlightRef.current.style.transform = `translate(${-event.currentTarget.scrollLeft}px, ${-event.currentTarget.scrollTop}px)`;
    }
    if (gutterRef.current) {
      gutterRef.current.style.transform = `translateY(${-event.currentTarget.scrollTop}px)`;
    }
  };
  const insertIndent = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Tab") return;
    event.preventDefault();
    const input = event.currentTarget;
    const next = `${value.slice(0, input.selectionStart)}  ${value.slice(input.selectionEnd)}`;
    const cursor = input.selectionStart + 2;
    onChange(next);
    window.requestAnimationFrame(() => {
      input.selectionStart = cursor;
      input.selectionEnd = cursor;
    });
  };
  const format = () => {
    if (inspection.valid) onChange(JSON.stringify(inspection.value, null, 2));
  };
  return (
    <div
      className={`vela-json-workbench ${inspection.valid ? "is-valid" : "is-invalid"}`}
      style={{ "--editor-height": `${height}px` } as CSSProperties}
    >
      <div className="vela-json-toolbar">
        <div className="vela-json-status" role={inspection.valid ? "status" : "alert"}>
          <span aria-hidden="true" /> <strong>{inspection.valid ? "JSON 语法有效" : "JSON 语法错误"}</strong>
          <small>{inspection.valid ? `${lineCount} 行 · 本地即时检查` : inspection.message}</small>
        </div>
        <Button size="small" disabled={!inspection.valid} onClick={format}>
          格式化
        </Button>
      </div>
      <div className="vela-json-editor-shell">
        <div className="vela-json-gutter" aria-hidden="true">
          <div ref={gutterRef}>
            {Array.from({ length: lineCount }, (_, index) => (
              <span key={index}>{index + 1}</span>
            ))}
          </div>
        </div>
        <div className="vela-json-input">
          <pre ref={highlightRef} aria-hidden="true">
            <code>
              {highlightJson(value)}
              {"\n"}
            </code>
          </pre>
          <Input.TextArea
            aria-label={label}
            aria-invalid={!inspection.valid}
            spellCheck={false}
            variant="borderless"
            value={value}
            onChange={(event) => onChange(event.target.value)}
            onScroll={syncScroll}
            onKeyDown={insertIndent}
          />
        </div>
      </div>
    </div>
  );
}

export function JsonCodeBlock({ value, label }: { value: unknown; label: string }) {
  const [copied, setCopied] = useState(false);
  const text = asJson(value);
  const copy = async () => {
    try {
      if (!navigator.clipboard?.writeText) throw new Error("Clipboard API unavailable");
      await navigator.clipboard.writeText(text);
    } catch {
      const input = document.createElement("textarea");
      input.value = text;
      input.style.position = "fixed";
      input.style.opacity = "0";
      document.body.appendChild(input);
      input.select();
      document.execCommand?.("copy");
      input.remove();
    }
    setCopied(true);
    window.setTimeout(() => setCopied(false), 5000);
  };
  return (
    <div className="vela-code-block">
      <div className="vela-code-toolbar">
        <span>只读 JSON</span>
        <Button type="text" size="small" icon={<CopyOutlined />} className={copied ? "is-copied" : ""} onClick={copy}>
          {copied ? "已复制" : "复制"}
        </Button>
      </div>
      <pre className="vela-code vela-json-code" aria-label={label}>
        <code>{highlightJson(text)}</code>
      </pre>
    </div>
  );
}

export function parseObject(text: string, label: string): JSONObject {
  let value: unknown;
  try {
    value = JSON.parse(text || "{}");
  } catch {
    throw new Error(`${label} JSON 解析错误`);
  }
  if (!value || Array.isArray(value) || typeof value !== "object") throw new Error(`${label} 必须是 JSON 对象`);
  return value as JSONObject;
}
