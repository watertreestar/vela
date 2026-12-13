import { useEffect, useState, type ReactNode } from "react";
import { Button, Tooltip, type ButtonProps } from "antd";
import { CheckCircleOutlined, QuestionCircleOutlined } from "@ant-design/icons";
import {
  approveBuild,
  cancelBuild,
  getBuildAutomationRuns,
  getBuildExecutionGraph,
  getBuildLock,
  getBuildLogs,
  getBuildReleaseCheck,
  getBuildReproducibilityReport,
  listNotificationDeliveries,
  rejectBuild,
  retryBuild,
} from "../lib/api";
import { translateErrorDetail, translateUserAction } from "../lib/i18n";
import { gateReason } from "../lib/buildGate";
import { can, errorText, permissionDeniedTip, statusDescriptions, statusMeta } from "../lib/appPermissions";
import type {
  BuildActionContextInfo,
  BuildActionFn,
  BuildActionItem,
  BuildDetailData,
  ErrorValue,
  RunActionFn,
} from "../lib/appTypes";
import type { AuthState, BuildRecord, ComponentSource, ReleaseCheckResult } from "../types/vela";
import { InlineNotice } from "./InlineNotice";
import { StatusDot } from "./TablePrimitives";

export function Hint({ title, label = "查看说明" }: { title: string; label?: string }) {
  return (
    <Tooltip title={title}>
      <span className="vela-hint" role="img" tabIndex={0} aria-label={label}>
        <QuestionCircleOutlined />
      </span>
    </Tooltip>
  );
}

export function FieldLabel({ children, tip }: { children: ReactNode; tip?: string }) {
  return (
    <span className="vela-field-label">
      {children}
      {tip && <Hint title={tip} label="查看字段说明" />}
    </span>
  );
}

export function ContextNote(_props: { title?: string; tone?: string; children?: ReactNode }) {
  return null;
}

export function ErrorBanner({ error, onClose }: { error: ErrorValue; onClose: () => void; onLogin?: () => void }) {
  const [showDiagnostics, setShowDiagnostics] = useState(false);
  useEffect(() => {
    setShowDiagnostics(false);
  }, [error]);
  if (!error) return null;
  const isStructured = typeof error === "object";
  const structuredError = isStructured ? error : null;
  const isAuthRequired = structuredError?.code === "AUTH_REQUIRED" || structuredError?.status === 401;
  if (isAuthRequired) {
    return null;
  }
  const messageText = structuredError ? errorText(structuredError) : String(error);
  const action = structuredError ? translateUserAction(structuredError) : "";
  const details = structuredError && Array.isArray(structuredError.details) ? structuredError.details.map(translateErrorDetail) : [];
  const metadata = structuredError
    ? [
        structuredError.code,
        structuredError.retryable ? "可重试" : "不可自动重试",
        structuredError.requestId && `Request ${structuredError.requestId}`,
        structuredError.correlationId && `Correlation ${structuredError.correlationId}`,
      ].filter((item): item is string => Boolean(item))
    : [];
  const detailNode =
    action || details.length > 0 || (showDiagnostics && metadata.length > 0) ? (
      <span className="vela-error-inline-detail">
        {action && <span>{action}</span>}
        {details.map((detail, index) => (
          <span key={`${detail.code || detail.field || index}`}>
            {" · "}
            {detail.title || detail.field || "检查项"}
            {detail.message ? `：${detail.message}` : ""}
          </span>
        ))}
        {showDiagnostics &&
          metadata.map((item) => (
            <code key={item} className="vela-inline-notice-code" style={{ marginLeft: 6 }}>
              {item}
            </code>
          ))}
      </span>
    ) : undefined;
  return (
    <InlineNotice
      className="vela-alert vela-error-banner"
      tone={structuredError?.severity === "warning" ? "warning" : "error"}
      title={messageText}
      detail={detailNode}
      action={
        metadata.length > 0 ? (
          <Button
            type="link"
            size="small"
            style={{ paddingInline: 4, height: "auto" }}
            onClick={() => setShowDiagnostics((open) => !open)}
          >
            {showDiagnostics ? "收起详情" : "查看详情"}
          </Button>
        ) : undefined
      }
      onClose={onClose}
    />
  );
}

export interface GuardedButtonProps extends ButtonProps {
  auth: AuthState;
  permission: string;
}

