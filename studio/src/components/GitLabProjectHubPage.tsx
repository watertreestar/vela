import { FlowSteps } from "./FlowSteps";
import { useEffect, useMemo, useRef, useState } from "react";
import { Breadcrumb, Button, Collapse, Drawer, Form, Input, InputNumber, Modal, Popconfirm, Select, Space, Switch, Table, Tag, Typography, message } from "antd";
import { PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import type { GitLabJob, GitLabProject, NotificationRoute, SourceProvider } from "../types/vela";
import { getSourceProviderReadiness, getGitLabProjectWebhookStatus, getNotificationRoutingSettings, listSourceProviderProjects, listSourceProviders } from "../lib/api";
import { translateError } from "../lib/i18n";
import { formatStackLabel, getPipelineStatusMeta } from "../lib/statusLabels";
import { gitlabHubApi, type JobLogTail, type ManagedGitLabProject, type PipelineRun, type ProjectRefs } from "../lib/gitlabHubApi";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";
import "./gitlab-project-hub-page.css";

export interface GitLabProjectHubPageProps { canManage: boolean; canTrigger: boolean; initialProjectId?: string }
type EditorValues = ManagedGitLabProject & { variablesText: string };
const failureText = (error: unknown) => translateError(error instanceof Error ? error : { code: "REQUEST_FAILED" });

function parseVariables(text: string): Record<string, string> {
  const value: unknown = JSON.parse(text || "{}");
  if (!value || Array.isArray(value) || typeof value !== "object" || Object.values(value).some((item) => typeof item !== "string")) {
    throw new Error("variables");
  }
  return value as Record<string, string>;
}

function status(value?: string) {
  const meta = getPipelineStatusMeta(value);
  return <StatusDot meta={meta} />;
}

export function GitLabProjectHubPage({ canManage, canTrigger, initialProjectId = "" }: GitLabProjectHubPageProps) {
  const [notice, holder] = message.useMessage();
  const [projects, setProjects] = useState<ManagedGitLabProject[]>([]);
  const [selected, setSelected] = useState<string>();
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [refs, setRefs] = useState<ProjectRefs>({ branches: [], tags: [] });
  const [ref, setRef] = useState<string>();
  const [pipeline, setPipeline] = useState<number>();
  const [jobs, setJobs] = useState<GitLabJob[]>([]);
  const [job, setJob] = useState<number>();
  const [log, setLog] = useState<JobLogTail>();
  const [logFilter, setLogFilter] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [jobsLoading, setJobsLoading] = useState(false);
  const [logLoading, setLogLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [editing, setEditing] = useState<ManagedGitLabProject | "new">();
  const [editorStep, setEditorStep] = useState(0);
  const [triggerModalOpen, setTriggerModalOpen] = useState(false);
  const [variablesText, setVariablesText] = useState("{}");

  // Remote GitLab catalog & notification route options for selectable project onboarding
  const [providers, setProviders] = useState<SourceProvider[]>([]);
  const [providersLoading, setProvidersLoading] = useState(false);
  const [remoteProjects, setRemoteProjects] = useState<GitLabProject[]>([]);
  const [remoteLoading, setRemoteLoading] = useState(false);
  const [remoteError, setRemoteError] = useState("");
  const [remoteSearch, setRemoteSearch] = useState("");
  const [manualProjectEntry, setManualProjectEntry] = useState(false);
  const [routes, setRoutes] = useState<NotificationRoute[]>([]);

  const [form] = Form.useForm<EditorValues>();
  const watchedProviderId = Form.useWatch("providerId", form);
  const watchedProjectId = Form.useWatch("projectId", form);
  const watchedProjectPath = Form.useWatch("projectPath", form);
  const autoFilledName = useRef<string>("");

  const current = useRef({ selected, pipeline, job });
  current.current = { selected, pipeline, job };
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  useEffect(() => {
    let active = true;
    setLoading(true);
    gitlabHubApi.list()
      .then((items) => {
        if (active) {
          setProjects(items);
          setSelected((old) => (old && items.some((item) => item.id === old) ? old : items.some((item) => item.id === initialProjectId) ? initialProjectId : undefined));
        }
      })
      .catch((err) => { if (active) setError(failureText(err)); })
      .finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [refresh]);

  // Load enabled GitLab providers & notification routes when onboarding/editing drawer opens
  useEffect(() => {
    if (!canManage || !editing) return;
    let active = true;
    setProvidersLoading(true);
    Promise.allSettled([listSourceProviders(), getNotificationRoutingSettings()])
      .then(([providersRes, routesRes]) => {
        if (!active) return;
        if (providersRes.status === "fulfilled") {
          const gitlabProviders = (providersRes.value || []).filter((item) => item.kind === "gitlab" && item.enabled !== false);
          setProviders(gitlabProviders);
          if (editing === "new" && !form.getFieldValue("providerId") && gitlabProviders.length > 0) {
            form.setFieldsValue({ providerId: gitlabProviders[0].id });
          }
        }
        if (routesRes.status === "fulfilled") {
          setRoutes(routesRes.value?.routes || []);
        }
      })
      .finally(() => { if (active) setProvidersLoading(false); });
    return () => { active = false; };
  }, [canManage, editing, form]);

  // Load remote GitLab projects for the selected Provider so users can pick instead of typing ID/path
  useEffect(() => {
    if (!canManage || editing !== "new" || !watchedProviderId) {
      setRemoteProjects([]);
      setRemoteError("");
      setRemoteLoading(false);
      return;
    }
    let active = true;
    const timer = window.setTimeout(() => {
      setRemoteLoading(true);
      setRemoteError("");
      listSourceProviderProjects(watchedProviderId, { search: remoteSearch, perPage: 30 })
        .then((page) => {
          if (active) setRemoteProjects(Array.isArray(page?.items) ? page.items : []);
        })
        .catch((err) => {
          if (active) {
            setRemoteProjects([]);
            setRemoteError(failureText(err));
          }
        })
        .finally(() => { if (active) setRemoteLoading(false); });
    }, 150);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [canManage, editing, watchedProviderId, remoteSearch]);

  useEffect(() => {
    let active = true;
    setRuns([]);
    setRefs({ branches: [], tags: [] });
    setRef(undefined);
    setPipeline(undefined);
    setJob(undefined);
    setVariablesText("{}");
    setError("");
    if (!selected) { setDetailLoading(false); return; }
    setDetailLoading(true);
    Promise.all([gitlabHubApi.refs(selected), gitlabHubApi.pipelines(selected)])
      .then(([nextRefs, nextRuns]) => {
        if (active) {
          setRefs(nextRefs);
          setRuns(nextRuns);
          setRef(nextRefs.branches[0]?.name || nextRefs.tags[0]?.name);
        }
      })
      .catch((err) => { if (active) setError(failureText(err)); })
      .finally(() => { if (active) setDetailLoading(false); });
    return () => { active = false; };
  }, [selected, refresh]);

  useEffect(() => {
    let active = true;
    setJobs([]);
    if (!selected || pipeline === undefined) { setJobsLoading(false); return; }
    setJobsLoading(true);
    gitlabHubApi.jobs(selected, pipeline)
      .then((items) => { if (active) setJobs(items); })
      .catch((err) => { if (active) setError(failureText(err)); })
      .finally(() => { if (active) setJobsLoading(false); });
    return () => { active = false; };
  }, [selected, pipeline]);

  useEffect(() => {
    let active = true;
    setLog(undefined);
    setLogFilter("");
    if (!selected || job === undefined) { setLogLoading(false); return; }
    setLogLoading(true);
    gitlabHubApi.log(selected, job)
      .then((value) => { if (active) setLog(value); })
      .catch((err) => { if (active) setError(failureText(err)); })
      .finally(() => { if (active) setLogLoading(false); });
    return () => { active = false; };
  }, [selected, pipeline, job]);

  const project = projects.find((item) => item.id === selected);
  const [connection, setConnection] = useState("");
  useEffect(() => {
    let active = true;
    setConnection("");
    if (!project || !canManage) return;
    void Promise.all([getSourceProviderReadiness(project.providerId),
      project.webhookManaged ? getGitLabProjectWebhookStatus(project.providerId,project.projectId) : undefined])
      .then(([api, hooks]) => {
        if (!active) return;
        const valid = hooks?.configured && !hooks.duplicateCount && hooks.items?.some(h => h.managed && h.pipelineEvents && (!h.alertStatus || h.alertStatus === "executable"));
        setConnection(!api.authenticated || !api.reachable ? "API 连接异常" : !project.webhookManaged ? "API 已连接 · 仅轮询"
          : valid ? "API 已连接 · Webhook 已配置" : "回调异常 · 检查项目配置");
      }).catch(() => { if (active) setConnection("连接状态检查失败"); });
    return () => {active = false;};
  }, [project, canManage, refresh]);

  const managedKeys = useMemo(
    () => new Set(projects.map((item) => `${item.providerId}:${item.projectId}`)),
    [projects],
  );

  const filteredLogTail = useMemo(() => {
    const raw = log?.tail || "";
    const q = logFilter.trim().toLowerCase();
    if (!q) return raw;
    return raw
      .split("\n")
      .filter((line) => line.toLowerCase().includes(q))
      .join("\n");
  }, [log?.tail, logFilter]);

  async function mutate(action: () => Promise<unknown>, after?: () => void) {
    setBusy(true);
    setError("");
    try {
      await action();
      if (mounted.current) after?.();
    } catch (err) {
      if (mounted.current) setError(failureText(err));
    } finally {
      if (mounted.current) setBusy(false);
    }
  }

  function openEditor(value: ManagedGitLabProject | "new") {
    setEditorStep(0);
    setError("");
    setEditing(value);
    setRemoteSearch("");
    setRemoteError("");
    setManualProjectEntry(false);
    autoFilledName.current = "";
    form.resetFields();
    form.setFieldsValue(
      value === "new"
        ? { stack: "mixed", enabled: true, webhookManaged: true, allowedTriggerRefs: ["main"], notificationRouteIds: [], notifyOn: ["success", "failed"], variablesText: "{}" }
        : { ...value, variablesText: JSON.stringify(value.defaultVariables || {}, null, 2) },
    );
  }

  function selectRemoteProject(projectIdValue: number) {
    const chosen = remoteProjects.find((item) => item.id === projectIdValue);
    if (!chosen) return;
    const nextPath = chosen.pathWithNamespace || chosen.name || String(chosen.id);
    const currentName = String(form.getFieldValue("name") || "").trim();
    const shouldReplaceName = !currentName || currentName === autoFilledName.current;
    const suggestedName = chosen.name || nextPath;
    if (shouldReplaceName) {
      autoFilledName.current = suggestedName;
    }
    form.setFieldsValue({
      projectId: chosen.id,
      projectPath: nextPath,
      ...(shouldReplaceName ? { name: suggestedName } : {}),
    });
  }

  async function advanceEditor() {
    try {
      if (editorStep === 0) {
        await form.validateFields(["providerId", "projectId", "projectPath", "name", "stack"]);
        setEditorStep(1);
      } else {
        await form.validateFields();
        setEditorStep(2);
      }
      setError("");
    } catch {
      setError(editorStep === 0 ? "请先选择项目并补全基本信息。" : "请检查联动配置和默认触发变量。");
    }
  }

  async function save(values: EditorValues) {
    if (!canManage || !editing || busy || editorStep !== 2) return;
    const { variablesText: text, ...fields } = values;
    const body = { ...fields, defaultVariables: parseVariables(text), id: editing === "new" ? "" : editing.id };
    await mutate(
      () => (editing === "new" ? gitlabHubApi.create(body) : gitlabHubApi.update(editing.id, body)),
      () => { setEditing(undefined); setRefresh((value) => value + 1); },
    );
  }

  async function pipelineAction(run: PipelineRun, action: "cancel" | "retry") {
    if (!canTrigger || !selected) return;
    const id = selected;
    await mutate(() => gitlabHubApi.action(id, run.pipelineId, action), () => {
      if (current.current.selected === id) setRefresh((value) => value + 1);
    });
  }

  function submitTrigger() {
    if (!selected || !ref) return;
    let variables: Record<string, string>;
    try {
      variables = parseVariables(variablesText);
    } catch {
      setError("触发变量必须是 JSON 字符串键值对象");
      return;
    }
    const id = selected;
    void mutate(
      () => gitlabHubApi.trigger(id, ref, variables),
      () => {
        setTriggerModalOpen(false);
        if (current.current.selected === id) setRefresh((value) => value + 1);
      },
    );
  }

  async function copyJobLog() {
    if (!filteredLogTail) return;
    try {
      await navigator.clipboard.writeText(filteredLogTail);
      notice.success("已复制任务日志");
    } catch {
      notice.warning("当前环境无法写入剪贴板");
    }
  }

  return (
    <section className="gitlab-project-hub" aria-label="GitLab 项目中心">
      {holder}
      {!project ? (
        <>
          {error && <InlineNotice title="GitLab 项目操作失败" detail={error} onClose={() => setError("")} />}
          <TableCard
            toolbar={
              <>
                <div className="vela-table-card-toolbar-meta">
                  <Typography.Text strong>纳管项目</Typography.Text>
                  <Typography.Text type="secondary">共 {projects.length} 个项目</Typography.Text>
                </div>
                <div className="vela-table-card-toolbar-actions">
                  <Button icon={<ReloadOutlined aria-hidden="true" />} loading={loading} onClick={() => setRefresh((value) => value + 1)}>刷新</Button>
                  {canManage && <Button type="primary" icon={<PlusOutlined aria-hidden="true" />} onClick={() => openEditor("new")}>纳管项目</Button>}
                </div>
              </>
            }
          >
            <Table<ManagedGitLabProject>
              size="small"
              rowKey="id"
              loading={loading}
              dataSource={projects}
              scroll={{ x: 900 }}
              pagination={{ pageSize: 10, hideOnSinglePage: true }}
              locale={{ emptyText: "尚无纳管项目" }}
              columns={[
                {
                  title: "项目 / 路径",
                  key: "name",
                  width: "28%",
                  render: (_, item) => (
                    <PrimaryCell
                      title={
                        <Button type="link" size="small" onClick={() => setSelected(item.id)}>
                          {item.name}
                        </Button>
                      }
                      subtitle={`${item.projectPath} · ${item.providerId}`}
                      monoSubtitle
                    />
                  ),
                },
                { title: "技术栈", dataIndex: "stack", width: 110, render: (v: string) => <SubtleChip>{formatStackLabel(v)}</SubtleChip> },
                { title: "触发白名单", render: (_, item) => <MonoText>{item.allowedTriggerRefs.join(", ") || "禁止触发"}</MonoText> },
                {
                  title: "状态",
                  width: 150,
                  render: (_, item) => (
                    <Space size={8}>
                      <StatusDot label={item.enabled ? "启用" : "停用"} tone={item.enabled ? "success" : "default"} />
                      {item.webhookManaged && <SubtleChip tone="info">Webhook</SubtleChip>}
                    </Space>
                  ),
                },
                {
                  title: "操作",
                  key: "actions",
                  align: "right",
                  width: 184,
                  render: (_, item) => (
                    <span className="vela-table-actions">
                      <Button type="text" size="small" onClick={() => setSelected(item.id)}>流水线</Button>
                      {canManage && (
                        <>
                          <Button type="text" size="small" disabled={busy} onClick={() => openEditor(item)}>编辑</Button>
                          <Popconfirm
                            title={`删除纳管项目 ${item.name}？`}
                            description="仅移除 Vela 配置，不删除 GitLab 仓库。"
                            onConfirm={() => mutate(() => gitlabHubApi.remove(item.id), () => setRefresh((value) => value + 1))}
                          >
                            <Button type="text" size="small" danger disabled={busy}>删除</Button>
                          </Popconfirm>
                        </>
                      )}
                    </span>
                  ),
                },
              ]}
            />
          </TableCard>
        </>
      ) : (
        <>
          <Breadcrumb
            items={[
              { title: <Button type="link" size="small" style={{ paddingInline: 0 }} onClick={() => setSelected(undefined)}>GitLab 项目中心</Button> },
              { title: project.name },
            ]}
          />
          {error && <InlineNotice title="GitLab 项目操作失败" detail={error} onClose={() => setError("")} />}
          <TableCard
            toolbar={
              <>
                <div className="vela-table-card-toolbar-meta">
                  <Typography.Title level={2} style={{ margin: 0, fontSize: "var(--vela-text-section)", lineHeight: "22px" }}>{project.name}</Typography.Title>
                  <MonoText>{project.projectPath}</MonoText>
                  <StatusDot label={project.enabled ? "启用" : "停用"} tone={project.enabled ? "success" : "default"} />
                </div>
                <div className="vela-table-card-toolbar-actions">
                  {connection && <Typography.Text type="secondary">{connection}</Typography.Text>}
                  <Button icon={<ReloadOutlined aria-hidden="true" />} loading={detailLoading} onClick={() => setRefresh((value) => value + 1)}>刷新流水线</Button>
                  {canManage && <Button onClick={() => openEditor(project)}>项目配置</Button>}
                  {canTrigger && (
                    <Button
                      type="primary"
                      disabled={!project.enabled || !project.allowedTriggerRefs.length || busy}
                      onClick={() => setTriggerModalOpen(true)}
                    >
                      触发流水线
                    </Button>
                  )}
                </div>
              </>
            }
          >
            <Table<PipelineRun>
              size="small"
              rowKey="pipelineId"
              dataSource={runs}
              loading={detailLoading}
              scroll={{ x: 1000 }}
              pagination={{ pageSize: 10, hideOnSinglePage: true }}
              locale={{ emptyText: "尚无已观测流水线" }}
              columns={[
                {
                  title: "流水线 / 提交",
                  dataIndex: "pipelineId",
                  width: 190,
                  render: (id: number, run) => (
                    <PrimaryCell
                      title={
                        <Button type="link" size="small" onClick={() => { setJob(undefined); setPipeline(id); }}>
                          #{id}
                        </Button>
                      }
                      subtitle={`${run.ref || "—"}${run.commitSha ? ` · ${run.commitSha.slice(0, 10)}` : ""}`}
                      monoSubtitle
                    />
                  ),
                },
                { title: "状态", width: 112, render: (_, run) => status(run.status) },
                { title: "任务汇总", render: (_, run) => <span className="vela-num-cell">{Object.entries(run.jobsSummary || {}).map(([key, count]) => `${getPipelineStatusMeta(key).label}: ${count}`).join(" · ") || "—"}</span> },
                { title: "失败任务", render: (_, run) => run.failedJobs?.length ? run.failedJobs.map((item) => <Button key={item.id} size="small" type="link" onClick={() => { setPipeline(run.pipelineId); setJob(item.id); }}>{item.name}</Button>) : "—" },
                { title: "触发人", render: (_, run) => run.triggeredBy || run.source },
                {
                  title: "操作",
                  align: "right",
                  render: (_, run) => (
                    <span className="vela-table-actions">
                      <Button type="text" size="small" onClick={() => { setJob(undefined); setPipeline(run.pipelineId); }}>查看任务</Button>
                      {run.webUrl && <Button type="link" size="small" href={run.webUrl} target="_blank" rel="noreferrer">GitLab</Button>}
                      {canTrigger && (
                        <>
                          <Button type="text" size="small" disabled={busy || !["created", "waiting_for_resource", "preparing", "pending", "running", "scheduled", "manual"].includes(run.status)} onClick={() => pipelineAction(run, "cancel")}>取消</Button>
                          <Button type="text" size="small" disabled={busy || !["failed", "canceled"].includes(run.status)} onClick={() => pipelineAction(run, "retry")}>重试</Button>
                        </>
                      )}
                    </span>
                  ),
                },
              ]}
            />
          </TableCard>
          <Modal
            title={`触发流水线 · ${project.name}`}
            open={triggerModalOpen}
            onCancel={() => setTriggerModalOpen(false)}
            onOk={submitTrigger}
            okText="触发流水线"
            okButtonProps={{ disabled: !ref || busy, loading: busy }}
            destroyOnHidden
          >
            <Form layout="vertical">
              <Form.Item label="分支 / 标签" required>
                <Select
                  aria-label="流水线 Ref"
                  showSearch
                  loading={detailLoading}
                  value={ref}
                  onChange={setRef}
                  options={[
                    { label: "分支", options: refs.branches.map((item) => ({ value: item.name, label: item.name })) },
                    { label: "标签", options: refs.tags.map((item) => ({ value: item.name, label: item.name })) },
                  ]}
                />
              </Form.Item>
              <Form.Item label="触发变量（JSON，覆盖项目默认值）">
                <Input.TextArea value={variablesText} onChange={(event) => setVariablesText(event.target.value)} rows={3} disabled={busy} />
              </Form.Item>
            </Form>
          </Modal>
          <Drawer
            title={pipeline !== undefined ? `流水线 #${pipeline} · 任务与日志` : "任务与日志"}
            open={pipeline !== undefined}
            onClose={() => { setPipeline(undefined); setJob(undefined); }}
            width={700}
          >
            <div className="vela-table-surface" style={{ marginBottom: 16 }}>
              <Table<GitLabJob>
                size="small"
                rowKey="id"
                loading={jobsLoading}
                dataSource={jobs}
                pagination={false}
                scroll={{ x: 520, y: 240 }}
                locale={{ emptyText: "此流水线暂无任务" }}
                columns={[
                  { title: "任务名称", dataIndex: "name" },
                  { title: "阶段", dataIndex: "stage" },
                  { title: "状态", render: (_, item) => status(item.status) },
                  { title: "操作", render: (_, item) => <Button size="small" type={job === item.id ? "primary" : "default"} onClick={() => setJob(item.id)}>查看日志 #{item.id}</Button> },
                ]}
              />
            </div>
            {job !== undefined && (
              <section aria-label="任务日志" className="gitlab-hub-log-section">
                <div className="gitlab-hub-log-bar">
                  <Typography.Title level={5}>任务 #{job} · 最近 {log?.lines || 200} 行</Typography.Title>
                  <Space size="small">
                    <Input
                      size="small"
                      aria-label="过滤任务日志"
                      placeholder="按关键字过滤日志"
                      allowClear
                      value={logFilter}
                      onChange={(event) => setLogFilter(event.target.value)}
                      style={{ width: 190 }}
                    />
                    <Button size="small" disabled={!filteredLogTail} onClick={() => void copyJobLog()}>
                      复制日志
                    </Button>
                  </Space>
                </div>
                {logLoading ? (
                  <Typography.Text type="secondary">正在读取日志…</Typography.Text>
                ) : (
                  <>
                    <pre className="gitlab-hub-log">{filteredLogTail || "暂无匹配的日志内容"}</pre>
                    {log?.truncated && <Typography.Text type="secondary">仅显示日志尾部</Typography.Text>}
                  </>
                )}
              </section>
            )}
          </Drawer>
        </>
      )}
      <Drawer
        title={editing === "new" ? "纳管 GitLab 项目" : "编辑纳管配置"}
        open={Boolean(canManage && editing)}
        onClose={() => setEditing(undefined)}
        width={580}
        destroyOnHidden
        footer={
          <Space wrap>
            <Button disabled={busy} onClick={() => setEditing(undefined)}>取消编辑</Button>
            {editorStep > 0 && <Button disabled={busy} onClick={() => setEditorStep(editorStep - 1)}>上一步</Button>}
            {editorStep < 2 ? <Button type="primary" onClick={() => void advanceEditor()}>下一步</Button>
              : <Button type="primary" loading={busy} onClick={() => form.submit()}>保存纳管配置</Button>}
          </Space>
        }
      >
        <FlowSteps name="项目纳管流程" labels={["选择项目", "配置联动", "确认纳管"]} current={editorStep} />
        {error && <InlineNotice title={error} />}
        <Form form={form} layout="vertical" onFinish={save} disabled={busy}>
          <div className="flow-panel" hidden={editorStep !== 0}>
          <div className="gitlab-hub-fields">
            <Form.Item name="providerId" label="GitLab 代码源" rules={[{ required: true, message: "请选择 GitLab 代码源" }]}>
              <Select
                aria-label="选择 GitLab 代码源"
                loading={providersLoading}
                disabled={editing !== "new"}
                placeholder={providers.length ? "选择已启用的 GitLab 代码源" : "尚无可用代码源，请先在代码源接入中配置"}
                options={providers.map((item) => ({ value: item.id, label: item.name ? `${item.name} (${item.id})` : item.id }))}
                onChange={() => {
                  setRemoteSearch("");
                  form.setFieldsValue({ projectId: undefined, projectPath: undefined });
                }}
              />
            </Form.Item>
            {editing === "new" && !manualProjectEntry && (
              <Form.Item
                label="选择 GitLab 项目"
                required
                className="is-wide"
                extra={
                  <Space size={8} wrap>
                    <span>
                      {watchedProjectId && watchedProjectPath
                        ? `已选：${watchedProjectPath} (#${watchedProjectId})`
                        : "从当前代码源可见项目目录搜索并选择，自动带出项目 ID 与路径。"}
                    </span>
                    <Button type="link" size="small" style={{ paddingInline: 0, height: "auto" }} onClick={() => setManualProjectEntry(true)}>
                      改为手动填写
                    </Button>
                  </Space>
                }
              >
                <Select<number>
                  aria-label="选择 GitLab 项目"
                  showSearch
                  filterOption={false}
                  loading={remoteLoading}
                  disabled={!watchedProviderId}
                  value={watchedProjectId}
                  placeholder={watchedProviderId ? "搜索项目名或路径并选择" : "请先选择 GitLab 代码源"}
                  onSearch={setRemoteSearch}
                  onChange={selectRemoteProject}
                  notFoundContent={remoteError ? "拉取目录失败，可点击下方手动填写" : "没有匹配的 GitLab 项目"}
                  options={remoteProjects.map((item) => {
                    const alreadyManaged = managedKeys.has(`${watchedProviderId}:${item.id}`);
                    const pathLabel = item.pathWithNamespace || item.name;
                    return {
                      value: item.id,
                      disabled: alreadyManaged,
                      label: alreadyManaged ? `${pathLabel} (#${item.id}) · 已纳管` : `${pathLabel} (#${item.id})`,
                    };
                  })}
                />
              </Form.Item>
            )}
            {remoteError && editing === "new" && (
              <div className="is-wide" style={{ marginBottom: 12 }}>
                <InlineNotice title="无法拉取 GitLab 项目目录" detail={remoteError} onClose={() => setRemoteError("")} />
              </div>
            )}
            {(editing !== "new" || manualProjectEntry) ? (
              <>
                <Form.Item
                  name="projectId"
                  label="GitLab 项目 ID"
                  rules={[{ required: true, message: "请选择或填写 GitLab 项目 ID" }]}
                  extra={editing === "new" ? (
                    <Button type="link" size="small" style={{ paddingInline: 0, height: "auto" }} onClick={() => setManualProjectEntry(false)}>
                      返回目录选择
                    </Button>
                  ) : undefined}
                >
                  <InputNumber min={1} precision={0} style={{ width: "100%" }} disabled={editing !== "new"} />
                </Form.Item>
                <Form.Item name="projectPath" label="GitLab 项目路径" rules={[{ required: true, whitespace: true, message: "请选择或填写项目路径" }]}>
                  <Input disabled={editing !== "new"} placeholder="例如 platform/location-engine" />
                </Form.Item>
              </>
            ) : (
              <>
                <Form.Item name="projectId" hidden rules={[{ required: true, message: "请先从下拉目录选择一个 GitLab 项目" }]}><InputNumber /></Form.Item>
                <Form.Item name="projectPath" hidden rules={[{ required: true, whitespace: true }]}><Input /></Form.Item>
              </>
            )}
            <Form.Item name="name" label="展示名称" rules={[{ required: true, whitespace: true, message: "请输入项目展示名称" }]}>
              <Input aria-label="项目名称" placeholder="选择项目后自动填充，可自定义" />
            </Form.Item>
            <Form.Item name="stack" label="技术栈" rules={[{ required: true }]}>
              <Select aria-label="技术栈" options={["go", "node", "python", "java", "mixed"].map((value) => ({ value, label: formatStackLabel(value) }))} />
            </Form.Item>
            <Form.Item name="componentId" label="关联组件 ID">
              <Input placeholder="例如 location-engine（可选）" />
            </Form.Item>
          </div>
          </div>
          <div className="flow-panel" hidden={editorStep !== 1}>
          <div className="gitlab-hub-fields">
            <Form.Item name="allowedTriggerRefs" label="允许触发的分支/标签（支持通配符）">
              <Select mode="tags" tokenSeparators={[","]} placeholder="例如 main, release/*" />
            </Form.Item>
            <Form.Item name="notificationRouteIds" label="通知路由">
              <Select
                mode="tags"
                tokenSeparators={[","]}
                placeholder="选择已配置的通知路由"
                options={routes.map((route) => ({ value: route.id, label: `${route.name} (${route.id})` }))}
              />
            </Form.Item>
            <Form.Item name="notifyOn" label="通知状态">
              <Select
                mode="multiple"
                options={["success", "failed", "canceled"].map((value) => ({
                  value,
                  label: getPipelineStatusMeta(value).label,
                }))}
              />
            </Form.Item>
            <Form.Item name="enabled" label="启用项目" valuePropName="checked"><Switch /></Form.Item>
            <Form.Item name="webhookManaged" label="Webhook 托管" extra="保存时自动创建或更新流水线回调。关闭托管将移除托管回调，改用轮询。" valuePropName="checked"><Switch /></Form.Item>
          </div>
          <Collapse
            ghost
            size="small"
            items={[
              {
                key: "default-vars",
                forceRender: true,
                label: "默认触发变量（JSON，可选）",
                children: (
                  <Form.Item
                    name="variablesText"
                    rules={[{ validator: (_, value: string) => { try { parseVariables(value); return Promise.resolve(); } catch { return Promise.reject(new Error("请输入 JSON 字符串键值对象")); } } }]}
                  >
                    <Input.TextArea rows={3} />
                  </Form.Item>
                ),
              },
            ]}
          />
          </div>
          {editorStep === 2 && <div className="flow-panel">
            <p className="flow-summary">{form.getFieldValue("providerId")} / {form.getFieldValue("projectPath")} · #{form.getFieldValue("projectId")}</p>
            <dl className="gate-qa-details">
              <dt>项目状态</dt><dd>{form.getFieldValue("enabled") ? "启用" : "停用"}</dd>
              <dt>允许触发</dt><dd>{form.getFieldValue("allowedTriggerRefs")?.join("、") || "未设置"}</dd>
              <dt>Webhook</dt><dd>{form.getFieldValue("webhookManaged") ? "保存时创建或更新流水线回调" :
                editing && editing !== "new" && editing.webhookManaged ? "移除已托管回调，改为轮询" : "仅轮询"}</dd>
              <dt>通知路由</dt><dd>{form.getFieldValue("notificationRouteIds")?.join("、") || "未选择"}</dd>
              <dt>通知状态</dt><dd>{form.getFieldValue("notifyOn")?.map((value: string) => getPipelineStatusMeta(value).label).join("、") || "未选择"}</dd>
            </dl>
          </div>}
        </Form>
      </Drawer>
    </section>
  );
}
