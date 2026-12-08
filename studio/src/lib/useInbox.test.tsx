import { StrictMode } from "react";
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { clearAuthState, listNotificationPage, markNotificationRead, setAuthState } from "./api";
import { INBOX_POLL_MS, loadInbox, useInbox } from "./useInbox";
import type { AuthState, NotificationItem } from "../types/vela";

vi.mock("./api", async () => ({
  ...await vi.importActual<typeof import("./api")>("./api"),
  listNotificationPage: vi.fn(), markNotificationRead: vi.fn(), markAllNotificationsRead: vi.fn(),
}));
const item = (id: string): NotificationItem => ({ id, createdAt: "2026-12-08T01:00:00Z", type: "build.failed", severity: "warning", title: id, message: "构建失败" });
const page = (ids: string[], nextCursor = "", unreadCount: number | null = ids.length) => ({ items: ids.map(item), nextCursor, unreadCount });
const auth: AuthState = { token: "test-session-a", role: "admin", source: "local" };
let visibility: DocumentVisibilityState;
const flush = async () => { await act(async () => {}); };
const tick = async () => { await act(async () => { await vi.advanceTimersByTimeAsync(INBOX_POLL_MS); }); };
const show = async (value: DocumentVisibilityState) => { visibility = value; await act(async () => { document.dispatchEvent(new Event("visibilitychange")); }); };

beforeEach(() => {
  vi.useFakeTimers(); vi.resetAllMocks(); setAuthState(auth);
  visibility = "visible";
  vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibility);
  vi.mocked(listNotificationPage).mockResolvedValue(page(["old"]));
});
afterEach(() => { cleanup(); clearAuthState(); vi.useRealTimers(); vi.restoreAllMocks(); });

describe("inbox session polling", () => {
  it("uses a silent first baseline, batches new IDs, and ignores read-state-only changes", async () => {
    const onNew = vi.fn();
    const { result } = renderHook(() => useInbox(auth, true, onNew));
    await flush(); expect(result.current.unreadCount).toBe(1); expect(onNew).not.toHaveBeenCalled();
    vi.mocked(listNotificationPage).mockResolvedValue(page(["new-a", "new-b", "old"]));
    await tick(); expect(onNew).toHaveBeenCalledTimes(1); expect(onNew.mock.calls[0]?.[0]).toHaveLength(2);
    vi.mocked(listNotificationPage).mockResolvedValue({ ...page(["new-a", "new-b", "old"]), items: [item("new-a"), item("new-b"), { ...item("old"), readAt: "1970-01-01T00:00:00Z" }] });
    await tick(); expect(onNew).toHaveBeenCalledTimes(1);
  });

  it("pauses hidden pages and immediately catches up when visible", async () => {
    const onNew = vi.fn(); renderHook(() => useInbox(auth, true, onNew)); await flush();
    await show("hidden"); await tick(); await tick(); expect(listNotificationPage).toHaveBeenCalledTimes(1);
    vi.mocked(listNotificationPage).mockResolvedValue(page(["new", "old"]));
    await show("visible"); expect(listNotificationPage).toHaveBeenCalledTimes(2); expect(onNew).toHaveBeenCalledTimes(1);
  });

  it("retains the baseline on failure and retries new IDs once after recovery", async () => {
    const onNew = vi.fn(); const { result } = renderHook(() => useInbox(auth, true, onNew)); await flush();
    vi.mocked(listNotificationPage).mockRejectedValueOnce(new Error("offline")); await tick();
    expect(result.current.items.map((n) => n.id)).toEqual(["old"]); expect(result.current.error).toBe("offline");
    vi.mocked(listNotificationPage).mockResolvedValue(page(["new", "old"])); await tick(); await tick();
    expect(result.current.error).toBe(""); expect(onNew).toHaveBeenCalledTimes(1);
  });

  it("does not overlap pending requests, including explicit refreshes", async () => {
    let resolve: ((value: Awaited<ReturnType<typeof listNotificationPage>>) => void) | undefined;
    vi.mocked(listNotificationPage).mockImplementationOnce(() => new Promise((done) => { resolve = done; }));
    const { result } = renderHook(() => useInbox(auth, true, vi.fn())); await flush(); await tick();
    await act(async () => { void result.current.refresh(); void result.current.refresh(); });
    expect(listNotificationPage).toHaveBeenCalledTimes(1);
    await act(async () => { resolve?.(page(["old"])); });
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    expect(listNotificationPage).toHaveBeenCalledTimes(2);
  });

  it("discards a late old-account response, resets filters' scope, and silently baselines the new account", async () => {
    let resolve: ((value: Awaited<ReturnType<typeof listNotificationPage>>) => void) | undefined;
    const onNew = vi.fn();
    const { result, rerender } = renderHook(({ user }) => useInbox(user, true, onNew), { initialProps: { user: auth } }); await flush();
    vi.mocked(listNotificationPage).mockImplementationOnce(() => new Promise((done) => { resolve = done; })); await tick();
    const oldScope = result.current.scope;
    const other = { ...auth, token: "test-session-b" }; setAuthState(other);
    vi.mocked(listNotificationPage).mockResolvedValue(page(["other-history"])); rerender({ user: other }); await flush();
    await act(async () => { resolve?.(page(["old-account-secret"])); });
    expect(result.current.scope).not.toBe(oldScope); expect(result.current.items.map((n) => n.id)).toEqual(["other-history"]);
    expect(onNew).not.toHaveBeenCalled();
  });

  it("ignores a late mark-read result after the account changes", async () => {
    let done: (() => void) | undefined;
    vi.mocked(markNotificationRead).mockImplementation(() => new Promise((resolve) => { done = () => resolve(item("old")); }));
    const { result, rerender } = renderHook(({ user }) => useInbox(user, true, vi.fn()), { initialProps: { user: auth } }); await flush();
    let pending: Promise<boolean> | undefined;
    await act(async () => { pending = result.current.markRead("old"); });
    const other = { ...auth, token: "test-session-b" }; setAuthState(other); rerender({ user: other }); await flush();
    const calls = vi.mocked(listNotificationPage).mock.calls.length;
    await act(async () => { done?.(); await pending; }); expect(listNotificationPage).toHaveBeenCalledTimes(calls);
  });

  it("aborts hidden in-flight work and resumes without consuming a partial baseline", async () => {
    let done: ((value: Awaited<ReturnType<typeof listNotificationPage>>) => void) | undefined;
    vi.mocked(listNotificationPage).mockImplementationOnce(() => new Promise((resolve) => { done = resolve; }));
    const onNew = vi.fn(); const { result } = renderHook(() => useInbox(auth, true, onNew)); await flush();
    await show("hidden"); const signal = vi.mocked(listNotificationPage).mock.calls[0]?.[1]; expect(signal?.aborted).toBe(true);
    await show("visible"); await act(async () => { done?.(page(["aborted"])); });
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    expect(result.current.items.map((n) => n.id)).toEqual(["old"]); expect(onNew).not.toHaveBeenCalled();
  });

  it("supports StrictMode cleanup and does not query while logged out", async () => {
    const { rerender } = renderHook(({ enabled }) => useInbox(auth, enabled, vi.fn()), { initialProps: { enabled: false }, wrapper: StrictMode });
    await tick(); expect(listNotificationPage).not.toHaveBeenCalled(); rerender({ enabled: true }); await flush();
    expect(listNotificationPage).toHaveBeenCalledTimes(1);
  });
});

