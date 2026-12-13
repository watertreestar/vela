import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  Badge,
  Button,
  Descriptions,
  Drawer,
  Empty,
  Form,
  Grid,
  Input,
  Select,
  Space,
  Spin,
  Table,
  Tabs,
  Tooltip,
  Typography,
  Upload,
  type BadgeProps,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import { DownloadOutlined, ReloadOutlined, UploadOutlined } from "@ant-design/icons";
import {
  API_URL,
  downloadFile,
  exportAuditArchive,
  exportBuildReleaseEvidenceArchive,
  followBuildLogs,
  getBuildLock,
  getBuildLogs,
  getBuildReleaseCheck,
  getBuildReproducibilityReport,
  LogAccessError,
} from "../lib/api";
import { can, downloadJson, formatBytes, stripAnsi, toErrorValue, when } from "../lib/appPermissions";
import type { AuditFilterState, AuditSectionProps, ErrorValue, InspectOptions, LogsData, PageProps, RouteSyncOptions } from "../lib/appTypes";
import { formatProfileLabel, formatTargetLabel } from "../lib/statusLabels";
import type { AuditEvent, BuildLock, BuildLogEntry, BuildRecord, JSONObject, ReleaseCheckResult, RunnerStatus, UploadRecord } from "../types/vela";
import { buildStatus, ContextNote, ErrorBanner, FieldLabel } from "./BuildCommon";
import { FlowSteps } from "./FlowSteps";
import { InlineNotice } from "./InlineNotice";
import { asJson, JsonCodeBlock } from "./JsonEditor";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";

const { Title, Text } = Typography;

