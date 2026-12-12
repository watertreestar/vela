import type { BuildQAQualification, ReleaseCheckItem } from "../types/vela";
import { translateErrorDetail } from "./i18n";
import { formatChannelLabel } from "./statusLabels";

export function gateReason(
  item: Partial<ReleaseCheckItem>,
  qa?: BuildQAQualification,
  channel = "stable",
) {
  if (item.id === "release.qa-eligible" || item.reason === "QA qualification must include the requested release channel") {
    const target = formatChannelLabel(channel);
    if (qa?.status === "rejected") return `QA 已拒绝或撤销验收，当前无法用于 ${target} 发布。`;
    const approved = qa?.eligibleChannels || [];
    if (qa?.status === "release_eligible" && approved.length && !approved.includes(channel)) {
      return `QA 已通过 ${approved.map(formatChannelLabel).join("、")}，尚未批准 ${target}。`;
    }
    return `${target} 通道尚未通过 QA 验收。`;
  }
  const detail = translateErrorDetail({ code: item.id, title: item.title, message: item.reason });
  return detail.message || detail.title;
}
