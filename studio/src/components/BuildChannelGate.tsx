import { useEffect, useState } from "react";
import { Button, Segmented, Spin, Typography } from "antd";
import { ReloadOutlined } from "@ant-design/icons";
import { InlineNotice } from "./InlineNotice";
import { getBuildReleaseCheck } from "../lib/api";
import { gateReason } from "../lib/buildGate";
import { translateError, type ErrorLike } from "../lib/i18n";
import { formatChannelLabel, getQAStatusMeta } from "../lib/statusLabels";
import type { BuildRecord, ReleaseCheckResult } from "../types/vela";
import { StatusDot } from "./TablePrimitives";

type Channel = "beta" | "rc" | "stable";
const channels: Channel[] = ["stable", "rc", "beta"];

interface GateProps {
  build: BuildRecord;
  initial: ReleaseCheckResult | null;
  onEdit?: () => void;
  onStableCheck: (result: ReleaseCheckResult) => void;
}

export function BuildChannelGate({ build, initial, onEdit, onStableCheck }: GateProps) {
  const [channel, setChannel] = useState<Channel>("stable");
  const [result, setResult] = useState(initial);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [loading, setLoading] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [details, setDetails] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const qa = build.qaQualification;
  const checks = result?.checks || [];
  const blocked = checks.filter(item => item.status === "blocked");
  const passed = checks.filter(item => item.status !== "blocked");
  const eligible = build.status === "succeeded" && build.kind !== "release_repackage";

  useEffect(() => {
    if (!refresh) return;
    let current = true;
    void getBuildReleaseCheck(build.id, channel).then(value => {
      if (!current) return;
      setResult(value);
      if (channel === "stable") onStableCheck(value);
    }).catch((cause: ErrorLike) => {
      if (current) setError(cause);
    }).finally(() => {
      if (current) setLoading(false);
    });
    return () => { current = false; };
  }, [build.id, channel, refresh, onStableCheck]);

  function check(next: Channel) {
    setChannel(next);
    setExpanded(false);
    setLoading(true);
    setResult(null);
    setError(null);
    setRefresh(count => count + 1);
  }

  return (
    <section className="build-gate" aria-label="发布门禁检查">
      <div className="build-gate-bar">
        <strong>QA 验收</strong>
        <StatusDot meta={getQAStatusMeta(qa?.status)} />
        {qa?.status === "release_eligible" && <span>{qa.eligibleChannels?.map(formatChannelLabel).join("、")}</span>}
        {qa?.verifiedBy && <Typography.Text type="secondary">{qa.verifiedBy}</Typography.Text>}
        <div className="build-gate-actions">
          {qa && <Button type="text" size="small" aria-expanded={details} onClick={() => setDetails(!details)}>
            {details ? "收起详情" : "验收详情"}
          </Button>}
          {eligible && onEdit && <Button type="primary" size="small" onClick={onEdit}>
            {qa && qa.status !== "unverified" ? "修改验收" : "填写验收"}
          </Button>}
        </div>
      </div>
      {!eligible && <Typography.Text type="secondary">仅成功的候选构建可进行 QA 验收。</Typography.Text>}
      {eligible && !onEdit && <Typography.Text type="secondary">仅测试验收人员和管理员可修改验收结论。</Typography.Text>}
      {details && qa && (
        <dl className="gate-qa-details">
          <dt>验收时间</dt><dd>{qa.verifiedAt || "—"}</dd>
          <dt>{qa.status === "rejected" ? "拒绝原因" : "测试摘要"}</dt><dd>{qa.summary || "—"}</dd>
          <dt>测试报告</dt><dd>{qa.testReportUrl || "—"}</dd>
          <dt>已知问题</dt><dd>{qa.knownIssues || "—"}</dd>
        </dl>
      )}
      <div className="build-gate-bar">
        <Segmented<Channel> aria-label="候选门禁通道" size="small" value={channel} onChange={check}
          options={channels.map(value => ({ value, label: formatChannelLabel(value) }))} />
        {result && <StatusDot label={result.releaseReady ? "门禁通过" : blocked.length ? `${blocked.length} 项阻塞` : "门禁未通过"} tone={result.releaseReady ? "success" : "warning"} />}
        <div className="build-gate-actions">
          {passed.length > 0 && <Button size="small" type="link" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            {expanded ? "收起" : "查看"}已通过项（{passed.length}）
          </Button>}
          <Button className="gate-refresh" size="small" type="text" icon={<ReloadOutlined />} loading={loading} onClick={() => check(channel)}>复查</Button>
        </div>
      </div>
      {error ? <InlineNotice title={translateError(error)} /> : loading ? <Spin size="small" /> : checks.length ? (
          <div className="vela-gate-list" role="list" aria-label="门禁明细">
            {(expanded ? [...blocked, ...passed] : blocked).map(item => (
              <div className="vela-gate-row" data-blocked={item.status === "blocked"} role="listitem" key={item.id}>
                {item.status === "blocked" ? (
                  <span>{gateReason(item, qa, channel)}</span>
                ) : (
                  <StatusDot label={item.id === "release.qa-eligible" ? formatChannelLabel(channel) + " 通道 QA 验收" : item.title} tone="success" />
                )}
              </div>
            ))}
          </div>
      ) : <Typography.Text type="secondary">服务端尚未返回门禁检查项</Typography.Text>}
    </section>
  );
}
