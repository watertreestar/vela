import { useEffect, useRef, useState } from "react";
import { Button, Select, Space, Spin, Tag, Typography } from "antd";
import { InlineNotice } from "./InlineNotice";
import { getBuildReleaseCheck } from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { formatChannelLabel } from "../lib/statusLabels";
import { gateReason } from "../lib/buildGate";
import type { BuildQAQualification, ReleaseCheckResult } from "../types/vela";

export function BuildChannelGate({ buildId, qa }: { buildId: string; qa?: BuildQAQualification }) {
  const [channel, setChannel] = useState<"beta" | "rc" | "stable">("stable");
  const [result, setResult] = useState<ReleaseCheckResult | null>(null);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [loading, setLoading] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const sequence = useRef(0);
  useEffect(() => {
    if (channel === "stable" && refresh === 0) { setResult(null); setError(null); setLoading(false); return; }
    const id = ++sequence.current;
    setLoading(true); setError(null); setResult(null);
    void getBuildReleaseCheck(buildId, channel).then((value) => { if (sequence.current === id) setResult(value); }).catch((cause: unknown) => { if (sequence.current === id) setError(cause as ErrorLike); }).finally(() => { if (sequence.current === id) setLoading(false); });
    return () => { sequence.current += 1; };
  }, [buildId, channel, refresh, qa]);
  return <section className="vela-release-section"><Space wrap><Select aria-label="候选门禁通道" value={channel} options={["beta", "rc", "stable"].map((value) => ({ value, label: formatChannelLabel(value) }))} onChange={setChannel} /><Button onClick={() => setRefresh((value) => value + 1)} loading={loading}>检查此通道</Button>{result && <Tag color={result.releaseReady ? "success" : "warning"}>{result.releaseReady ? "具备通道资格" : "通道资格受阻"}</Tag>}</Space><Spin spinning={loading}>{error && <InlineNotice title={translateError(error)} />}{result?.checks?.map((item) => <div className="vela-release-check" key={item.id}><Tag color={item.status === "blocked" ? "warning" : "success"}>{item.status === "blocked" ? "受阻" : "通过"}</Tag><Typography.Text strong>{item.id === "release.qa-eligible" ? formatChannelLabel(channel) + " 通道 QA 验收" : item.title}</Typography.Text><Typography.Text type="secondary">{item.status === "blocked" ? gateReason(item, qa, channel) : "检查通过"}</Typography.Text></div>)}</Spin></section>;
}
