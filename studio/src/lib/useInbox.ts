import { useEffect, useMemo, useRef, useState } from "react";
import { getAuthGeneration, getAuthState, listNotificationPage, markAllNotificationsRead, markNotificationRead } from "./api";
import type { AuthState, NotificationItem } from "../types/vela";

export const INBOX_POLL_MS = 12_000;

// Drain the stable cursor before committing anything. A failed later page must not
// consume IDs or report a partial batch as a complete notification count.
export async function loadInbox(signal: AbortSignal) {
  const items = new Map<string, NotificationItem>();
  const cursors = new Set<string>();
  let cursor = "";
  let unreadCount: number | null = null;
  do {
    signal.throwIfAborted();
    const page = await listNotificationPage({ limit: 200, cursor }, signal);
    signal.throwIfAborted();
    if (!cursor) unreadCount = page.unreadCount;
    for (const item of page.items) items.set(item.id, item);
    cursor = page.nextCursor;
    if (cursor && cursors.has(cursor)) throw new Error("通知分页游标重复，请稍后重试");
    cursors.add(cursor);
  } while (cursor);
  const all = [...items.values()];
  return { items: all, unreadCount: unreadCount ?? all.filter((item) => !item.readAt).length };
}

export function useInbox(auth: AuthState, enabled: boolean, onNew: (items: NotificationItem[]) => void) {
  // Credentials are compared only in memory, never used as URLs or cache keys.
  const scope = useMemo(() => ({ generation: getAuthGeneration() }), [auth, enabled]);
  const latest = useRef(scope);
  latest.current = scope;
  const activeScope = useRef<object | null>(null);
  const onNewRef = useRef(onNew);
  onNewRef.current = onNew;
  const [state, setState] = useState<{ scope: object; items: NotificationItem[]; unreadCount: number; error: string }>({ scope, items: [], unreadCount: 0, error: "" });
  const runner = useRef<() => Promise<void>>(async () => {});
  const current = () => latest.current === scope && activeScope.current === scope && getAuthGeneration() === scope.generation && getAuthState().token === auth.token;

  useEffect(() => {
    activeScope.current = scope;
    let active = true;
    let baseline = false;
    const known = new Set<string>();
    let busy = false;
    let rerun = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let controller: AbortController | undefined;
    const valid = () => active && current();
    const visible = () => document.visibilityState === "visible";
    const poll = async () => {
      if (!enabled || !valid() || !visible()) return;
      if (busy) { rerun = true; return; }
      clearTimeout(timer);
      busy = true;
      controller = new AbortController();
      try {
        const result = await loadInbox(controller.signal);
        if (!valid() || !visible()) return;
        const fresh = result.items.filter((item) => !known.has(item.id));
        for (const item of result.items) known.add(item.id);
        setState({ scope, ...result, error: "" });
        if (baseline && fresh.length) onNewRef.current(fresh);
        baseline = true;
      } catch (cause) {
        if (valid() && !controller.signal.aborted) {
          setState((old) => ({ ...(old.scope === scope ? old : { scope, items: [], unreadCount: 0 }), error: cause instanceof Error ? cause.message : "通知暂不可用" }));
        }
      } finally {
        busy = false;
        if (valid() && enabled && visible()) {
          const delay = rerun ? 0 : INBOX_POLL_MS;
          rerun = false;
          timer = setTimeout(() => void poll(), delay);
        }
      }
    };
    const visibility = () => {
      clearTimeout(timer);
      if (visible()) void poll();
      else { rerun = false; controller?.abort(); }
    };
    runner.current = poll;
    setState({ scope, items: [], unreadCount: 0, error: "" });
    document.addEventListener("visibilitychange", visibility);
    void poll();
    return () => {
      active = false;
      if (activeScope.current === scope) activeScope.current = null;
      clearTimeout(timer);
      controller?.abort();
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [scope]);

  const markRead = async (id?: string): Promise<boolean> => {
    if (!enabled || !current()) return false;
    try {
      if (id) await markNotificationRead(id);
      else await markAllNotificationsRead();
      if (!current()) return false;
      await runner.current();
      return current();
    } catch (cause) {
      if (current()) setState((old) => ({ ...old, error: cause instanceof Error ? cause.message : "标记已读失败" }));
      return false;
    }
  };
  return {
    ...(state.scope === scope ? state : { items: [], unreadCount: 0, error: "" }),
    scope,
    markRead,
    refresh: () => runner.current(),
    isCurrent: current,
  };
}
