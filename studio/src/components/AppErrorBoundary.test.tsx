import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppErrorBoundary } from "./AppErrorBoundary";

function CrashableView({ shouldThrow }: { shouldThrow: boolean }) {
  if (shouldThrow) {
    throw new TypeError("Simulated render failure");
  }
  return <div>正常业务内容</div>;
}

describe("AppErrorBoundary", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    window.history.replaceState({}, "", "/");
  });

  it("catches render errors, toggles error details, and recovers on retry", async () => {
    const user = userEvent.setup();
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const onError = vi.fn();
    const onReset = vi.fn();
    let shouldThrow = true;

    function ControlledChild() {
      return <CrashableView shouldThrow={shouldThrow} />;
    }

    render(
      <AppErrorBoundary onError={onError} onReset={onReset}>
        <ControlledChild />
      </AppErrorBoundary>,
    );

    expect(screen.getByText("页面渲染遇到异常")).toBeInTheDocument();
    expect(onError).toHaveBeenCalledTimes(1);
    expect(screen.queryByText("TypeError: Simulated render failure")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "查看错误详情" }));
    expect(screen.getByText("TypeError: Simulated render failure")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "收起错误详情" }));
    expect(screen.queryByText("TypeError: Simulated render failure")).not.toBeInTheDocument();

    shouldThrow = false;
    await user.click(screen.getByRole("button", { name: "重试当前视图" }));

    expect(onReset).toHaveBeenCalledTimes(1);
    expect(screen.getByText("正常业务内容")).toBeInTheDocument();
    expect(errorSpy).toHaveBeenCalled();
  });

  it("navigates to /overview and invokes reload action from fallback controls", async () => {
    const user = userEvent.setup();
    vi.spyOn(console, "error").mockImplementation(() => {});
    const onReload = vi.fn();
    window.history.replaceState({}, "", "/builds?build=broken");

    let shouldThrow = true;
    function RouteCrashable() {
      return <CrashableView shouldThrow={shouldThrow} />;
    }

    render(
      <AppErrorBoundary onReload={onReload}>
        <RouteCrashable />
      </AppErrorBoundary>,
    );

    await user.click(screen.getByRole("button", { name: "刷新页面" }));
    expect(onReload).toHaveBeenCalledTimes(1);

    shouldThrow = false;
    await user.click(screen.getByRole("button", { name: "返回总览" }));
    expect(window.location.pathname).toBe("/overview");
    expect(window.location.search).toBe("");
    expect(screen.getByText("正常业务内容")).toBeInTheDocument();
  });
});
