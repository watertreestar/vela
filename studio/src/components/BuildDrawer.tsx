import { useEffect, useRef, useState } from "react";
import { Button, Descriptions, Drawer, Space, Spin, Table, Tabs, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { DownloadOutlined, ReloadOutlined } from "@ant-design/icons";
import { exportBuildReleaseEvidenceArchive } from "../lib/api";
import { can, downloadJson, when } from "../lib/appPermissions";
import type { BuildDetailData, DetailTabKey, ErrorValue, RunActionFn } from "../lib/appTypes";
import type { ReleaseChannel } from "../lib/releaseApi";
import { canReleaseAction } from "../lib/releasePermissions";
import { formatProfileLabel, formatRuntimeLabel, formatTargetLabel, getPipelineStatusMeta } from "../lib/statusLabels";
import type { AuthState, AutomationNodeRun, BuildRecord, ReleaseCheckResult, ResolvedComponent, ResolvedConfigFile } from "../types/vela";
import { BuildChannelGate } from "./BuildChannelGate";
import { buildActionContext, buildActionItems, BuildLifecycle, buildStatus, ContextNote, ErrorBanner } from "./BuildCommon";
import { BuildExecutionGraph } from "./BuildExecutionGraph";
import { BuildQAQualification } from "./BuildQAQualification";
import { JsonCodeBlock } from "./JsonEditor";
import { LogPanel } from "./OperationsViews";
import { ScrollArea } from "./ScrollArea";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";

const { Title, Text } = Typography;

export interface BuildDrawerProps {
  build: BuildRecord | null;
  data: BuildDetailData;
  open: boolean;
  gateChannel: ReleaseChannel;
  setGateChannel: (channel: ReleaseChannel) => void;
  activeTab: DetailTabKey;
  onTabChange: (tab: string) => void;
  onClose: () => void;
  onDownload: (build: BuildRecord) => Promise<void>;
  runAction: RunActionFn;
  auth: AuthState;
  busy: string;
  loading: boolean;
  error: ErrorValue;
  onRetry: () => void;
  onDismissError: () => void;
  onExecuteAutomationNode: (build: BuildRecord, node: AutomationNodeRun) => Promise<void>;
  onRelease: () => void;
  onStableCheck: (result: ReleaseCheckResult) => void;
  onQASaved: (build: BuildRecord) => Promise<void>;
}

export function BuildDrawer({
  build,
  data,
  open,
  gateChannel,
  setGateChannel,
  activeTab,
  onTabChange,
  onClose,
  onDownload,
  runAction,
  auth,
  busy,
  loading,
  error,
  onRetry,
  onDismissError,
  onExecuteAutomationNode,
  onQASaved,
  onStableCheck,
  onRelease,
}: BuildDrawerProps) {
  const release: Partial<ReleaseCheckResult> = data.release || {};
  const releaseReady = Boolean(release.releaseReady ?? build?.releaseCheckSummary?.releaseReady ?? build?.releaseReady);
  const gatePanel = useRef<HTMLDivElement>(null);
  const showGate = build?.status === "succeeded" && build.kind !== "release_repackage" && activeTab !== "release" && !loading && !releaseReady;
  const context = buildActionContext(build, release, releaseReady, loading);
  const actions = buildActionItems(build, runAction, Boolean(busy));
  const primaryKeys: Record<string, true> = { approve: true, retry: true };
  const [editingQA, setEditingQA] = useState(false);
  const [rejectOnly, setRejectOnly] = useState(false);
  useEffect(() => {
    setEditingQA(false);
  }, [build?.id, open]);
  const mayQualify = canReleaseAction(auth, "qualify") && build?.status === "succeeded" && build.kind !== "release_repackage";
  const qaShortcut = mayQualify && release.checks?.find((item) => item.status === "blocked")?.id === "release.qa-eligible";

  const automationColumns: ColumnsType<AutomationNodeRun> = [
    {
      title: "节点",
      render: (_value, node) => (
        <div>
          <Text strong>{node.name || node.nodeId}</Text>
          <Text type="secondary">{node.kind}</Text>
        </div>
      ),
    },
    {
      title: "状态",
      render: (_value, node) => (
        <StatusDot
          label={node.status}
          tone={
            node.status === "succeeded"
              ? "success"
              : node.status === "failed"
                ? "error"
                : node.status === "blocked"
                  ? "warning"
                  : node.status === "pending"
                    ? "default"
                    : "processing"
          }
        />
      ),
    },
    { title: "开始", dataIndex: "startedAt", render: (value?: string) => <span className="vela-num-cell">{when(value)}</span> },
    { title: "完成", dataIndex: "completedAt", render: (value?: string) => <span className="vela-num-cell">{when(value)}</span> },
    { title: "说明", dataIndex: "error", render: (value?: string) => value || "—" },
    {
      title: "外部状态",
      render: (_value, node) =>
        node.metadata?.pipelineStatus ? (
          <Space direction="vertical" size={2}>
            <StatusDot meta={getPipelineStatusMeta(node.metadata.pipelineStatus)} />
            {node.metadata.pipelineURL ? (
              <a href={node.metadata.pipelineURL} target="_blank" rel="noreferrer">
                流水线 #{node.metadata.pipelineId || "—"}
              </a>
            ) : (
              <Text type="secondary">流水线 #{node.metadata.pipelineId || "—"}</Text>
            )}
          </Space>
        ) : (
          "—"
        ),
    },
    {
      title: "投递",
      render: (_value, node) => {
        const delivery = (data.deliveries || []).find((item) => item.automationNodeId === node.nodeId);
        return delivery ? (
          <Space direction="vertical" size={2}>
            <StatusDot
              label={delivery.status === "sent" ? "已送达" : delivery.status === "failed" ? "投递失败" : delivery.status === "pending" ? "待投递" : delivery.status}
              tone={delivery.status === "sent" ? "success" : delivery.status === "failed" ? "error" : "processing"}
            />
            <Text type="secondary">
              第 {delivery.attempt || 0} 次
              {delivery.httpStatus ? ` · HTTP ${delivery.httpStatus}` : ""}
            </Text>
          </Space>
        ) : (
          "—"
        );
      },
    },
    {
      title: "操作",
      align: "right",
      render: (_value, node) =>
        build && ["notify", "webhook", "dingtalk_notify", "gitlab_pipeline_trigger"].includes(node.kind) && ["pending", "ready"].includes(node.status) ? (
          <span className="vela-table-actions">
            <Button
              type="text"
              size="small"
              disabled={!can(auth, "build.approve")}
              loading={busy === `automation-${build.id}-${node.nodeId}`}
              onClick={() => void onExecuteAutomationNode(build, node)}
            >
              {node.kind === "gitlab_pipeline_trigger" ? "触发流水线" : "执行通知"}
            </Button>
          </span>
        ) : (
          "—"
        ),
    },
  ];

  const lockedComponentColumns: ColumnsType<ResolvedComponent> = [
    {
      title: "组件 / 版本",
      render: (_value, item) => (
        <PrimaryCell
          title={item.id}
          badge={item.type ? <SubtleChip>{item.type}</SubtleChip> : undefined}
          subtitle={item.version || "—"}
          monoSubtitle
        />
      ),
    },
    {
      title: "包内落盘",
      render: (_value, item) =>
        item.targetPath || item.extract ? (
          <Space size={4} wrap>
            <MonoText>{item.targetPath || `components/${item.id}`}</MonoText>
            {item.extract && <SubtleChip tone="info">自动解压</SubtleChip>}
          </Space>
        ) : (
          <Text type="secondary">默认 components/</Text>
        ),
    },
    { title: "制品地址", dataIndex: "uri", render: (v?: string) => <MonoText>{v || "—"}</MonoText> },
    { title: "SHA-256", dataIndex: "sha256", render: (v?: string) => <MonoText className="vela-digest">{v || "—"}</MonoText> },
  ];

  const lockedConfigFiles = data.lock?.configFiles || [];
  const lockedConfigColumns: ColumnsType<ResolvedConfigFile> = [
    {
      title: "文件路径",
      dataIndex: "path",
      render: (filePath: string, item) => (
        <PrimaryCell
          title={<MonoText>{filePath}</MonoText>}
          subtitle={item.sourceScopeName ? `${item.sourceScope} (${item.sourceScopeName})` : item.sourceScope}
        />
      ),
    },
    {
      title: "模板渲染",
      width: 100,
      render: (_value, item) => <SubtleChip>{item.renderTemplate ? "已渲染" : "原文"}</SubtleChip>,
    },
    {
      title: "SHA-256",
      dataIndex: "sha256",
      render: (value?: string) => <MonoText className="vela-digest">{value || "—"}</MonoText>,
    },
  ];

  const tabs = build
    ? [
        { key: "graph", label: "运行图", children: <BuildExecutionGraph graph={data.graph} build={build} /> },
        {
          key: "automation",
          label: "流程运行",
          children: (
            <TableCard>
              <Table<AutomationNodeRun>
                size="small"
                rowKey="nodeId"
                pagination={false}
                dataSource={data.automationRuns?.nodes || []}
                locale={{ emptyText: "此 Build 创建时没有固定工作流" }}
                columns={automationColumns}
              />
            </TableCard>
          ),
        },
        { key: "logs", label: "日志", children: <LogPanel key={build.id} build={build} data={data} logsOnly visible={open && activeTab === "logs"} /> },
        {
          key: "release",
          label: "发布门禁",
          children: (
            <div ref={gatePanel} tabIndex={-1}>
              <div hidden={editingQA && mayQualify}>
                <BuildChannelGate
                  key={build.id}
                  build={build}
                  initial={data.release}
                  onStableCheck={onStableCheck}
                  channel={gateChannel}
                  onChannel={setGateChannel}
                  onRelease={canReleaseAction(auth, "bind") ? onRelease : undefined}
                  onEdit={
                    mayQualify
                      ? (only) => {
                          setRejectOnly(only);
                          setEditingQA(true);
                        }
                      : undefined
                  }
                />
              </div>
              {editingQA && mayQualify && (
                <BuildQAQualification
                  key={build.id}
                  build={build}
                  auth={auth}
                  channel={gateChannel}
                  rejectOnly={rejectOnly}
                  onCancel={() => setEditingQA(false)}
                  onSaved={async (updated) => {
                    await onQASaved(updated);
                    setEditingQA(false);
                  }}
                />
              )}
            </div>
          ),
        },
        {
          key: "components",
          label: "组件锁定",
          children: (
            <TableCard>
              <Table<ResolvedComponent>
                size="small"
                rowKey={(item) => item.id}
                dataSource={data.lock?.components || []}
                pagination={false}
                columns={lockedComponentColumns}
              />
            </TableCard>
          ),
        },
        ...(lockedConfigFiles.length > 0
          ? [
              {
                key: "configFiles",
                label: `配置文件 ${lockedConfigFiles.length}`,
                children: (
                  <TableCard>
                    <Table<ResolvedConfigFile>
                      size="small"
                      rowKey="path"
                      dataSource={lockedConfigFiles}
                      pagination={false}
                      columns={lockedConfigColumns}
                      expandable={{
                        expandedRowRender: (item) => <pre className="vela-code">{item.content}</pre>,
                      }}
                    />
                  </TableCard>
                ),
              },
            ]
          : []),
        {
          key: "workloads",
          label: `工作负载 ${data.lock?.workloads?.length || 0}`,
          children: (
            <div className="vela-locked-workloads">
              {(data.lock?.workloads || []).map((workload) => (
                <div key={workload.id}>
                  <Tag>{formatRuntimeLabel(workload.runtime)}</Tag>
                  <div>
                    <Text strong>{workload.id}</Text>
                    <Text type="secondary">
                      {workload.component} / {workload.module} / {workload.enabled === false ? "未启用" : "已锁定"}
                    </Text>
                  </div>
                </div>
              ))}
            </div>
          ),
        },
        {
          key: "config",
          label: "最终配置",
          children: <JsonCodeBlock value={build.finalConfig || data.lock?.config || {}} label="最终配置 JSON" />,
        },
        {
          key: "lock",
          label: "构建快照",
          children: (
            <div>
              <ContextNote title="不可变构建输入" tone="secure">
                下载、复现和发布证据都应关联这份构建快照，而不是读取当前产品配置。
              </ContextNote>
              <JsonCodeBlock value={data.lock} label="构建快照 JSON" />
            </div>
          ),
        },
        { key: "repro", label: "可复现报告", children: <JsonCodeBlock value={data.reproducibility} label="可复现报告 JSON" /> },
        {
          key: "evidence",
          label: "证据",
          children: (
            <div className="vela-evidence-action">
              <Text>导出包含门禁、锁定配置和可复现报告的发布证据。</Text>
              <Button
                type="primary"
                onClick={() =>
                  void exportBuildReleaseEvidenceArchive(build.id).then((value) => downloadJson(value, `${build.id}-evidence.json`))
                }
              >
                导出发布证据
              </Button>
            </div>
          ),
        },
      ]
    : [];

  return (
    <Drawer
      className="vela-build-drawer"
      title="构建详情"
      width="min(920px, 100vw)"
      open={open}
      onClose={() => onClose()}
      extra={
        build && (
          <Button icon={<DownloadOutlined />} disabled={!build.downloadUrl && !build.artifactUri} onClick={() => void onDownload(build)}>
            下载制品
          </Button>
        )
      }
    >
      <ScrollArea resetKey={build?.id} label="构建详情内容">
        {build && (
          <>
            <section className="vela-drawer-summary">
              <div>
                <Space>
                  {buildStatus(build)}
                  <Title level={2}>{build.id}</Title>
                </Space>
                <Text type="secondary">
                  {build.productId} / {build.version || "—"}
                </Text>
              </div>
              {!(activeTab === "release" && build.status === "succeeded") && (
                <section className={`vela-drawer-command is-${context.tone}`} aria-label="构建下一步">
                  <div className="vela-drawer-command-copy">
                    <Text className="vela-drawer-command-label">{context.label}</Text>
                    <Title level={3}>{context.title}</Title>
                    <Text type="secondary">{context.description}</Text>
                  </div>
                  {(showGate || actions.length > 0) && (
                    <div className="vela-drawer-actions" aria-label="构建操作">
                      {showGate && (
                        <Button
                          size="small"
                          type="primary"
                          onClick={() => {
                            onTabChange("release");
                            requestAnimationFrame(() => {
                              gatePanel.current?.focus({ preventScroll: true });
                              gatePanel.current?.scrollIntoView({ block: "nearest" });
                            });
                          }}
                        >
                          {qaShortcut ? "前往 QA 验收" : "查看发布门禁"}
                        </Button>
                      )}
                      {actions.map((item) => {
                        const allowed = can(auth, item.permission);
                        const title = !allowed ? "当前角色没有执行此操作的权限" : undefined;
                        return (
                          <Tooltip key={item.key} title={title}>
                            <span>
                              <Button
                                size="small"
                                type={primaryKeys[item.key] ? "primary" : "default"}
                                danger={item.danger}
                                disabled={item.disabled || !allowed}
                                loading={busy === `${item.label}-${build.id}`}
                                onClick={item.onClick}
                              >
                                {item.label}
                              </Button>
                            </span>
                          </Tooltip>
                        );
                      })}
                    </div>
                  )}
                </section>
              )}
              <Descriptions column={2} size="small">
                <Descriptions.Item label="构建 ID">{build.id}</Descriptions.Item>
                <Descriptions.Item label="目标 / 环境">
                  {formatTargetLabel(build.target)} / {formatProfileLabel(build.profile)}
                </Descriptions.Item>
                <Descriptions.Item label="Runner">{build.runnerId || "尚未分配"}</Descriptions.Item>
                <Descriptions.Item label="更新时间">{when(build.updatedAt)}</Descriptions.Item>
                <Descriptions.Item label="执行尝试">第 {build.attempt || 1} 次</Descriptions.Item>
                <Descriptions.Item label="Nomad 任务">{build.nomadJobId || "尚未调度"}</Descriptions.Item>
                {build.target === "windows" && (
                  <Descriptions.Item label="Windows 代码签名">
                    {build.windowsSigningStatus === "signed" || build.windowsSigningApplied ? (
                      <Tag color="success">已签名</Tag>
                    ) : build.windowsSigningStatus === "pending" ? (
                      <Tag color="processing">待签名</Tag>
                    ) : build.windowsSigningStatus === "skipped" ? (
                      <Tag>未签名（已跳过）</Tag>
                    ) : (
                      <Tag color="warning">未签名</Tag>
                    )}
                  </Descriptions.Item>
                )}
              </Descriptions>
              <BuildLifecycle build={build} />
              <ContextNote title="详情以构建快照为准" tone="secure">
                构建创建后，锁定配置不会被之后的产品配置、环境配置或客户覆盖修改。界面中的最终配置用于阅读，构建快照才是复现依据。
              </ContextNote>
            </section>
            {error ? (
              <div className="vela-drawer-load-state">
                <ErrorBanner error={error} onClose={onDismissError} />
                <Button icon={<ReloadOutlined />} onClick={onRetry}>
                  重试加载详情
                </Button>
              </div>
            ) : loading ? (
              <div className="vela-drawer-load-state" role="status" aria-label="加载构建上下文">
                <Spin />
                <Text type="secondary">加载构建上下文</Text>
              </div>
            ) : (
              <Tabs className="vela-detail-tabs" activeKey={activeTab} onChange={onTabChange} items={tabs} />
            )}
          </>
        )}
      </ScrollArea>
    </Drawer>
  );
}
