import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { UserManagementPage } from "./UserManagementPage";

vi.mock("../lib/api", () => ({
  listLocalUsers: vi.fn(),
  createLocalUser: vi.fn(),
  updateLocalUser: vi.fn(),
  resetLocalUserPassword: vi.fn(),
  deleteLocalUser: vi.fn(),
}));

import {
  createLocalUser,
  deleteLocalUser,
  listLocalUsers,
  resetLocalUserPassword,
  updateLocalUser,
} from "../lib/api";

describe("UserManagementPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.matchMedia = vi.fn().mockImplementation(
      (query: string): MediaQueryList => ({
        matches: false,
        media: query,
        onchange: null,
        addListener() {},
        removeListener() {},
        addEventListener() {},
        removeEventListener() {},
        dispatchEvent() {
          return false;
        },
      }),
    );
    vi.mocked(listLocalUsers).mockResolvedValue([
      {
        id: "usr_admin",
        username: "admin",
        displayName: "系统管理员",
        role: "admin",
        enabled: true,
        updatedAt: "2026-12-06T10:00:00Z",
      },
      {
        id: "usr_qa",
        username: "qa.alice",
        displayName: "Alice QA",
        role: "qa",
        enabled: true,
        updatedAt: "2026-12-06T11:00:00Z",
      },
    ]);
    vi.mocked(createLocalUser).mockResolvedValue({
      id: "usr_new",
      username: "ops.bob",
      displayName: "Bob Ops",
      role: "operator",
      enabled: true,
    });
    vi.mocked(updateLocalUser).mockResolvedValue({
      id: "usr_qa",
      username: "qa.alice",
      displayName: "Alice Lead",
      role: "qa",
      enabled: true,
    });
    vi.mocked(resetLocalUserPassword).mockResolvedValue({
      id: "usr_qa",
      username: "qa.alice",
      displayName: "Alice QA",
      role: "qa",
      enabled: true,
      mustChangePassword: true,
    });
    vi.mocked(deleteLocalUser).mockResolvedValue({ status: "deleted", id: "usr_qa" });
  });

  afterEach(() => {
    cleanup();
  });

  it("renders table cleanly without inline editor form and creates user via Drawer", async () => {
    render(<UserManagementPage canManage currentUsername="admin" />);
    expect(await screen.findByText("系统管理员")).toBeInTheDocument();
    expect(screen.getByText("Alice QA")).toBeInTheDocument();
    expect(screen.queryByLabelText("初始密码")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /新建用户/ }));
    expect(await screen.findByLabelText("初始密码")).toBeInTheDocument();
    expect(screen.getByLabelText("下次登录强制修改密码")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("用户名"), { target: { value: "ops.bob" } });
    fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "Bob Ops" } });
    fireEvent.change(screen.getByLabelText("初始密码"), { target: { value: "StrongPass123!" } });
    fireEvent.click(screen.getByRole("button", { name: "创建用户" }));

    await waitFor(() =>
      expect(createLocalUser).toHaveBeenCalledWith(
        expect.objectContaining({
          username: "ops.bob",
          displayName: "Bob Ops",
          role: "operator",
          password: "StrongPass123!",
          enabled: true,
        }),
      ),
    );
  });

  it("disables mutating controls for non-admin users", async () => {
    render(<UserManagementPage canManage={false} />);
    expect(await screen.findByText("系统管理员")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /新建用户/ })).not.toBeInTheDocument();
    for (const button of screen.getAllByRole("button", { name: /编辑/ })) {
      expect(button).toBeDisabled();
    }
  });
});
