import { FlowSteps } from "./FlowSteps";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { AutoComplete, Button, Card, Drawer, Form, Input, InputNumber, Modal, Radio, Popover, Select, Space, Table, Tabs, Tag, Typography } from "antd";
import { DeleteOutlined, PlusOutlined, ReloadOutlined, SettingOutlined } from "@ant-design/icons";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";
import { componentBuildAction, createComponentBuildRequest, downloadComponentStorageObject, downloadComponentVersion, getComponentBuildPolicy, listComponentBuildRequests, listComponentStorageObjects, listComponentVersions, listSourceProviderProjects, listSourceProviders, updateComponentBuildPolicy } from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { getComponentRequestStatusMeta } from "../lib/statusLabels";
import type { ComponentBuildPolicy, ComponentBuildRequest, ComponentExpectedOutput, ComponentStorageObject, ComponentVersion, GitLabProject, SourceProvider } from "../types/vela";
import { ArtifactStoragePage } from "./ArtifactStoragePage";
import "./component-delivery-page.css";

function errorText(error: unknown): string {
  if (error && typeof error === "object") {
    const translated = translateError(error as ErrorLike);
    const code = "code" in error && typeof error.code === "string" && error.code ? error.code : "";
    return code && !translated.includes(code) ? `${translated} (${code})` : translated;
  }
  return error instanceof Error ? error.message : String(error);
}
const choices = (values: string[]) => values.map((value) => ({ value, label: value }));

/**
 * Generates an RFC-4122 v4 UUID that also works in non-secure HTTP contexts
 * (e.g. direct LAN IP access where `crypto.randomUUID` is unavailable).
 */