export function GuardedButton({ auth, permission, title, children, ...props }: GuardedButtonProps) {
  const allowed = can(auth, permission);
  const tip = allowed ? title : permissionDeniedTip(permission);
  return (
    <Button {...props} disabled={!allowed || props.disabled} title={tip}>
      {children}
    </Button>
  );
}

export function buildStatus(build: BuildRecord | null | undefined) {
  const status = build?.status || "";
  const [label, color] = statusMeta[status] || [status || "未知", "default"];
  return <StatusDot label={label} color={color} tip={statusDescriptions[status] || "服务端返回的当前构建状态。"} />;
}

export function BuildLifecycle({ build }: { build: BuildRecord }) {
  const stages: ReadonlyArray<readonly [string, string, string]> = [
    ["pending_approval", "待审批", "构建快照已生成"],
    ["queued", "排队", "等待 Runner 领取"],
    ["running", "执行", "持续回传状态与日志"],
    ["succeeded", "候选完成", "制品已生成，QA 验收独立进行"],
  ];
  const indexByStatus = Object.fromEntries(stages.map((stage, index) => [stage[0], index]));
  const exceptional = ["failed", "rejected", "canceled"].includes(build.status);
  let current = indexByStatus[build.status] ?? 0;
  if (exceptional) {
    if (build.status === "rejected") current = 0;
    else if (build.runnerId || build.status === "failed") current = 2;
    else current = 1;
  }
  return (
    <ol className="vela-build-lifecycle" aria-label="构建生命周期">
      {stages.map(([key, label, detail], index) => {
        const state = exceptional && index === current ? "error" : index < current ? "done" : index === current ? "current" : "future";
        return (
          <li className={`is-${state}`} key={key}>
            <span>{state === "done" ? <CheckCircleOutlined /> : index + 1}</span>
            <div>
              <strong>{label}</strong>
              <small>{state === "error" ? statusMeta[build.status]?.[0] || build.status : detail}</small>
            </div>
          </li>
        );
      })}
    </ol>
  );
}

export function summaryReason(build?: BuildRecord | null) {
  const summary = build?.releaseCheckSummary;
  return gateReason(
    {
      id: summary?.firstBlockedId,
      reason: summary?.firstBlockedReason,
      title: summary?.firstBlockedTitle,
    },
    build?.qaQualification,
  );
}

export function releaseGateStatus(build: BuildRecord | null | undefined) {
  const summary = build?.releaseCheckSummary || {};
  if (summary.releaseReady || build?.releaseReady) {
    return (
      <StatusDot
        label="可发布"
        tone="success"
        tip="候选具备所检查通道的 QA 资格；正式发布还需发布单文案、封包与通道审批。"
      />
    );
  }
  if (build?.status !== "succeeded") return <StatusDot label="待完成构建" tone="default" />;
  const reason = summaryReason(build) || "打开详情查看服务端返回的阻塞项。";
  return <StatusDot label={`${summary.blockingCount || 1} 项阻塞`} tone="warning" tip={reason} />;
}

export function buildActionItems(
  build: BuildRecord | null | undefined,
  runAction: RunActionFn,
  busy: boolean,
): BuildActionItem[] {
  if (!build) return [];
  if (build.kind === "release_repackage") return [];
  const running = Boolean(busy);
  const action = (
    key: string,
    label: string,
    fn: BuildActionFn,
    permission: string,
    danger = false,
    disabled = false,
  ): BuildActionItem => ({
    key,
    label,
    permission,
    danger,
    disabled: running || disabled,
    onClick: () => {
      void runAction(build, label, fn, permission, danger);
    },
  });
  switch (build.status) {
    case "pending_approval":
      return [
        action("approve", "审批通过", approveBuild, "build.approve"),
        action("reject", "拒绝", rejectBuild, "build.reject", true),
        action("cancel", "取消", cancelBuild, "build.cancel", true),
      ];
    case "queued":
    case "running":
      return [action("cancel", "取消", cancelBuild, "build.cancel", true)];
    case "succeeded":
      return [];
    case "failed":
    case "canceled":
      return [action("retry", "重试", retryBuild, "build.retry")];
    default:
      return [];
  }
}

