import { expect, test } from "vitest";
import { gateReason } from "./buildGate";

const check = { id: "release.qa-eligible", reason: "QA qualification must include the requested release channel" };

test("默认门禁和旧摘要均说明待验收通道", () => {
  expect(gateReason(check)).toBe("Stable 通道尚未通过 QA 验收。");
  expect(gateReason({ reason: check.reason }, undefined, "rc")).toBe("RC 通道尚未通过 QA 验收。");
});

test("按本次检查的通道区分拒绝和部分准入", () => {
  expect(gateReason(check, { status: "rejected" }, "beta")).toContain("当前无法用于 Beta 发布");
  expect(gateReason(check, { status: "release_eligible", eligibleChannels: ["beta"] })).toBe("QA 已通过 Beta，尚未批准 Stable。");
});

test("其他门禁按检查 ID 本地化，未知检查保留诊断", () => {
  expect(gateReason({ id: "release.no-build-error", reason: "release requires a build without errors" })).toBe("构建存在错误记录");
  expect(gateReason({ id: "custom", reason: "自定义规则" })).toBe("自定义规则");
});
