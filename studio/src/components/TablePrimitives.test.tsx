import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard, toneFromColor } from "./TablePrimitives";

afterEach(cleanup);

describe("TablePrimitives", () => {
  it("maps AntD semantic colors to minimalist status dot tones", () => {
    expect(toneFromColor("success")).toBe("success");
    expect(toneFromColor("green")).toBe("success");
    expect(toneFromColor("processing")).toBe("processing");
    expect(toneFromColor("blue")).toBe("info");
    expect(toneFromColor("warning")).toBe("warning");
    expect(toneFromColor("orange")).toBe("warning");
    expect(toneFromColor("error")).toBe("error");
    expect(toneFromColor("red")).toBe("error");
    expect(toneFromColor("default")).toBe("default");
    expect(toneFromColor(undefined)).toBe("default");
  });

  it("renders StatusDot from explicit props or meta object", () => {
    const { container, rerender } = render(<StatusDot label="构建中" tone="processing" />);
    expect(screen.getByText("构建中")).toBeTruthy();
    expect(container.querySelector(".vela-status-dot.is-processing")).toBeTruthy();

    rerender(<StatusDot meta={{ label: "已双签", color: "success" }} />);
    expect(screen.getByText("已双签")).toBeTruthy();
    expect(container.querySelector(".vela-status-dot.is-success")).toBeTruthy();
  });

  it("renders PrimaryCell with title, optional badge, and monospace subtitle", () => {
    const { container } = render(
      <PrimaryCell
        title="lsap"
        badge={<SubtleChip tone="accent">Prod</SubtleChip>}
        subtitle="build-20261210-001"
        monoSubtitle
      />,
    );
    expect(screen.getByText("lsap")).toBeTruthy();
    expect(screen.getByText("Prod")).toBeTruthy();
    const sub = container.querySelector(".vela-primary-cell-sub.is-mono");
    expect(sub?.textContent).toBe("build-20261210-001");
    expect(sub?.getAttribute("title")).toBe("build-20261210-001");
  });

  it("renders TableCard wrapping integrated toolbar and body inside .vela-table-surface", () => {
    const { container } = render(
      <TableCard toolbar={<span>筛选工具栏</span>}>
        <MonoText>sha256:abcdef</MonoText>
      </TableCard>,
    );
    const surface = container.querySelector(".vela-table-surface");
    expect(surface).toBeTruthy();
    expect(surface?.querySelector(".vela-table-card-toolbar")?.textContent).toBe("筛选工具栏");
    expect(surface?.querySelector(".vela-mono-cell")?.textContent).toBe("sha256:abcdef");
  });
});