export function buildActionContext(
  build: BuildRecord | null | undefined,
  release: Partial<ReleaseCheckResult> = {},
  releaseReady = false,
  loading = false,
): BuildActionContextInfo {
  const blocked = release.checks?.find((item) => item.status === "blocked");
  switch (build?.status) {
    case "pending_approval":
      return {
        tone: "attention",
        label: "下一步：审批",
        title: "核对锁定输入并决定是否进入队列",
        description: "审批通过后，构建会提交给调度器；拒绝与取消会保留当前构建快照和审计记录。",
      };
    case "queued":
      return {
        tone: "active",
        label: "正在等待 Runner",
        title: "构建已进入执行队列",
        description: "当前无需人工推进。可以继续查看锁定输入，必要时取消本次构建。",
      };
    case "running":
      return {
        tone: "active",
        label: "正在执行",
        title: "Runner 正在执行构建",
        description: "日志与状态由 Runner 持续回传。只有确认无需继续时才取消构建。",
      };
    case "succeeded": {
      if (build.kind === "release_repackage") {
        return { tone: "ready", label: "封包完成", title: "查看产品发布单", description: "请核对平台封包和冒烟测试结果。" };
      }
      if (loading) {
        return { tone: "active", label: "构建成功", title: "正在检查 Stable 发布门禁", description: "" };
      }
      if (releaseReady) {
        return { tone: "ready", label: "门禁通过", title: "可绑定到 Stable 发布单", description: "在产品发布单中选择目标平台，绑定此构建。" };
      }
      const qa = build.qaQualification;
      const reason = blocked ? gateReason(blocked, qa) : summaryReason(build);
      const qaBlocked = (blocked?.id ?? build.releaseCheckSummary?.firstBlockedId) === "release.qa-eligible";
      if (qaBlocked) {
        const rejected = qa?.status === "rejected";
        return {
          tone: rejected ? "blocked" : "attention",
          label: "构建成功",
          title: reason || "Stable 通道待验收",
          description: rejected ? "请先查看验收意见，处理问题后再申请复验。" : "请由测试验收人员或管理员核对测试结果，选择允许发布的通道。",
        };
      }
      return {
        tone: "attention",
        label: "构建成功",
        title: reason ? "Stable 发布门禁未通过" : "待确认 Stable 发布门禁",
        description: reason || "请查看发布门禁的检查结果。",
      };
    }
    case "failed":
      return {
        tone: "blocked",
        label: "下一步：恢复",
        title: "查看失败日志后重试",
        description: "重试会创建新的执行尝试，并继续沿用当前构建的锁定输入。",
      };
    case "canceled":
      return {
        tone: "attention",
        label: "下一步：恢复",
        title: "确认取消原因后重新排队",
        description: "重试会保留当前构建快照，并开始新的执行尝试。",
      };
    case "rejected":
      return {
        tone: "blocked",
        label: "审批已结束",
        title: "构建未进入执行队列",
        description: "查看锁定输入与审计记录；如需调整配置，请创建新的构建请求。",
      };
    default:
      return {
        tone: "neutral",
        label: "构建上下文",
        title: "查看构建状态与锁定证据",
        description: "操作可用性以服务端状态和当前角色权限为准。",
      };
  }
}

export async function loadBuildDetail(id: string): Promise<BuildDetailData> {
  const [automationRuns, deliveries, graph, logs, lock, release, reproducibility] = await Promise.all([
    getBuildAutomationRuns(id),
    listNotificationDeliveries({ buildId: id, limit: 50 }),
    getBuildExecutionGraph(id),
    getBuildLogs(id),
    getBuildLock(id),
    getBuildReleaseCheck(id),
    getBuildReproducibilityReport(id),
  ]);
  return { automationRuns, deliveries, graph, logs, lock, release, reproducibility };
}

export function emptyBuildDetail(): BuildDetailData {
  return {
    automationRuns: null,
    deliveries: [],
    graph: null,
    logs: [],
    lock: null,
    release: null,
    reproducibility: null,
  };
}

export function componentSourceLabel(source?: ComponentSource): string {
  const labels: Record<string, string> = {
    managed: "平台托管来源",
    "artifact-repository": "制品仓库",
    "gitlab-package": "GitLab Package",
    "gitlab-job-artifact": "GitLab Job Artifact",
    "gitlab-container-image": "GitLab Container Image",
    "oci-image": "OCI 镜像",
    "manual-upload": "上传文件",
    "fixed-url": "固定链接",
    "previous-build": "历史构建",
  };
  return (source?.kind && labels[source.kind]) || "产品默认";
}
