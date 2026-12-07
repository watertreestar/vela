import { afterEach, describe, expect, it, vi } from "vitest";
import { AUTH_REQUIRED_EVENT, clearAuthState, getAuthState, listNotificationPage, markNotificationRead, request, setAuthState } from "./api";

afterEach(() => { clearAuthState(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });
describe("inbox HTTP contract", () => {
  it("reads exposed pagination/count headers and encodes cursor/filters without reader identity", async () => {
    const http = vi.fn<typeof fetch>().mockResolvedValue(new Response("[]", { headers: { "X-Vela-Unread-Count": "961", "X-Vela-Next-Cursor": "next+/=" } }));
    vi.stubGlobal("fetch", http); setAuthState({ token: "synthetic-a", role: "admin" });
    expect(await listNotificationPage({ cursor: "first+/=", type: "build.failed", read: "unread", severity: "warning", limit: 200 })).toEqual({ items: [], unreadCount: 961, nextCursor: "next+/=" });
    const url = new URL(String(http.mock.calls[0]?.[0]));
    expect(url.searchParams.get("cursor")).toBe("first+/="); expect(url.searchParams.get("read")).toBe("unread");
    expect([...url.searchParams.keys()]).toEqual(["cursor", "type", "read", "severity", "limit"]);
    expect(url.href).not.toContain("synthetic-a");
    await markNotificationRead("id/with?query"); expect(String(http.mock.calls[1]?.[0])).toContain("id%2Fwith%3Fquery/read");
  });
  it.each(["synthetic-b", "synthetic-a"])("does not expire a newer session using %s when an old 401 arrives", async (token) => {
    let finish: ((response: Response) => void) | undefined;
    vi.stubGlobal("fetch", vi.fn<typeof fetch>(() => new Promise((resolve) => { finish = resolve; })));
    const listener = vi.fn(); window.addEventListener(AUTH_REQUIRED_EVENT, listener);
    try {
      setAuthState({ token: "synthetic-a", role: "admin" }); const pending = request("/api/notifications");
      setAuthState({ token, role: "viewer" }); finish?.(new Response("{}", { status: 401 }));
      await expect(pending).rejects.toMatchObject({ status: 401 });
      expect(getAuthState().token).toBe(token); expect(listener).not.toHaveBeenCalled();
    } finally { window.removeEventListener(AUTH_REQUIRED_EVENT, listener); }
  });
  it("still expires the current account on 401", async () => {
    vi.stubGlobal("fetch", vi.fn<typeof fetch>().mockResolvedValue(new Response("{}", { status: 401 })));
    setAuthState({ token: "synthetic-a", role: "admin" });
    await expect(listNotificationPage()).rejects.toMatchObject({ status: 401 }); expect(getAuthState().token).toBe("");
  });
});
