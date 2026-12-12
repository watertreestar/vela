import type { BuildRecord } from "../types/vela";

type Sample = Pick<BuildRecord, "productId" | "target" | "status" | "createdAt" | "publishedAt">;

const empty = () => ({ count: 0, ok: 0, failed: 0, published: 0, windows: 0, linux: 0 });
type Counts = ReturnType<typeof empty>;

export function successRate({ ok, failed }: Counts) {
  return ok + failed ? Math.round(100 * ok / (ok + failed)) : null;
}

function add(totals: Counts, record: Sample) {
  totals.count++;
  if (record.target === "windows" || record.target === "linux") totals[record.target]++;
  if (record.status === "succeeded") totals.ok++;
  if (record.status === "failed") totals.failed++;
  if (record.publishedAt) totals.published++;
}

export function deliveryMetrics(records: Sample[], range: number, product?: string, now = new Date()) {
  // Calendar dates keep local midnight stable across daylight saving changes.
  const days = Array.from({ length: range }, (_, i) => {
    const date = new Date(now.getFullYear(), now.getMonth(), now.getDate() - range + 1 + i);
    return { ...empty(), date, label: date.getMonth() + 1 + "/" + date.getDate() };
  });
  const byDay = new Map(days.map(day => [day.date.toDateString(), day]));
  const priorStart = new Date(now.getFullYear(), now.getMonth(), now.getDate() - range * 2 + 1);
  const priorEnd = new Date(now);
  priorEnd.setDate(now.getDate() - range);
  const current = empty();
  const previous = empty();
  for (const record of records) {
    if (product && record.productId !== product) continue;
    const created = new Date(record.createdAt || "");
    if (!Number.isFinite(created.getTime()) || created > now) continue;
    const day = byDay.get(created.toDateString());
    if (day) {
      add(day, record);
      add(current, record);
    } else if (created >= priorStart && created <= priorEnd) {
      add(previous, record);
    }
  }
  return { current, previous, days };
}