export function RunnerTable({
  runners,
  builds,
  inspect,
}: {
  runners: RunnerStatus[];
  builds: BuildRecord[];
  inspect: (build: BuildRecord, options?: InspectOptions) => Promise<void>;
}) {
  const runnerMeta: Record<string, [BadgeProps["status"], string, string]> = {
    busy: ["processing", "忙碌", "Runner 正在执行构建。"],
    online: ["success", "在线", "Runner 最近有活动，但未明确声明为空闲。"],
    idle: ["success", "空闲", "Runner 在线且当前没有运行构建。"],
    stale: ["warning", "心跳过期", "Runner 最近有记录，但心跳已超过服务端新鲜度阈值。"],
    offline: ["error", "离线", "Runner 已被服务端判定为离线。"],
    unknown: ["default", "未知", "服务端尚不能确认 Runner 当前状态。"],
  };
  const idOf = (runner: RunnerStatus) => runner.runnerId || runner.id || "unknown-runner";
  const [filter, setFilter] = useState("all");
  const metrics = [
    { key: "all", label: "已发现", matches: () => true },
    { key: "available", label: "可用", matches: (r: RunnerStatus) => ["online", "idle"].includes(r.status) },
    { key: "busy", label: "忙碌", matches: (r: RunnerStatus) => r.status === "busy" || Number(r.runningBuilds) > 0 },
    { key: "attention", label: "需关注", matches: (r: RunnerStatus) => ["stale", "offline", "unknown"].includes(r.status) },
  ];
  const selected = metrics.find((item) => item.key === filter);
  const visible = selected ? runners.filter(selected.matches) : runners;
  const columns: ColumnsType<RunnerStatus> = [
    {
      title: "Runner",
      render: (_value, runner) => (
        <PrimaryCell
          title={idOf(runner)}
          subtitle={runner.target || runner.name || runner.hostname || "未声明目标"}
          monoSubtitle
        />
      ),
    },
    {
      title: <FieldLabel tip="状态由后端根据 Build、日志和心跳派生；浏览器不会直接调用内部 Runner 协议。">状态</FieldLabel>,
      dataIndex: "status",
      width: 120,
      render: (value = "unknown") => {
        const [status, label, tip] = runnerMeta[value] || runnerMeta.unknown;
        return <StatusDot label={label} color={status} tip={tip} />;
      },
    },
    {
      title: "当前构建",
      render: (_value, runner) => {
        const runnerId = idOf(runner);
        const buildId =
          runner.currentBuildId || builds.find((item) => item.runnerId === runnerId && ["queued", "running"].includes(item.status))?.id;
        const build = builds.find((item) => item.id === buildId);
        return buildId ? (
          <Button type="link" size="small" style={{ paddingInline: 0 }} onClick={() => build && void inspect(build)}>
            <MonoText>{buildId}</MonoText>
          </Button>
        ) : (
          <Text type="secondary">无运行任务</Text>
        );
      },
    },
    {
      title: "运行统计",
      render: (_value, runner) => (
        <Space size={12} className="vela-num-cell">
          <Tooltip title="当前运行构建">
            <span>运行 {runner.runningBuilds ?? (runner.status === "busy" ? 1 : 0)}</span>
          </Tooltip>
          <Tooltip title="历史完成构建">
            <span>完成 {runner.completedBuilds ?? "—"}</span>
          </Tooltip>
          <Tooltip title="历史失败构建">
            <span>失败 {runner.failedBuilds ?? "—"}</span>
          </Tooltip>
        </Space>
      ),
    },
    {
      title: <FieldLabel tip="心跳只反映 Runner 上报时间；平台依赖健康需要结合调度与构建结果判断。">最后心跳</FieldLabel>,
      dataIndex: "lastHeartbeatAt",
      align: "right",
      render: (value: string | undefined, runner) => (
        <Tooltip title={runner.recentMessages?.at?.(-1)?.message || "没有最近消息摘要"}>
          <span className="vela-num-cell">{when(value)}</span>
        </Tooltip>
      ),
    },
  ];
  return (
    <div className="vela-resource-page">
      <ContextNote title="Runner 是只读运行态">此页面展示服务端派生状态；浏览器不会领取任务、发送心跳或直接控制 Nomad。</ContextNote>
      <section className="runner-summary" aria-label="Runner 概览">
        {metrics.map(({ key, label, matches }) => {
          const count = runners.filter(matches).length;
          return (
            <Button
              type="text"
              key={key}
              aria-pressed={filter === key}
              aria-controls="runner-records"
              data-alert={key === "attention" && count > 0}
              onClick={() => setFilter(key)}
            >
              <span>{label}</span>
              <strong>{count}</strong>
              <span className="runner-share" aria-hidden="true">
                <span style={{ width: `${runners.length ? (count / runners.length) * 100 : 0}%` }} />
              </span>
            </Button>
          );
        })}
      </section>
      <div className="vela-table-surface" id="runner-records">
        <Table<RunnerStatus>
          size="small"
          rowKey={idOf}
          dataSource={visible}
          columns={columns}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={runners.length ? "此状态下暂无节点" : "还没有 Runner 状态；Runner 开始上报后会在这里出现"}
              />
            ),
          }}
          pagination={false}
        />
      </div>
    </div>
  );
}