function createIdempotencyKey(): string {
  const webCrypto = globalThis.crypto;
  if (typeof webCrypto?.randomUUID === "function") {
    return webCrypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  if (typeof webCrypto?.getRandomValues === "function") {
    webCrypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < bytes.length; i += 1) {
      bytes[i] = Math.floor(Math.random() * 256);
    }
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

const repositoryTabs = ["input", "output", "registries", "raw"];
export function isRepositoryTab(key: string | null) {
  return key !== null && repositoryTabs.includes(key);
}

export function ComponentDeliveryPage({
  canManage = false,
  canOperate = false,
  initialTab = "catalog",
  onTabSelect,
  uploadsTab, packagesTab,
  registriesTab,
}: {
  canManage?: boolean;
  canOperate?: boolean;
  initialTab?: string;
  onTabSelect?: (key: string) => void;
  uploadsTab?: ReactNode;
  packagesTab?: ReactNode;
  registriesTab?: ReactNode;
}) {
  const [activeTab, setActiveTab] = useState(initialTab);
  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);
  function selectTab(next: string) {
    setActiveTab(next);
    onTabSelect?.(next);
  }
  const [policies, setPolicies] = useState<ComponentBuildPolicy[]>([]);
  const [requests, setRequests] = useState<ComponentBuildRequest[]>([]);
  const [versions, setVersions] = useState<ComponentVersion[]>([]);
  const [total, setTotal] = useState(0);
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [rawObjects, setRawObjects] = useState<ComponentStorageObject[]>([]);
  const [rawPrefix, setRawPrefix] = useState("");
  const [rawLoading, setRawLoading] = useState(false);
  const [rawLoaded, setRawLoaded] = useState(false);
  const [rawError, setRawError] = useState("");
  const [policyIndex, setPolicyIndex] = useState<number>();
  const [ref, setRef] = useState("");
  const [expected, setExpected] = useState<ComponentExpectedOutput[]>([{ componentId: "", version: "", platform: "" }]);
  const [variables, setVariables] = useState<Record<string, string>>({});
  const [idempotencyKey, setIdempotencyKey] = useState(() => createIdempotencyKey());
  const [requestDrawerOpen, setRequestDrawerOpen] = useState(false);
  const [activePolicy, setActivePolicy] = useState<number>();
  const [policyDrawerOpen, setPolicyDrawerOpen] = useState(false);
  const [draftPolicies, setDraftPolicies] = useState<ComponentBuildPolicy[]>([]);
  const [policyProviders, setPolicyProviders] = useState<SourceProvider[]>([]);
  const [policyProjectsByProvider, setPolicyProjectsByProvider] = useState<Record<string, GitLabProject[]>>({});
  const [policySaving, setPolicySaving] = useState(false);
  const [policyError, setPolicyError] = useState("");
  const [requestStep, setRequestStep] = useState(0);
  const [resolveRow, setResolveRow] = useState<ComponentBuildRequest>();
  const [resolution, setResolution] = useState<"bind-pipeline" | "fail">();
  const [pipelineId, setPipelineId] = useState<number | null>(null);
  const [reason, setReason] = useState("");
  const validPipeline = pipelineId !== null && pipelineId > 0 && Number.isSafeInteger(pipelineId);
  const policy = policyIndex === undefined ? undefined : policies[policyIndex];

  async function loadProviderProjectsForPolicy(providerId: string) {
    if (!providerId || policyProjectsByProvider[providerId]) return;
    try {
      const page = await listSourceProviderProjects(providerId, { perPage: 50 });
      setPolicyProjectsByProvider((current) => ({ ...current, [providerId]: page?.items || [] }));
    } catch {
      // Fall back gracefully to manual project path/ID input
    }
  }

  async function openPolicyDrawer() {
    setPolicyError("");
    const initialDraft = policies.map((item) => ({
      providerId: item.providerId,
      project: item.project,
      refs: [...(item.refs || [])],
      componentIds: [...(item.componentIds || [])],
      platforms: [...(item.platforms || [])],
      variableKeys: [...(item.variableKeys || [])],
    }));
    setActivePolicy(undefined);
    setDraftPolicies(initialDraft);
    setPolicyDrawerOpen(true);
    try {
      const providers = await listSourceProviders();
      const gitlab = (providers || []).filter((item) => item.kind === "gitlab" && item.enabled !== false);
      setPolicyProviders(gitlab);
      for (const p of gitlab.slice(0, 3)) {
        void loadProviderProjectsForPolicy(p.id);
      }
    } catch {
      // Allow editing even if provider catalog is temporarily unreachable
    }
  }

  function patchDraftPolicy(index: number, patch: Partial<ComponentBuildPolicy>) {
    setDraftPolicies((current) => current.map((item, i) => (i === index ? { ...item, ...patch } : item)));
    if (patch.providerId) {
      void loadProviderProjectsForPolicy(patch.providerId);
    }
  }

  async function saveManagedPolicies() {
    setPolicySaving(true);
    setPolicyError("");
    try {
      const saved = await updateComponentBuildPolicy(draftPolicies);
      setPolicies(saved || []);
      setPolicyDrawerOpen(false);
    } catch (cause) {
      setPolicyError(errorText(cause));
    } finally {
      setPolicySaving(false);
    }
  }

  const refreshId = useRef(0);
  async function refresh() {
    const id = ++refreshId.current;
    setLoading(true); setError("");
    const results = await Promise.allSettled([getComponentBuildPolicy(), listComponentBuildRequests(), listComponentVersions(search, offset)]);
    if (refreshId.current !== id) return;
    if (results[0].status === "fulfilled") setPolicies(results[0].value || []);
    if (results[1].status === "fulfilled") setRequests(results[1].value || []);
    if (results[2].status === "fulfilled") { setVersions(results[2].value.items || []); setTotal(results[2].value.total); }
    setError(Array.from(new Set(results.flatMap((result) => result.status === "rejected" ? [errorText(result.reason)] : []))).join("；"));
    setLoading(false);
  }
  async function loadRawObjects(prefix = rawPrefix) {
    setRawLoading(true); setRawError("");
    try {
      const items = await listComponentStorageObjects(prefix);
      setRawObjects(items || []);
      setRawLoaded(true);
    } catch (cause) {
      setRawObjects([]);
      setRawError(errorText(cause));
    } finally {
      setRawLoading(false);
    }
  }
  const inSettings = isRepositoryTab(activeTab);
  useEffect(() => {
    if (!inSettings) void refresh();
    return () => { refreshId.current++; };
  }, [inSettings, search, offset]);
  const tracking = (activeTab === "requests" || activeTab === "catalog") &&
    requests.some(row => ["queued", "submitting", "running", "awaiting_outputs", "verifying"].includes(row.status));
  const [trackingError, setTrackingError] = useState(false);
  useEffect(() => {
    if (!tracking || busy || loading) return;
    let stopped = false;
    let timer: number;
    const poll = async () => {
      if (document.hidden) return;
      const id = refreshId.current;
      try {
        const next = await listComponentBuildRequests() || [];
        if (stopped || id !== refreshId.current) return;
        const known = new Set(requests.filter(row => row.status === "succeeded").map(row => row.id));
        const completed = next.some(row => row.status === "succeeded" && !known.has(row.id));
        if (completed) {
          const catalog = await listComponentVersions(search, offset);
          if (stopped || id !== refreshId.current) return;
          setVersions(catalog.items || []);
          setTotal(catalog.total);
        }
        setTrackingError(false);
        setRequests(next);
      } catch {
        if (!stopped && id === refreshId.current) setTrackingError(true);
      }
    };
    const schedule = () => {
      window.clearTimeout(timer);
      if (!stopped && !document.hidden) timer = window.setTimeout(() => void poll().finally(schedule), 5000);
    };
    schedule();
    document.addEventListener("visibilitychange", schedule);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", schedule);
    };
  }, [tracking, requests, search, offset, busy, loading]);
  useEffect(() => {
    if (activeTab === "raw" && !rawLoaded && !rawLoading) {
      void loadRawObjects(rawPrefix);
    }
  }, [activeTab]);
  async function mutate(action: () => Promise<unknown>) { setBusy(true); setError(""); try { await action(); await refresh(); } catch (cause) { setError(errorText(cause)); } finally { setBusy(false); } }
  async function downloadRaw(row: ComponentStorageObject) {
    setBusy(true); setRawError("");
    try {
      await downloadComponentStorageObject(row.key, row.key.split("/").at(-1) || "raw-component");
    } catch (cause) {
      setRawError(errorText(cause));
    } finally {
      setBusy(false);
    }
  }
  function editExpected(index: number, patch: Partial<ComponentExpectedOutput>) { setExpected((rows) => rows.map((row, position) => position === index ? { ...row, ...patch } : row)); setIdempotencyKey(createIdempotencyKey()); }
  const valid = Boolean(policy && ref.trim() && expected.length && expected.every((row) => policy.componentIds.includes(row.componentId) && policy.platforms.includes(row.platform) && row.version.trim()) && new Set(expected.map((row) => `${row.componentId}\u0000${row.version}\u0000${row.platform}`)).size === expected.length);

  const [detail, setDetail] = useState<ComponentVersion>();
  return <div className="component-delivery">
    <Drawer title="组件详情" open={!!detail} onClose={() => setDetail(undefined)}>
      {detail && <div style={{overflowWrap:"anywhere"}}>
        <strong>{detail.output.componentId} · {detail.output.version}</strong>
        <p>目录 ID · {detail.id || "历史记录"}</p>
        <p>存储位置 · {detail.location?.backend} / {detail.output.objectKey}</p>
        <p>SHA-256 · {detail.output.sha256}</p>
        {detail.gitlab && <p>项目 {detail.gitlab.projectId} · 流水线 #{detail.gitlab.pipelineId} · 任务 #{detail.gitlab.jobId} · {detail.gitlab.commit}</p>}
      </div>}
    </Drawer>
    {tracking && trackingError && <InlineNotice title="暂时无法更新构建进度" detail="已保留上次结果，稍后将自动重试。" />}
    {error && <InlineNotice title="组件交付操作未完成" detail={error} onClose={() => setError("")} />}
    <Tabs
      activeKey={activeTab}
      onChange={selectTab}
      tabBarExtraContent={!inSettings && (
        <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={() => void refresh()} loading={loading} disabled={busy}>
          刷新目录与请求
        </Button>
      )}
      items={[
      { key: "catalog", label: "组件库", children: (
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Typography.Text strong>已收录组件</Typography.Text>
                <Typography.Text type="secondary">共 {total} 条</Typography.Text>
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Input.Search aria-label="搜索组件目录" key={search} defaultValue={search} placeholder="搜索组件、版本或请求 ID" allowClear style={{ width: 280 }} onSearch={(value) => { setSearch(value); setOffset(0); }} />
              </div>
            </>
          }
        >
          <Table<ComponentVersion> size="small" loading={loading} dataSource={versions} rowKey={(row) => row.id || `${row.output.componentId}:${row.output.version}:${row.output.platform}`} scroll={{ x: 720 }} locale={{ emptyText: search ? "没有匹配的组件，请调整搜索条件。" : (
            <div className="component-empty">
              <span>尚无已核验组件。可在「组件构建记录」请求 GitLab 构建，已有文件请使用「手动上传」。</span>
              <Space wrap>
                {uploadsTab && <Button onClick={() => selectTab("uploads")}>手动上传</Button>}
                <Button type="link" onClick={() => selectTab("requests")}>查看组件构建记录</Button>
              </Space>
            </div>
          ) }} pagination={{ current: offset / 50 + 1, pageSize: 50, total, showSizeChanger: false, onChange: (page) => setOffset((page - 1) * 50) }} columns={[
            {
              title: "组件 / 版本",
              width: "24%",
              render: (_, row) => (
                <PrimaryCell
                  title={row.output.componentId}
                  badge={<SubtleChip>{row.output.version}</SubtleChip>}
                  subtitle={row.gitlab ? "GitLab CI" : "历史记录"}
                />
              ),
            },
            { title: "平台", width: 120, render: (_, row) => <SubtleChip>{row.output.platform}</SubtleChip> },
            {
              title: "验证",
              width: 140,
              render: (_, row) => (
                <StatusDot
                  label={row.verification?.status === "verified" ? "已验证" : "历史版本，未验证"}
                  tone={row.verification?.status === "verified" ? "success" : "warning"}
                />
              ),
            },
            {
              title: "大小", render: (_, row) => row.output.size.toLocaleString() + " B",
            },
            {
              title: "操作",
              align: "right",
              width: 170,
              render: (_, row) => (
                <span className="vela-table-actions">
                  <Button size="small" type="text" onClick={() => setDetail(row)}>详情</Button>
                  <Button type="text" size="small" disabled={!row.id || row.verification?.status !== "verified" || busy} onClick={() => void mutate(() => downloadComponentVersion(row.id || "", row.output.objectKey.split("/").at(-1) || "component"))}>
                    授权下载
                  </Button>
                </span>
              ),
            },
          ]} />
        </TableCard>
      ) },
      ...(uploadsTab ? [{ key: "uploads", label: "手动上传", children: uploadsTab }] : []),
      ...(packagesTab ? [{ key:"packages", label:"安装包", children:packagesTab }] : []),
      { key: "input", label: "输入存储", children: <ArtifactStoragePage canManage={canManage} input /> },
      { key: "output", label: "输出存储", children: <ArtifactStoragePage canManage={canManage} /> },
      ...(registriesTab ? [{ key: "registries", label: "镜像仓库", children: registriesTab }] : []),
      { key: "raw", label: "原始存储", children: <>
        {rawError && <InlineNotice title="无法浏览原始组件存储" detail={rawError} onClose={() => setRawError("")} />}
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Input.Search aria-label="按前缀浏览原始存储" placeholder="输入对象前缀筛选（可选）" value={rawPrefix} onChange={(event) => setRawPrefix(event.target.value)} allowClear style={{ width: 280 }} onSearch={(value) => { setRawPrefix(value); void loadRawObjects(value); }} />
                <StatusDot label="原始对象未核验 · 不可用于组装" tone="warning" />
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Popover title="原始存储使用说明" content={<Typography.Text>这里只展示输入仓库的原始对象，不核验 GitLab 来源或清单，也不会自动收录到组件目录。原始对象不能直接用于产品组装。</Typography.Text>} trigger="click">
                  <Button size="small" aria-label="查看原始存储使用说明">使用说明</Button>
                </Popover>
                <Button size="small" onClick={() => void loadRawObjects(rawPrefix)} loading={rawLoading} disabled={busy}>刷新原始对象</Button>
                {!canOperate && <SubtleChip>只读浏览</SubtleChip>}
              </div>
            </>
          }
        >
          <Table<ComponentStorageObject> size="small" loading={rawLoading} dataSource={rawObjects} rowKey={(row) => `${row.key}:${row.versionId || ""}`} scroll={{ x: 860 }} pagination={{ pageSize: 20, showSizeChanger: false }} locale={{ emptyText: rawPrefix ? "当前前缀下没有匹配对象。" : "输入仓库中暂无可浏览的原始对象。" }} columns={[
            {
              title: "对象 Key",
              render: (_, row) => (
                <PrimaryCell
                  title={<MonoText className="component-digest">{row.key}</MonoText>}
                  subtitle={row.versionId ? `版本 ID：${row.versionId}` : "无版本 ID"}
                  monoSubtitle
                />
              ),
            },
            { title: "大小", align: "right", width: 130, render: (_, row) => <span className="vela-num-cell">{row.size.toLocaleString()} B</span> },
            {
              title: "核验状态",
              width: 190,
              render: (_, row) => (
                <StatusDot
                  label={row.verified ? "已在目录核验" : "未核验 · 不可用于组装"}
                  tone={row.verified ? "success" : "warning"}
                />
              ),
            },
            {
              title: "操作",
              align: "right",
              width: 128,
              render: (_, row) => (
                <span className="vela-table-actions">
                  <Button type="text" size="small" disabled={!canOperate || busy} onClick={() => void downloadRaw(row)}>
                    下载原始对象
                  </Button>
                </span>
              ),
            },
          ]} />
        </TableCard>
      </> },
      { key: "requests", label: "组件构建记录", children: <>
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Typography.Text strong>组件构建请求</Typography.Text>
                {tracking && <Typography.Text type="secondary">自动更新中</Typography.Text>}
                {!canOperate && <SubtleChip>只读</SubtleChip>}
                {!loading && policies.length === 0 && (
                  <Typography.Text type="secondary">
                    尚未配置组件构建策略，创建请求已禁用。请联系管理员配置允许的项目、分支/标签、组件和平台。
                  </Typography.Text>
                )}
              </div>
              <div className="vela-table-card-toolbar-actions">
                {canManage && (
                  <Button
                    icon={<SettingOutlined aria-hidden="true" />}
                    disabled={busy}
                    onClick={() => void openPolicyDrawer()}
                  >
                    管理构建策略
                  </Button>
                )}
                <Button
                  type="primary"
                  icon={<PlusOutlined aria-hidden="true" />}
                  disabled={!canOperate || loading || policies.length === 0}
                  onClick={() => { setRequestStep(0); setError(""); setRequestDrawerOpen(true); }}
                >
                  创建构建请求
                </Button>
              </div>
            </>
          }
        >
          <Table<ComponentBuildRequest> size="small" dataSource={requests} rowKey="id" loading={loading} className="component-requests" tableLayout="fixed" locale={{ emptyText: "尚无组件构建请求。" }} columns={[
            {
              title: "请求 / 项目", width: "23%",
              render: (_, row) => (
                <PrimaryCell
                  title={row.id}
                  subtitle={`${row.projectPath} / ${row.ref}${row.commitSha ? ` · ${row.commitSha.slice(0, 10)}` : ""}`}
                  monoSubtitle
                />
              ),
            },
            { title: "预期输出", width: "19%", render: (_, row) => (row.expected || []).map((item) => <div key={`${item.componentId}:${item.version}:${item.platform}`}><MonoText>{item.componentId} {item.version} / {item.platform}</MonoText></div>) },
            {
              title: "状态", width: "25%",
              render: (_, row) => {
                const meta = getComponentRequestStatusMeta(row.status);
                return (
                  <Space direction="vertical" size={2}>
                    <StatusDot meta={meta} />
                    <Typography.Text type="secondary" className="vela-num-cell">
                      流水线：{row.pipelineId || "未绑定"} · 任务：{row.jobId || "未绑定"}
                    </Typography.Text>
                    {row.updatedAt && <Typography.Text type="secondary" className="vela-num-cell">{row.updatedAt}</Typography.Text>}
                    {row.deadline && <Typography.Text type="secondary" className="vela-num-cell">截止：{row.deadline}</Typography.Text>}
                  </Space>
                );
              },
            },
            {
              title: "错误",
              render: (_, row) => row.errorCode || row.message || row.cancellationError ? (
                <>
                  {row.status === "submission_unknown" ? (
                    <div>{canManage ? "先在 GitLab 核对该分支的流水线，再绑定或确认失败。请勿重复提交。" : "请联系管理员核对 GitLab 流水线，请勿重复提交。"}</div>
                  ) : (row.errorCode || row.message) && <div>{translateError({ code: row.errorCode, message: row.message })}</div>}
                  {row.errorCode && <MonoText>{row.errorCode}</MonoText>}
                  {row.cancellationError && <div>取消错误：{row.cancellationError}</div>}
                </>
              ) : null,
            },
            {
              title: "操作", width: 138,
              align: "right",
              render: (_, row) => <Space direction="vertical" size={4}>
                {!["succeeded", "failed", "canceled"].includes(row.status) && <Button type="text" size="small" disabled={!canOperate || busy} onClick={() => void mutate(() => componentBuildAction(row.id, "cancel"))}>取消</Button>}
                {["failed", "canceled"].includes(row.status) && <Button type="text" size="small" disabled={!canOperate || busy} onClick={() => void mutate(() => componentBuildAction(row.id, "retry"))}>重试为新请求</Button>}
                {row.status === "succeeded" && (
                  <Button type="link" size="small" onClick={() => {
                    setSearch(row.id); setOffset(0); selectTab("catalog");
                  }}>查看已收录组件</Button>
                )}
                {row.status === "submission_unknown" && canManage && (
                  <Button size="small" disabled={busy} onClick={() => {
                    setError(""); setResolution(undefined); setPipelineId(null); setReason(""); setResolveRow(row);
                  }}>处理提交状态</Button>
                )}
              </Space>,
            },
          ]} />
        </TableCard>
        <Modal title="处理提交状态" open={!!resolveRow} confirmLoading={busy}
          onCancel={() => { if (!busy) setResolveRow(undefined); }}
          okText={resolution === "fail" ? "标记失败" : "绑定流水线"}
          okButtonProps={{ danger: resolution === "fail", disabled: !canManage || !resolution || (resolution === "fail" ? !reason.trim() : !validPipeline) }}
          onOk={() => {
            if (!resolveRow || !resolution || !canManage || busy) return;
            void mutate(async () => {
              if (resolution === "bind-pipeline" && validPipeline) {
                await componentBuildAction(resolveRow.id, resolution, { pipelineId });
              } else if (resolution === "fail" && reason.trim()) {
                await componentBuildAction(resolveRow.id, resolution, { reason: reason.trim() });
              } else return;
              setResolveRow(undefined);
            });
          }}>
          <p className="flow-summary">{resolveRow?.projectPath} · {resolveRow?.ref} · {resolveRow?.id}</p>
          <p>请先在 GitLab 核对本次请求是否已生成流水线，避免重复触发。</p>
          <Radio.Group value={resolution} onChange={event => setResolution(event.target.value)} disabled={busy}
            options={[{ label: "已生成流水线", value: "bind-pipeline" }, { label: "确认提交失败", value: "fail" }]} />
          {resolution && <div key={resolution} className="flow-panel">
            {resolution === "bind-pipeline"
              ? <Form.Item label="流水线 ID"><InputNumber aria-label="流水线 ID" min={1} precision={0} value={pipelineId} onChange={setPipelineId} disabled={busy} /></Form.Item>
              : <Form.Item label="失败原因"><Input.TextArea aria-label="失败原因" value={reason} onChange={event => setReason(event.target.value)} disabled={busy} /></Form.Item>}
          </div>}
          {error && <InlineNotice title="处理失败" detail={error} />}
        </Modal>
        <Drawer
          title="创建组件构建请求"
          open={requestDrawerOpen}
          onClose={() => { if (!busy) setRequestDrawerOpen(false); }}
          width={580}
          destroyOnHidden
        >
          <FlowSteps name="组件构建流程" labels={["项目与分支", "预期输出", "确认请求"]} current={requestStep} />
          <Form
            layout="vertical"
            disabled={!canOperate || busy || loading}
            onFinish={() => {
              if (!policy || !valid || requestStep !== 2 || busy || loading || !canOperate) return;
              void mutate(async () => {
                await createComponentBuildRequest({ providerId: policy.providerId, project: policy.project, ref, expected, variables }, idempotencyKey);
                setIdempotencyKey(createIdempotencyKey());
                setExpected([{ componentId: "", version: "", platform: "" }]);
                setVariables({});
                setRef("");
                setRequestDrawerOpen(false);
              });
            }}
          >
            <div key={requestStep} className="flow-panel">
            {requestStep === 0 && (
            <div className="storage-form-grid">
              <Form.Item label="允许的项目" required>
                <Select aria-label="允许的项目" value={policyIndex} options={policies.map((item, index) => ({ value: index, label: `${item.providerId} / ${item.project}` }))} onChange={(value: number) => { setPolicyIndex(value); setRef(""); setExpected([{ componentId: "", version: "", platform: "" }]); setVariables({}); setIdempotencyKey(createIdempotencyKey()); }} />
              </Form.Item>
              {policy && <Form.Item label="分支 / 标签" required extra={`允许规则：${policy?.refs.join("、") || "未选择项目"}`}>
                <AutoComplete aria-label="分支或标签" value={ref} options={choices((policy?.refs || []).filter((value) => !/[?*[]/.test(value)))} onChange={(value: string) => { setRef(value); setIdempotencyKey(createIdempotencyKey()); }} placeholder="输入规则允许的分支或标签" />
              </Form.Item>}
            </div>
            )}
            {requestStep === 1 && <>
            {expected.map((row, index) => (
              <div className="component-expected" key={index}>
                <Form.Item required label="组件"><Select aria-label={`组件 ${index + 1}`} value={row.componentId || undefined} options={choices(policy?.componentIds || [])} onChange={(value: string) => editExpected(index, { componentId: value })} /></Form.Item>
                <Form.Item required label="版本"><Input aria-label={`版本 ${index + 1}`} value={row.version} onChange={(event) => editExpected(index, { version: event.target.value })} /></Form.Item>
                <Form.Item required label="平台"><Select aria-label={`平台 ${index + 1}`} value={row.platform || undefined} options={choices(policy?.platforms || [])} onChange={(value: string) => editExpected(index, { platform: value })} /></Form.Item>
                <Button disabled={expected.length === 1 || !canOperate || busy} onClick={() => { setExpected((rows) => rows.filter((_, position) => position !== index)); setIdempotencyKey(createIdempotencyKey()); }}>移除</Button>
              </div>
            ))}
              <Button disabled={!policy || !canOperate || busy} onClick={() => { setExpected((rows) => [...rows, { componentId: "", version: "", platform: "" }]); setIdempotencyKey(createIdempotencyKey()); }}>添加预期输出</Button>
            {!!policy?.variableKeys.length && <details className="delivery-disclosure">
              <summary>构建变量（可选）</summary>
            {(policy?.variableKeys || []).map((key) => (
              <Form.Item key={key} label={key}>
                <Input aria-label={`构建变量 ${key}`} value={variables[key] || ""} onChange={(event) => { setVariables((current) => ({ ...current, [key]: event.target.value })); setIdempotencyKey(createIdempotencyKey()); }} />
              </Form.Item>
            ))}
            </details>}
            {expected.length > 1 && !valid && <Typography.Paragraph type="secondary">请补全每项输出，组件、版本与平台的组合不能重复。</Typography.Paragraph>}
            </>}
            {requestStep === 2 && <>
              <p className="flow-summary">{policy?.providerId} / {policy?.project} · {ref}</p>
              <strong>将请求 GitLab 构建以下 {expected.length} 项输出</strong>
              <ul className="flow-output">{expected.map(item => <li key={JSON.stringify(item)}>{item.componentId} · {item.version} · {item.platform}</li>)}</ul>
              {Object.keys(variables).length > 0 && <p>变量名 · {Object.keys(variables).join("、")}</p>}
              {error && <InlineNotice title="提交失败" detail={error} />}
            </>}
            </div>
            <div className="flow-actions">
              {requestStep > 0 && <Button onClick={() => setRequestStep(requestStep - 1)}>上一步</Button>}
              {requestStep < 2
                ? <Button key="next" type="primary" disabled={requestStep === 0 ? !policy || !ref.trim() : !valid}
                    onClick={() => setRequestStep(requestStep + 1)}>下一步</Button>
                : <Button key="submit" type="primary" htmlType="submit" loading={busy} disabled={!canOperate || !valid || loading}>提交构建请求</Button>}
            </div>
          </Form>
        </Drawer>
        <Drawer
          title="管理组件构建策略"
          open={policyDrawerOpen}
          onClose={() => setPolicyDrawerOpen(false)}
          width={680}
          destroyOnHidden
          extra={
            <Space size="small">
              <Button
                size="small"
                icon={<PlusOutlined aria-hidden="true" />}
                onClick={() => {
                  setActivePolicy(draftPolicies.length);
                  setDraftPolicies((current) => [
                    ...current,
                    {
                      providerId: policyProviders[0]?.id || "",
                      project: "",
                      refs: ["main"],
                      componentIds: [],
                      platforms: ["linux"],
                      variableKeys: [],
                    },
                  ]);
                }}
              >
                添加策略
              </Button>
              <Button
                size="small"
                type="primary"
                loading={policySaving}
                onClick={() => void saveManagedPolicies()}
              >
                保存策略
              </Button>
            </Space>
          }
        >
          <Space direction="vertical" size={12} style={{ width: "100%" }}>
            {policyError && <InlineNotice title="保存构建策略失败" detail={policyError} onClose={() => setPolicyError("")} />}
            {draftPolicies.length === 0 ? (
              <div className="vela-source-guidance" role="status">
                <Tag>当前没有组件构建策略</Tag>
                <Typography.Text type="secondary">点击右上角「添加策略」配置允许发起组件构建的 GitLab 项目、分支/标签、组件与平台；保存空列表将禁止所有组件构建请求。</Typography.Text>
              </div>
            ) : (
              draftPolicies.map((item, index) => {
                const projectOptions = (policyProjectsByProvider[item.providerId] || []).map((proj) => ({
                  value: proj.pathWithNamespace || String(proj.id),
                  label: `${proj.pathWithNamespace || proj.name} (#${proj.id})`,
                }));
                return (
                  <Card
                    key={index}
                    size="small"
                    title={item.project || `策略 #${index + 1}`}
                    extra={
                      <Space size={4}>
                      <Button size="small" aria-expanded={activePolicy === index}
                        onClick={() => setActivePolicy(activePolicy === index ? undefined : index)}>
                        {activePolicy === index ? "收起" : "编辑"}
                      </Button>
                      <Button
                        size="small"
                        danger
                        icon={<DeleteOutlined aria-hidden="true" />}
                        onClick={() => {
                          setActivePolicy(undefined);
                          setDraftPolicies((current) => current.filter((_, i) => i !== index));
                        }}
                      >
                        移除
                      </Button>
                      </Space>
                    }
                  >
                    {activePolicy !== index ? (
                      <Typography.Text type="secondary">{item.providerId} · {item.refs.join("、") || "未选分支"} · {item.componentIds.length} 个组件 · {item.platforms.join("、") || "未选平台"}</Typography.Text>
                    ) : <Form className="flow-panel" layout="vertical">
                      <div className="storage-form-grid">
                        <Form.Item label="GitLab 代码源" required>
                          <AutoComplete
                            aria-label={`策略 ${index + 1} 代码源`}
                            value={item.providerId}
                            placeholder="选择或输入代码源标识"
                            options={policyProviders.map((prov) => ({
                              value: prov.id,
                              label: prov.name ? `${prov.name} (${prov.id})` : prov.id,
                            }))}
                            onChange={(value: string) => patchDraftPolicy(index, { providerId: value })}
                          />
                        </Form.Item>
                        <Form.Item label="GitLab 项目" required>
                          <AutoComplete
                            aria-label={`策略 ${index + 1} 项目`}
                            value={item.project}
                            placeholder="选择项目或输入 group/project / ID"
                            options={projectOptions}
                            filterOption={(inputValue, option) =>
                              String(option?.label || option?.value || "").toLowerCase().includes(inputValue.toLowerCase())
                            }
                            onChange={(value: string) => patchDraftPolicy(index, { project: value })}
                          />
                        </Form.Item>
                        <Form.Item label="允许触发的分支 / 标签（支持通配符）" required>
                          <Select
                            aria-label={`策略 ${index + 1} 分支规则`}
                            mode="tags"
                            tokenSeparators={[","]}
                            placeholder="例如 main, release/*"
                            value={item.refs}
                            onChange={(refs: string[]) => patchDraftPolicy(index, { refs })}
                          />
                        </Form.Item>
                        <Form.Item label="允许产出的组件 ID" required>
                          <Select
                            aria-label={`策略 ${index + 1} 组件列表`}
                            mode="tags"
                            tokenSeparators={[","]}
                            placeholder="输入组件 ID 后回车"
                            value={item.componentIds}
                            onChange={(componentIds: string[]) => patchDraftPolicy(index, { componentIds })}
                          />
                        </Form.Item>
                        <Form.Item label="允许的目标平台" required>
                          <Select
                            aria-label={`策略 ${index + 1} 平台列表`}
                            mode="tags"
                            tokenSeparators={[","]}
                            placeholder="例如 linux, windows"
                            value={item.platforms}
                            options={[
                              { value: "linux", label: "Linux (linux)" },
                              { value: "windows", label: "Windows (windows)" },
                              { value: "linux/amd64", label: "Linux amd64" },
                              { value: "linux/arm64", label: "Linux arm64" },
                            ]}
                            onChange={(platforms: string[]) => patchDraftPolicy(index, { platforms })}
                          />
                        </Form.Item>
                        <Form.Item label="允许的变量键（可选）" extra="禁止使用 VELA_ 或 CI_ 前缀">
                          <Select
                            aria-label={`策略 ${index + 1} 变量白名单`}
                            mode="tags"
                            tokenSeparators={[","]}
                            placeholder="例如 MODE, BUILD_TAG"
                            value={item.variableKeys || []}
                            onChange={(variableKeys: string[]) => patchDraftPolicy(index, { variableKeys })}
                          />
                        </Form.Item>
                      </div>
                    </Form>}
                  </Card>
                );
              })
            )}
          </Space>
        </Drawer>
      </> },
    ].filter(item => isRepositoryTab(item.key) === inSettings)} />
  </div>;
}
