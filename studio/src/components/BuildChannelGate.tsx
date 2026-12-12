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

import { GateSteps } from "./BuildQAQualification";
import type { ReleaseChannel as Channel } from "../lib/releaseApi";
const channels: Channel[] = ["stable", "rc", "beta"];

interface GateProps {
  build: BuildRecord;
  initial: ReleaseCheckResult | null;
  channel: Channel;
  onChannel: (channel: Channel) => void;
  onRelease?: () => void;
  onEdit?: (rejectOnly: boolean) => void;
  onStableCheck: (result: ReleaseCheckResult) => void;
}

export function BuildChannelGate({ build, initial, channel, onChannel, onRelease, onEdit, onStableCheck }: GateProps) {
  const [result, setResult] = useState(channel === "stable" ? initial : null);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [loading, setLoading] = useState(channel !== "stable");
  const [expanded, setExpanded] = useState(false);
  const [details, setDetails] = useState(false);
  const [refresh, setRefresh] = useState(channel === "stable" ? 0 : 1);
  const qa = build.qaQualification;
  const checks = result?.checks || [];
  const blocked = checks.filter(item => item.status === "blocked");
  const passed = checks.filter(item => item.status !== "blocked");
  const eligible = build.status === "succeeded" && build.kind !== "release_repackage";

  const target = formatChannelLabel(channel);
  const hasIssue = !result?.releaseReady && (!blocked.length || blocked.some(item => item.id !== "release.qa-eligible"));
  const fixed = !!build.version && build.version.toLowerCase() !== "latest" && /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/.test(build.version);
  const ready = result?.releaseReady && fixed;
  const rejected = qa?.status === "rejected";
  const canReview = eligible && !!onEdit && !result?.releaseReady;
  const pendingQA = !qa || qa.status === "unverified";
  const onlyQA = pendingQA && blocked.length === 1 && !hasIssue;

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
    onChannel(next);
    setExpanded(false);
    setLoading(true);
    setResult(null);
    setError(null);
    setRefresh(count => count + 1);
  }

  return (
    <section className="build-gate" aria-label="发布门禁检查">
      {canReview && <GateSteps current={0} />}
      {!pendingQA && <div className="build-gate-bar">
        <strong>上次验收</strong>
        <StatusDot meta={getQAStatusMeta(qa?.status)} />
        {qa?.status === "release_eligible" && <span>{qa.eligibleChannels?.map(formatChannelLabel).join("、")}</span>}
        {qa?.verifiedBy && <Typography.Text type="secondary">{qa.verifiedBy}</Typography.Text>}
        <div className="build-gate-actions">
          {qa && <Button type="text" size="small" aria-expanded={details} onClick={() => setDetails(!details)}>
            {details ? "收起详情" : "验收详情"}
          </Button>}
        </div>
      </div>}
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
        <strong>目标通道</strong>
        <Segmented<Channel> aria-label="候选门禁通道" size="small" value={channel} onChange={check}
          options={channels.map(value => ({ value, label: formatChannelLabel(value) }))} />
        {result && <StatusDot label={result.releaseReady ? "门禁通过" : onlyQA ? "待 QA 验收" : blocked.length ? `${blocked.length} 项阻塞` : "门禁未通过"} tone={result.releaseReady ? "success" : "warning"} />}
        <div className="build-gate-actions">
          {passed.length > 0 && <Button size="small" type="link" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            {expanded ? "收起" : "查看"}已通过项（{passed.length}）
          </Button>}
          <Button className="gate-refresh" size="small" type="text" icon={<ReloadOutlined />} loading={loading} onClick={() => check(channel)}>复查</Button>
        </div>
      </div>
      {qa?.status === "rejected" && qa.summary && !details && <Typography.Text type="secondary" ellipsis={{ tooltip: qa.summary }}>上次未通过原因 · {qa.summary}</Typography.Text>}
      {error ? <InlineNotice title={translateError(error)} /> : loading ? <Spin size="small" /> : checks.length ? (
          <div className="vela-gate-list" role="list" aria-label="门禁明细">
            {(expanded ? [...blocked, ...passed] : onlyQA ? [] : blocked).map(item => (
              <div className="vela-gate-row" data-blocked={item.status === "blocked"} role="listitem" key={item.id}>
                {item.status === "blocked" ? (
                  <span>{gateReason(item, qa, channel)}</span>
                ) : (
                  <StatusDot label={item.id === "release.qa-eligible" ? formatChannelLabel(channel) + " 通道 QA 验收" : item.title} tone="success" />
                )}
              </div>
            ))}
          </div>
      ) : !result?.releaseReady && <Typography.Text type="secondary">服务端尚未返回门禁检查项</Typography.Text>}
      {eligible && result && <div className="gate-next">
        <Typography.Text aria-live="polite">
          {ready ? `在产品发布单中选择 ${build.version}、${target}，再为 ${build.target} 绑定此构建。`
            : result.releaseReady ? "此版本无法绑定发布单，请使用固定版本重新构建。"
            : hasIssue ? "请先处理阻塞项，再复查此通道。"
            : rejected ? "请先处理上次验收提出的问题，完成复测后再验收。"
            : onEdit ? `${target} 的其他检查已通过，请根据测试结果决定是否放行。` : "请等待 QA 验收。"}
        </Typography.Text>
        <div className="build-gate-actions">
          {onEdit && !(hasIssue && rejected) && <Button size="small" type={result.releaseReady || hasIssue ? "default" : "primary"}
            onClick={() => onEdit(hasIssue)}>
            {hasIssue ? qa?.status === "release_eligible" ? "撤销资格" : "记录拒绝" : result.releaseReady ? "修改验收" : "填写验收"}
          </Button>}
          {ready && onRelease && <Button type="primary" size="small" onClick={onRelease}>前往产品发布单</Button>}
        </div>
      </div>}
    </section>
  );
}