export function Uploads({ uploads, upload, auth }: Pick<PageProps, "uploads" | "upload" | "auth">) {
  const compact = Grid.useBreakpoint().xs;
  const [policy, setPolicy] = useState("platform");
  const [retention, setRetention] = useState<number | string>(30);
  const [purpose, setPurpose] = useState("manual-upload");
  const [uploadOpen, setUploadOpen] = useState(false);
  const [file, setFile] = useState<File>();
  const [sending, setSending] = useState(false);
  const [uploadFailed, setUploadFailed] = useState(false);
  const validRetention = retention !== "" && Number.isInteger(Number(retention)) && Number(retention) >= 0 && Number(retention) <= 3650;
  function closeUpload() {
    setUploadOpen(false);
    setFile(undefined);
    setUploadFailed(false);
    setPolicy("platform");
    setRetention(30);
    setPurpose("manual-upload");
  }
  async function doUpload() {
    if (!file || sending || !validRetention || !can(auth, "upload.write")) return;
    setSending(true);
    try {
      const saved = await upload(file, "", { downloadPolicy: policy, retentionDays: retention, purpose });
      if (saved) closeUpload();
      else setUploadFailed(true);
    } finally {
      setSending(false);
    }
  }
  const policyMeta: Record<string, [string, string]> = {
    public: ["公开", "允许匿名下载；仅在明确需要公开分发时使用。"],
    platform: ["平台内", "需要 viewer 或更高角色。"],
    restricted: ["受限", "需要 operator 或管理员角色。"],
  };
  const renderRetention = (record: UploadRecord) => {
    if (record.retentionStatus === "expired") {
      return <StatusDot label="已过期" tone="error" tip="下载接口会返回 410 ARTIFACT_EXPIRED。" />;
    }
    if (record.retentionStatus === "held") {
      return <StatusDot label="保留保护中" tone="info" tip="该制品仍被引用，当前不会按到期时间清理。" />;
    }
    if (record.retentionStatus === "permanent") {
      return <StatusDot label="永久" tone="info" tip="该记录没有到期时间；实际持久性仍取决于存储后端配置。" />;
    }
    const expires = record.expiresAt || record.retentionUntil;
    return (
      <StatusDot
        label={record.retentionDays ? `${record.retentionDays} 天` : expires ? when(expires) : "活动"}
        tone="success"
        tip={expires ? `预计到期：${when(expires)}` : "服务端会根据 retentionDays 计算保留状态。"}
      />
    );
  };
  const columns: ColumnsType<UploadRecord> = [
    {
      title: "制品",
      render: (_value, record) => (
        <PrimaryCell
          title={record.fileName || record.name || record.id}
          subtitle={`${record.contentType || record.id} · ${formatBytes(record.size)}`}
          monoSubtitle
        />
      ),
    },
    {
      title: <FieldLabel tip="上传完成后由服务端计算；可用于核对来源制品和证据归档。">SHA256</FieldLabel>,
      dataIndex: "sha256",
      render: (value?: string) => (
        <Tooltip title={value || "没有摘要"}>
          <MonoText className="vela-digest">{value || "—"}</MonoText>
        </Tooltip>
      ),
    },
    { title: "保留状态", width: 120, render: (_value, record) => renderRetention(record) },
    {
      title: <FieldLabel tip="public 可匿名下载；platform 需要 viewer+；restricted 需要 operator+。">下载策略</FieldLabel>,
      dataIndex: "downloadPolicy",
      width: 110,
      render: (value?: string) => {
        const [label, tip] = (value && policyMeta[value]) || [value || "—", "服务端返回的下载策略。"];
        return (
          <Tooltip title={tip}>
            <span>
              <SubtleChip>{label}</SubtleChip>
            </span>
          </Tooltip>
        );
      },
    },
    {
      title: "创建时间",
      dataIndex: "createdAt",
      align: "right",
      width: 150,
      render: (value?: string) => <span className="vela-num-cell">{when(value)}</span>,
    },
    {
      title: "操作",
      align: "right",
      width: 96,
      render: (_value, record) => (
        <span className="vela-table-actions">
          <Tooltip title={record.retentionStatus === "expired" ? "制品已过期，无法下载。" : "下载权限与保留期会由服务端再次校验。"}>
            <Button
              type="text"
              size="small"
              disabled={record.retentionStatus === "expired" || !can(auth, record.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")}
              onClick={() =>
                void downloadFile(record.downloadUrl || `${API_URL}/api/uploads/${record.id}/download`, record.fileName || record.name || record.id)
              }
            >
              下载
            </Button>
          </Tooltip>
        </span>
      ),
    },
  ];
  return (
    <div className="vela-resource-page">
      <TableCard
        toolbar={
          <>
            <div className="vela-table-card-toolbar-meta">
              <Text strong>上传记录</Text>
              <Text type="secondary">共 {uploads.length} 个文件 · 上传后可用于构建，不会自动进入已核验组件库</Text>
            </div>
            <div className="vela-table-card-toolbar-actions">
              <Button type="primary" icon={<UploadOutlined />} disabled={!can(auth, "upload.write")} onClick={() => setUploadOpen(true)}>
                上传制品
              </Button>
            </div>
          </>
        }
      >
        <Table<UploadRecord>
          size="small"
          rowKey="id"
          scroll={compact ? undefined : { x: 920 }}
          tableLayout={compact ? "fixed" : undefined}
          dataSource={uploads}
          columns={compact ? [columns[0], columns[columns.length - 1]] : columns}
          expandable={
            compact
              ? {
                  expandedRowRender: (row) => (
                    <Descriptions size="small" column={1}>
                      <Descriptions.Item label="保留状态">{renderRetention(row)}</Descriptions.Item>
                      <Descriptions.Item label="下载策略">{policyMeta[row.downloadPolicy || ""]?.[0] || "—"}</Descriptions.Item>
                      <Descriptions.Item label="创建时间">{when(row.createdAt)}</Descriptions.Item>
                      <Descriptions.Item label="SHA256">
                        <MonoText>{row.sha256 || "—"}</MonoText>
                      </Descriptions.Item>
                    </Descriptions>
                  ),
                }
              : undefined
          }
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有上传制品" /> }}
        />
      </TableCard>
      <Drawer
        title="上传制品"
        open={uploadOpen}
        onClose={() => {
          if (!sending) closeUpload();
        }}
        closable={!sending}
        width={480}
        destroyOnHidden
      >
        <div className="vela-upload-drawer">
          <FlowSteps name="上传流程" current={file ? 1 : 0} labels={["选择文件", "确认上传"]} />
          {!file ? (
            <Upload.Dragger
              className="vela-upload-drop"
              maxCount={1}
              beforeUpload={(selected) => {
                setFile(selected);
                setUploadFailed(false);
                return false;
              }}
              showUploadList={false}
              disabled={!can(auth, "upload.write")}
            >
              <UploadOutlined />
              <p>拖入安装包或组件制品</p>
              <Text type="secondary">上传后可在发起构建时选择此文件。</Text>
              <div>
                <Button icon={<UploadOutlined />} disabled={!can(auth, "upload.write")}>
                  选择文件
                </Button>
              </div>
            </Upload.Dragger>
          ) : (
            <div className="flow-panel">
              <p className="flow-summary">
                <strong>{file.name}</strong> · {formatBytes(file.size)}
              </p>
              <Form layout="vertical" disabled={sending}>
                <div className="vela-form-grid">
                  <Form.Item label={<FieldLabel tip="策略决定下载端点的最低角色要求。">下载策略</FieldLabel>}>
                    <Select
                      value={policy}
                      onChange={setPolicy}
                      options={[
                        { value: "platform", label: "平台内下载（viewer+）" },
                        { value: "restricted", label: "受限下载（operator+）" },
                        { value: "public", label: "公开下载（匿名）" },
                      ]}
                    />
                  </Form.Item>
                  <Form.Item label={<FieldLabel tip="允许范围为 0–3650 天；最终值可能由服务端默认或限制。">保留天数</FieldLabel>}>
                    <Input
                      type="number"
                      min={0}
                      max={3650}
                      status={validRetention ? undefined : "error"}
                      aria-label="保留天数"
                      value={retention}
                      onChange={(e) => setRetention(e.target.value)}
                    />
                  </Form.Item>
                  <Form.Item className="is-wide" label={<FieldLabel tip="用途会写入 metadata.purpose，便于审计与后续检索。">用途</FieldLabel>}>
                    <Input aria-label="用途" value={purpose} onChange={(e) => setPurpose(e.target.value)} />
                  </Form.Item>
                </div>
              </Form>
              {!validRetention && <InlineNotice title="保留天数须为 0 到 3650 的整数" />}
              {policy === "public" && <InlineNotice tone="warning" title="公开上传后，持有链接的用户可以匿名下载。" />}
              {uploadFailed && <InlineNotice title="上传失败，已保留文件和设置，可重试。" />}
              <div className="flow-actions">
                <Button disabled={sending} onClick={() => setFile(undefined)}>
                  重新选择
                </Button>
                <Button type="primary" loading={sending} disabled={!validRetention || !can(auth, "upload.write")} onClick={() => void doUpload()}>
                  确认上传
                </Button>
              </div>
            </div>
          )}
        </div>
      </Drawer>
    </div>
  );
}

export function Audit({ audit: events, auditFilter, setAuditFilter, loadAudit }: AuditSectionProps) {
  const [moreFilters, setMoreFilters] = useState(false);
  const set = <K extends keyof AuditFilterState>(key: K, value: AuditFilterState[K]) =>
    setAuditFilter((current) => ({ ...current, [key]: value }));
  const clear = () => setAuditFilter({ action: "", resourceType: "", resourceId: "", buildId: "", productId: "", uploadId: "" });
  const extraFilterCount = [auditFilter.resourceId, auditFilter.buildId, auditFilter.uploadId].filter((v) => v.trim()).length;
  const actors = new Set(events.map((event) => event.actorId || event.actor).filter(Boolean)).size;
  const columns: ColumnsType<AuditEvent> = [
    {
      title: "操作",
      dataIndex: "action",
      render: (value: string | undefined, record) => (
        <PrimaryCell title={<MonoText>{value || "—"}</MonoText>} subtitle={record.summary || "没有摘要"} />
      ),
    },
    {
      title: "资源",
      render: (_value, record) => (
        <PrimaryCell title={record.resourceType || "—"} subtitle={record.resourceId || "—"} monoSubtitle />
      ),
    },
    {
      title: "操作者",
      render: (_value, record) => (
        <PrimaryCell title={record.actorId || record.actor || "—"} subtitle={record.actorRole || "角色未记录"} />
      ),
    },
    {
      title: "结果",
      dataIndex: "status",
      width: 112,
      render: (value?: string) => (
        <StatusDot
          label={value || "未声明"}
          tone={value === "success" || value === "succeeded" ? "success" : value === "failed" || value === "denied" ? "error" : "default"}
        />
      ),
    },
    {
      title: <FieldLabel tip="用于跨服务定位同一次请求；单条审计事件不一定包含证据摘要。">追踪标识</FieldLabel>,
      render: (_value, record) => (
        <PrimaryCell
          title={<MonoText className="vela-digest">{record.requestId || "—"}</MonoText>}
          subtitle={record.correlationId || "无链路追踪号"}
          monoSubtitle
        />
      ),
    },
    {
      title: "时间",
      align: "right",
      width: 152,
      render: (_value, record) => <span className="vela-num-cell">{when(record.time || record.createdAt)}</span>,
    },
  ];
  return (
    <div className="vela-audit-page">
      <section className="vela-audit-bar" aria-label="审计筛选">
        <div className="vela-audit-inputs">
          <Input
            aria-label="动作"
            placeholder="例如 build.download"
            value={auditFilter.action}
            onChange={(e) => set("action", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="资源类型"
            placeholder="资源类型 (build / upload)"
            value={auditFilter.resourceType}
            onChange={(e) => set("resourceType", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="产品 ID"
            placeholder="产品 ID (例如 lsap)"
            value={auditFilter.productId}
            onChange={(e) => set("productId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Button onClick={() => setMoreFilters((open) => !open)}>
            {moreFilters ? "收起筛选" : extraFilterCount ? `更多筛选 (${extraFilterCount})` : "更多筛选"}
          </Button>
        </div>
        <Space wrap size="small">
          <Button onClick={clear}>清空筛选</Button>
          <Button type="primary" onClick={() => void loadAudit()}>
            查询事件
          </Button>
          <Button
            icon={<DownloadOutlined />}
            onClick={async () => downloadJson(await exportAuditArchive({ ...auditFilter, limit: 100 }), "audit-evidence.json")}
          >
            导出审计归档
          </Button>
        </Space>
      </section>
      {moreFilters && (
        <div className="vela-audit-more-grid">
          <Input
            aria-label="资源 ID"
            placeholder="精确资源 ID"
            value={auditFilter.resourceId}
            onChange={(e) => set("resourceId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="构建 ID"
            placeholder="构建 ID (build...)"
            value={auditFilter.buildId}
            onChange={(e) => set("buildId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
          <Input
            aria-label="上传 ID"
            placeholder="上传 ID (upload...)"
            value={auditFilter.uploadId}
            onChange={(e) => set("uploadId", e.target.value)}
            onPressEnter={() => void loadAudit()}
          />
        </div>
      )}
      <section className="vela-audit-summary">
        <div className="vela-plain-metrics">
          <div>
            <Text type="secondary">当前事件</Text>
            <strong>{events.length}</strong>
          </div>
          <div>
            <Text type="secondary">涉及操作者</Text>
            <strong>{actors}</strong>
          </div>
          <div>
            <Text type="secondary">查询范围</Text>
            <strong>最近 100 条</strong>
          </div>
        </div>
      </section>
      <div className="vela-table-surface">
        <Table<AuditEvent>
          size="small"
          rowKey="id"
          scroll={{ x: 980 }}
          dataSource={events}
          columns={columns}
          locale={{ emptyText: <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的审计事件；调整条件后重新查询" /> }}
        />
      </div>
    </div>
  );
}

export interface LogPanelData {
  logs: LogsData;
  lock: BuildLock | null;
  release: ReleaseCheckResult | null;
  reproducibility: JSONObject | null;
}

export function isStreamingBuild(build: BuildRecord) {
  return build.status === "queued" || build.status === "running";
}

export function LogsWorkspace({
  builds,
  selectedBuildId,
  onSelectBuild,
}: {
  builds: BuildRecord[];
  selectedBuildId: string;
  onSelectBuild: (id: string, options?: RouteSyncOptions) => void;
}) {
  const [selectedId, setSelectedId] = useState(selectedBuildId || builds[0]?.id || "");
  const [data, setData] = useState<LogPanelData>({ logs: [], lock: null, release: null, reproducibility: null });
  const [loading, setLoading] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [updatedAt, setUpdatedAt] = useState("");
  const [loadError, setLoadError] = useState<ErrorValue>("");
  const build = builds.find((item) => item.id === selectedId) || builds[0];
  const chooseBuild = (id: string, options: RouteSyncOptions = {}) => {
    setSelectedId(id);
    onSelectBuild?.(id, options);
  };
  const contextRequest = useRef(0);
  const previousBuild = useRef(build);
  const [contextId, setContextId] = useState("");
  const loadContext = async (buildId: string, background = false) => {
    if (!buildId) return;
    const request = ++contextRequest.current;
    setRefreshing(background);
    if (!background) setLoading(true);
    setLoadError("");
    try {
      const [logs, lock, release, reproducibility] = await Promise.all([
        getBuildLogs(buildId),
        getBuildLock(buildId),
        getBuildReleaseCheck(buildId),
        getBuildReproducibilityReport(buildId),
      ]);
      if (request !== contextRequest.current) return;
      setContextId(buildId);
      setData({ logs, lock, release, reproducibility });
      setUpdatedAt(new Date().toISOString());
    } catch (cause) {
      if (request === contextRequest.current) setLoadError(toErrorValue(cause));
    } finally {
      if (request === contextRequest.current) {
        setRefreshing(false);
        setLoading(false);
      }
    }
  };
  useEffect(() => {
    const next = builds.find((item) => item.id === selectedBuildId)?.id || (!selectedBuildId ? builds[0]?.id : "");
    if (next && next !== selectedId) setSelectedId(next);
  }, [selectedBuildId, builds]);
  useEffect(() => {
    if (!selectedBuildId && build?.id) onSelectBuild?.(build.id, { replace: true });
  }, [build?.id]);
  useEffect(() => {
    if (!build?.id) return;
    const previous = previousBuild.current;
    previousBuild.current = build;
    if (previous?.id === build.id && previous.status !== build.status) {
      if (isStreamingBuild(previous) && !isStreamingBuild(build)) void loadContext(build.id, true);
      return;
    }
    void loadContext(build.id);
  }, [build?.id, build?.status]);
  if (!builds.length || !build) return <Empty description="还没有构建，发起构建后可在这里查看日志与锁定配置" />;
  return (
    <div className="vela-logs-workspace">
      <main className="vela-log-main">
        <div className="vela-log-heading">
          <div>
            <Space wrap align="center">
              {buildStatus(build)}
              <Title level={2}>{build.id}</Title>
              <Select
                aria-label="切换构建记录"
                style={{ minWidth: 220 }}
                value={build.id}
                onChange={(value) => chooseBuild(value)}
                options={builds.map((item) => ({ value: item.id, label: `${item.productId} / ${item.id} (${formatTargetLabel(item.target)})` }))}
              />
            </Space>
            <Text type="secondary">
              {build.productId} / {formatTargetLabel(build.target)} / {formatProfileLabel(build.profile)} / {build.version || "—"}
            </Text>
            <div className="vela-log-freshness" aria-live="polite">
              <Text type="secondary">{updatedAt ? `上下文更新于 ${when(updatedAt)}` : "正在读取构建上下文"}</Text>
            </div>
          </div>
          <Space wrap>
            <Button icon={<ReloadOutlined />} loading={refreshing} onClick={() => void loadContext(build.id, true)}>
              刷新上下文
            </Button>
            <Button
              icon={<DownloadOutlined />}
              onClick={async () => downloadJson(await exportBuildReleaseEvidenceArchive(build.id), `${build.id}-evidence.json`)}
            >
              导出证据
            </Button>
          </Space>
        </div>
        {loadError && <ErrorBanner error={loadError} onClose={() => setLoadError("")} />}
        {loading ? (
          <div className="vela-loading">
            <Spin />
            <Text type="secondary">加载构建上下文</Text>
          </div>
        ) : (
          contextId === build.id && <LogPanel key={build.id} build={build} data={data} />
        )}
      </main>
    </div>
  );
}

export function LogPanel({
  build,
  data,
  logsOnly = false,
  visible = true,
}: {
  build: BuildRecord;
  data: LogPanelData;
  logsOnly?: boolean;
  visible?: boolean;
}) {
  const logs: Array<BuildLogEntry | string> = Array.isArray(data.logs) ? data.logs : data.logs?.items || [];
  const [filter, setFilter] = useState("");
  const output = useRef<HTMLPreElement>(null);
  const atEnd = useRef(true);
  const [logsTab, setLogsTab] = useState(true);
  const active = isStreamingBuild(build);
  const [paused, setPaused] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState("连接中");
  const [streamError, setStreamError] = useState("");
  const [received, setReceived] = useState<Map<number, BuildLogEntry>>(new Map());
  const following = visible && logsTab && active && !paused;
  const wasActive = useRef(active);
  useEffect(() => {
    if (wasActive.current && !active) {
      // The last status response contains the final persisted log, even if SSE was paused.
      if (build.logs?.length) setReceived(new Map(build.logs.map((entry, index) => [entry.sequence || index + 1, entry])));
      setStreamError("");
      setPaused(false);
    }
    wasActive.current = active;
  }, [active, build.logs]);
  useEffect(() => {
    if (!following) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: number;
    let retries = 0;
    setStreamError("");
    const connect = async () => {
      setState(retries ? "正在重连" : "连接中");
      const started = Date.now();
      try {
        await followBuildLogs(
          build.id,
          signal,
          () => {
            if (!signal.aborted) setState("实时接收中");
          },
          (entries) => {
            if (signal.aborted) return;
            setReceived((previous) => {
              const next = new Map(previous);
              for (const entry of entries) {
                if (entry.sequence !== undefined) next.set(entry.sequence, entry);
              }
              return next;
            });
          },
        );
      } catch (error) {
        if (signal.aborted) return;
        if (error instanceof LogAccessError) {
          setStreamError(error.message);
          return;
        }
      }
      if (signal.aborted) return;
      if (Date.now() - started > 30000) retries = 0;
      if (retries >= 3) {
        setStreamError("实时连接已断开，已保留收到的日志");
        return;
      }
      setState("正在重连");
      timer = window.setTimeout(connect, 1000 * 2 ** retries++);
    };
    timer = window.setTimeout(connect, 0);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
    };
  }, [build.id, following, attempt]);

  useLayoutEffect(() => {
    const node = output.current;
    if (node && following && atEnd.current) node.scrollTop = node.scrollHeight;
  }, [received, following, filter]);

  const merged = new Map<number, BuildLogEntry | string>();
  logs.forEach((entry, index) => merged.set(typeof entry === "string" ? index + 1 : entry.sequence || index + 1, entry));
  received.forEach((entry, sequence) => merged.set(sequence, entry));
  const uniqueLogs = Array.from(merged.values());
  const lines = uniqueLogs
    .map((item) =>
      typeof item === "string"
        ? item
        : `${item.sequence ? `#${item.sequence} ` : ""}${item.time ? `${when(item.time)} ` : ""}${item.source ? `[${item.source}] ` : ""}${item.message || asJson(item)}`,
    )
    .map(stripAnsi)
    .filter((line) => line.toLowerCase().includes(filter.toLowerCase()));
  const code = (value: unknown, label: string) => <JsonCodeBlock value={value} label={label} />;
  const items = [
    {
      key: "logs",
      label: `日志 ${lines.length}`,
      children: (
        <div className="vela-log-panel">
          <div className="vela-log-tools">
            <Input allowClear placeholder="过滤当前日志" value={filter} onChange={(e) => setFilter(e.target.value)} />
            <Button title="复制当前筛选后的日志" onClick={() => void navigator.clipboard?.writeText(lines.join("\n"))}>
              复制日志
            </Button>
            {active &&
              (streamError ? (
                <Button size="small" onClick={() => setAttempt((value) => value + 1)}>
                  重新连接
                </Button>
              ) : (
                <Space size={8}>
                  <span role="status">
                    <Badge status={paused ? "default" : "processing"} text={paused ? "已暂停" : state} />
                  </span>
                  <Button size="small" type="text" onClick={() => setPaused(!paused)}>
                    {paused ? "恢复" : "暂停"}
                  </Button>
                </Space>
              ))}
          </div>
          {active && streamError && (
            <div role="alert">
              <Text type="danger">{streamError}</Text>
            </div>
          )}
          {lines.length ? (
            <pre
              ref={output}
              className="vela-code vela-log-output"
              onScroll={({ currentTarget }) => {
                atEnd.current = currentTarget.scrollHeight - currentTarget.scrollTop - currentTarget.clientHeight < 24;
              }}
            >
              {lines.map((line, index) => (
                <div key={index} title={line}>
                  {line}
                </div>
              ))}
            </pre>
          ) : (
            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={filter ? "没有匹配的日志行" : "当前构建还没有日志"} />
          )}
        </div>
      ),
    },
    {
      key: "lock",
      label: "构建快照",
      children: (
        <div>
          <ContextNote title="构建快照是不可变输入记录" tone="secure">
            产品配置或覆盖配置之后发生变化，不会回写到这个构建。复现和发布证据应以此处锁定的配置、组件与工作负载为准。
          </ContextNote>
          {code(data.lock, "构建快照 JSON")}
        </div>
      ),
    },
    { key: "components", label: "组件", children: code(data.lock?.components || [], "组件锁定 JSON") },
    { key: "workloads", label: "工作负载", children: code(data.lock?.workloads || [], "工作负载 JSON") },
    { key: "release", label: "发布门禁", children: code(data.release, "发布门禁 JSON") },
    { key: "reproducibility", label: "可复现报告", children: code(data.reproducibility, "可复现报告 JSON") },
  ];
  return logsOnly ? items[0].children : <Tabs className="vela-log-tabs" items={items} onChange={(key) => setLogsTab(key === "logs")} />;
}
