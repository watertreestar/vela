import { expect, it } from "vitest";
import { deliveryMetrics, successRate } from "./deliveryMetrics";

const now = new Date(2026, 5, 15, 12);
const row = (day: number, status: string, hour = 9) => ({
  productId: "desktop", target: "windows", status, createdAt: new Date(2026, 5, day, hour).toISOString(),
});
const records = [
  { ...row(15, "succeeded"), publishedAt: now.toISOString() }, row(9, "succeeded"),
  row(11, "failed"), row(14, "queued"), row(8, "failed"), row(8, "failed", 14),
  row(15, "failed", 16), { ...row(13, "failed"), productId: "server" },
  { ...row(13, "failed"), createdAt: "invalid" },
];

it("compares local creation days through the same time and keeps the product scope", () => {
  const { days, current, previous } = deliveryMetrics(records, 7, "desktop", now);
  expect(days).toHaveLength(7);
  expect(current).toMatchObject({ count: 4, ok: 2, failed: 1, published: 1, windows: 4 });
  expect(successRate(current)).toBe(67);
  expect(previous.count).toBe(1);
  expect(successRate(previous)).toBe(0);
  expect(deliveryMetrics(records, 30, undefined, now).current.count).toBe(7);
});
it("has no success rate for empty or unfinished periods", () => {
  const { previous, current } = deliveryMetrics([row(15, "running")], 7, undefined, now);
  expect(successRate(previous)).toBeNull();
  expect(successRate(current)).toBeNull();
});