describe("inbox cursor drain", () => {
  it("collects more than 200 equal-time records, deduplicates pages, and uses the global unread header", async () => {
    vi.mocked(listNotificationPage).mockResolvedValueOnce(page(Array.from({ length: 200 }, (_, i) => String(i)), "page-2", 340))
      .mockResolvedValueOnce(page(["199", ...Array.from({ length: 61 }, (_, i) => String(200 + i))], "page-3", 341))
      .mockResolvedValueOnce(page([], "", 342));
    const result = await loadInbox(new AbortController().signal);
    expect(result.items).toHaveLength(261); expect(result.unreadCount).toBe(340);
    expect(listNotificationPage).toHaveBeenNthCalledWith(2, { limit: 200, cursor: "page-2" }, expect.any(AbortSignal));
  });

  it("does not consume new IDs if a later page fails", async () => {
    const onNew = vi.fn(); renderHook(() => useInbox(auth, true, onNew)); await flush();
    vi.mocked(listNotificationPage).mockResolvedValueOnce(page(["new-1"], "next")).mockRejectedValueOnce(new Error("offline")); await tick();
    expect(onNew).not.toHaveBeenCalled();
    vi.mocked(listNotificationPage).mockResolvedValueOnce(page(["new-1"], "next")).mockResolvedValueOnce(page(["new-2", "old"])); await tick();
    expect(onNew.mock.calls[0]?.[0].map((n: NotificationItem) => n.id)).toEqual(["new-1", "new-2"]);
  });

  it("fails repeated cursors and computes an exact full-list count for older servers", async () => {
    vi.mocked(listNotificationPage).mockResolvedValue(page(["a"], "loop"));
    await expect(loadInbox(new AbortController().signal)).rejects.toThrow("游标重复");
    vi.mocked(listNotificationPage).mockResolvedValue({ ...page(["a", "b"], "", null), items: [item("a"), { ...item("b"), readAt: "1970-01-01T00:00:00Z" }] });
    expect((await loadInbox(new AbortController().signal)).unreadCount).toBe(1);
  });
});
