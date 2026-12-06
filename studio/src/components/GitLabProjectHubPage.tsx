import { useEffect, useRef, useState } from "react";
import { Alert, Button, Empty, Form, Input, InputNumber, Popconfirm, Select, Space, Switch, Table, Tag, Typography } from "antd";
import type { GitLabJob } from "../types/vela";
import { translateError } from "../lib/i18n";
import { getPipelineStatusMeta } from "../lib/statusLabels";
import { gitlabHubApi, type JobLogTail, type ManagedGitLabProject, type PipelineRun, type ProjectRefs } from "../lib/gitlabHubApi";
import "./gitlab-project-hub-page.css";

export interface GitLabProjectHubPageProps { canManage: boolean; canTrigger: boolean }
type EditorValues = ManagedGitLabProject & { variablesText: string };
const failureText = (error: unknown) => translateError(error instanceof Error ? error : { code: "REQUEST_FAILED" });
function parseVariables(text: string): Record<string, string> {
  const value: unknown = JSON.parse(text || "{}");
  if (!value || Array.isArray(value) || typeof value !== "object" || Object.values(value).some(item => typeof item !== "string")) throw new Error("variables");
  return value as Record<string, string>;
}
function status(value?: string) { const meta = getPipelineStatusMeta(value); return <Tag color={meta.color}>{meta.label}</Tag>; }

// Reuse Studio's compact Ant Design vocabulary; state colour belongs to pipeline facts.
export function GitLabProjectHubPage({ canManage, canTrigger }: GitLabProjectHubPageProps) {
  const [projects, setProjects] = useState<ManagedGitLabProject[]>([]);
  const [selected, setSelected] = useState<string>();
  const [runs, setRuns] = useState<PipelineRun[]>([]);
  const [refs, setRefs] = useState<ProjectRefs>({ branches: [], tags: [] });
  const [ref, setRef] = useState<string>();
  const [pipeline, setPipeline] = useState<number>();
  const [jobs, setJobs] = useState<GitLabJob[]>([]);
  const [job, setJob] = useState<number>();
  const [log, setLog] = useState<JobLogTail>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [jobsLoading, setJobsLoading] = useState(false);
  const [logLoading, setLogLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [editing, setEditing] = useState<ManagedGitLabProject | "new">();
  const [variablesText, setVariablesText] = useState("{}");
  const [form] = Form.useForm<EditorValues>();
  const current = useRef({ selected, pipeline, job });
  current.current = { selected, pipeline, job };
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);
  useEffect(() => {
    let active = true;
    setLoading(true);
    gitlabHubApi.list().then(items => { if (active) { setProjects(items); setSelected(old => items.some(item => item.id === old) ? old : items[0]?.id); } }).catch(err => { if (active) setError(failureText(err)); }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [refresh]);
  useEffect(() => {
    let active = true;
    setRuns([]); setRefs({ branches: [], tags: [] }); setRef(undefined); setPipeline(undefined); setJob(undefined); setVariablesText("{}"); setError("");
    if (!selected) { setDetailLoading(false); return; }
    setDetailLoading(true);
    Promise.all([gitlabHubApi.refs(selected), gitlabHubApi.pipelines(selected)]).then(([nextRefs, nextRuns]) => {
      if (active) { setRefs(nextRefs); setRuns(nextRuns); setRef(nextRefs.branches[0]?.name || nextRefs.tags[0]?.name); }
    }).catch(err => { if (active) setError(failureText(err)); }).finally(() => { if (active) setDetailLoading(false); });
    return () => { active = false; };
  }, [selected, refresh]);
  useEffect(() => {
    let active = true;
    setJobs([]);
    if (!selected || pipeline === undefined) { setJobsLoading(false); return; }
    setJobsLoading(true);
    gitlabHubApi.jobs(selected, pipeline).then(items => { if (active) setJobs(items); }).catch(err => { if (active) setError(failureText(err)); }).finally(() => { if (active) setJobsLoading(false); });
    return () => { active = false; };
  }, [selected, pipeline]);
  useEffect(() => {
    let active = true; setLog(undefined);
    if (!selected || job === undefined) { setLogLoading(false); return; }
    setLogLoading(true);
    gitlabHubApi.log(selected, job).then(value => { if (active) setLog(value); }).catch(err => { if (active) setError(failureText(err)); }).finally(() => { if (active) setLogLoading(false); });
    return () => { active = false; };
  }, [selected, pipeline, job]);
  const project = projects.find(item => item.id === selected);
  async function mutate(action: () => Promise<unknown>, after?: () => void) {
    setBusy(true); setError("");
    try { await action(); if (mounted.current) after?.(); }
    catch (err) { if (mounted.current) setError(failureText(err)); }
    finally { if (mounted.current) setBusy(false); }
  }
  function openEditor(value: ManagedGitLabProject | "new") {
    setEditing(value);
    form.resetFields();
    form.setFieldsValue(value === "new" ? { stack: "mixed", enabled: true, webhookManaged: false, allowedTriggerRefs: [], notificationRouteIds: [], notifyOn: ["success", "failed"], variablesText: "{}" } : { ...value, variablesText: JSON.stringify(value.defaultVariables || {}, null, 2) });
  }
  async function save(values: EditorValues) {
    if (!canManage || !editing) return;
    const { variablesText: text, ...fields } = values;
    const body = { ...fields, defaultVariables: parseVariables(text), id: editing === "new" ? "" : editing.id };
    await mutate(() => editing === "new" ? gitlabHubApi.create(body) : gitlabHubApi.update(editing.id, body), () => { setEditing(undefined); setRefresh(value => value + 1); });
  }
  async function pipelineAction(run: PipelineRun, action: "cancel" | "retry") {
    if (!canTrigger || !selected) return;
    const id = selected;
    await mutate(() => gitlabHubApi.action(id, run.pipelineId, action), () => { if (current.current.selected === id) setRefresh(value => value + 1); });
  }
  return <section className="gitlab-project-hub" aria-label="GitLab 项目中心">
    <div className="vela-panel-bar gitlab-hub-toolbar"><Typography.Title level={2}>GitLab 项目中心</Typography.Title><Space wrap><Button loading={loading || detailLoading} onClick={() => setRefresh(value => value + 1)}>刷新项目与流水线</Button>{canManage && <Button type="primary" onClick={() => openEditor("new")}>纳管项目</Button>}</Space></div>
    {error && <Alert type="error" showIcon message="GitLab 项目操作失败" description={error} closable onClose={() => setError("")} />}
    <div className="vela-table-surface">
      <Table<ManagedGitLabProject> size="small" rowKey="id" loading={loading} dataSource={projects} scroll={{ x: 900 }} pagination={{ pageSize: 5, showSizeChanger: false }} locale={{ emptyText: "尚无纳管项目，请管理员添加 GitLab 项目" }} columns={[
        { title: "项目", key: "name", render: (_, item) => <Button type={item.id === selected ? "default" : "link"} onClick={() => setSelected(item.id)}>{item.name}</Button> },
        { title: "GitLab 路径", dataIndex: "projectPath" }, { title: "Provider", dataIndex: "providerId" }, { title: "技术栈", dataIndex: "stack" },
        { title: "触发白名单", render: (_, item) => item.allowedTriggerRefs.join(", ") || "禁止触发" },
        { title: "状态", render: (_, item) => <Space><Tag color={item.enabled ? "success" : "default"}>{item.enabled ? "启用" : "停用"}</Tag>{item.webhookManaged && <Tag>Webhook 托管</Tag>}</Space> },
        ...(canManage ? [{ title: "管理", key: "actions", render: (_: unknown, item: ManagedGitLabProject) => <Space><Button size="small" disabled={busy} onClick={() => openEditor(item)}>编辑</Button><Popconfirm title={`删除纳管项目 ${item.name}？`} description="删除 Vela 纳管配置，不删除 GitLab 项目。" onConfirm={() => mutate(() => gitlabHubApi.remove(item.id), () => setRefresh(value => value + 1))}><Button size="small" danger disabled={busy}>删除</Button></Popconfirm></Space> }] : []),
      ]} />
    </div>
    {canManage && editing && <div className="gitlab-hub-editor"><Typography.Title level={5}>{editing === "new" ? "纳管 GitLab 项目" : "编辑纳管配置"}</Typography.Title>
      <Form form={form} layout="vertical" onFinish={save} disabled={busy}>
        <div className="gitlab-hub-fields">
          <Form.Item name="name" label="项目名称" rules={[{ required: true, whitespace: true }]}><Input /></Form.Item>
          <Form.Item name="providerId" label="Provider ID" rules={[{ required: true, whitespace: true }]}><Input disabled={editing !== "new"} /></Form.Item>
          <Form.Item name="projectId" label="GitLab 项目 ID" rules={[{ required: true }]}><InputNumber min={1} precision={0} disabled={editing !== "new"} /></Form.Item>
          <Form.Item name="projectPath" label="GitLab 项目路径" rules={[{ required: true, whitespace: true }]}><Input disabled={editing !== "new"} /></Form.Item>
          <Form.Item name="stack" label="技术栈" rules={[{ required: true }]}><Select options={["go", "node", "python", "java", "mixed"].map(value => ({ value, label: value }))} /></Form.Item>
          <Form.Item name="componentId" label="关联组件 ID"><Input /></Form.Item>
          <Form.Item name="allowedTriggerRefs" label="允许触发的 Ref（支持 glob）"><Select mode="tags" tokenSeparators={[","]} /></Form.Item>
          <Form.Item name="notificationRouteIds" label="通知路由 ID"><Select mode="tags" tokenSeparators={[","]} /></Form.Item>
          <Form.Item name="notifyOn" label="通知状态"><Select mode="multiple" options={["success", "failed", "canceled"].map(value => ({ value, label: value }))} /></Form.Item>
          <Form.Item name="enabled" label="启用项目" valuePropName="checked"><Switch /></Form.Item>
          <Form.Item name="webhookManaged" label="Webhook 托管" valuePropName="checked"><Switch /></Form.Item>
        </div>
        <Form.Item name="variablesText" label="默认变量（JSON 字符串键值对象）" rules={[{ validator: (_, value: string) => { try { parseVariables(value); return Promise.resolve(); } catch { return Promise.reject(new Error("请输入 JSON 对象，且所有变量值必须为字符串")); } } }]}><Input.TextArea rows={4} /></Form.Item>
        <Space><Button htmlType="submit" type="primary" loading={busy}>保存纳管配置</Button><Button onClick={() => setEditing(undefined)}>取消编辑</Button></Space>
      </Form></div>}
    {project ? <>
      <Typography.Title level={5}>{project.name} · 流水线</Typography.Title>
      <div className="gitlab-hub-toolbar"><Select aria-label="流水线 Ref" showSearch loading={detailLoading} value={ref} onChange={setRef} style={{ minWidth: 180, maxWidth: "100%" }} options={[
        { label: "分支", options: refs.branches.map(item => ({ value: item.name, label: item.name })) },
        { label: "标签", options: refs.tags.map(item => ({ value: item.name, label: item.name })) },
      ]} />{canTrigger && <Button type="primary" disabled={!ref || !project.enabled || !project.allowedTriggerRefs.length || busy || detailLoading} onClick={() => {
        if (!selected || !ref) return;
        let variables: Record<string, string>;
        try { variables = parseVariables(variablesText); } catch { setError("触发变量必须是 JSON 字符串键值对象"); return; }
        const id = selected;
        void mutate(() => gitlabHubApi.trigger(id, ref, variables), () => { if (current.current.selected === id) setRefresh(value => value + 1); });
      }}>触发流水线</Button>}</div>
      {canTrigger && <Form layout="vertical"><Form.Item label="本次触发变量（JSON，覆盖项目默认值）"><Input.TextArea value={variablesText} onChange={event => setVariablesText(event.target.value)} rows={2} disabled={busy} /></Form.Item></Form>}
      <div className="vela-table-surface">
        <Table<PipelineRun> size="small" rowKey="pipelineId" dataSource={runs} loading={detailLoading} scroll={{ x: 1000 }} pagination={{ pageSize: 8, showSizeChanger: false }} locale={{ emptyText: "此项目尚无已观测流水线" }} columns={[
          { title: "Pipeline", dataIndex: "pipelineId", render: (id: number) => <Button type="link" onClick={() => { setJob(undefined); setPipeline(id); }}>#{id}</Button> },
          { title: "状态", render: (_, run) => status(run.status) }, { title: "Ref", dataIndex: "ref" }, { title: "Commit", render: (_, run) => <code>{run.commitSha?.slice(0, 12)}</code> },
          { title: "Job 汇总", render: (_, run) => Object.entries(run.jobsSummary || {}).map(([key, count]) => `${key}: ${count}`).join(" · ") || "尚未观测" },
          { title: "失败 Jobs", render: (_, run) => run.failedJobs?.map(item => <Button key={item.id} size="small" type="link" onClick={() => { setPipeline(run.pipelineId); setJob(item.id); }}>{item.name} ({item.stage || "未分阶段"})</Button>) },
          { title: "来源 / 触发人", render: (_, run) => `${run.source} / ${run.triggeredBy || "-"}` },
          { title: "操作", render: (_, run) => <Space wrap><Button size="small" onClick={() => { setJob(undefined); setPipeline(run.pipelineId); }}>查看 Jobs</Button>{run.webUrl && <a href={run.webUrl} target="_blank" rel="noreferrer">GitLab</a>}{canTrigger && <><Button size="small" disabled={busy || !["created", "waiting_for_resource", "preparing", "pending", "running", "scheduled", "manual"].includes(run.status)} onClick={() => pipelineAction(run, "cancel")}>取消</Button><Button size="small" disabled={busy || !["failed", "canceled"].includes(run.status)} onClick={() => pipelineAction(run, "retry")}>重试</Button></>}</Space> },
        ]} />
      </div>
      {pipeline !== undefined && <><Typography.Title level={5}>Pipeline #{pipeline} · Jobs</Typography.Title><div className="vela-table-surface"><Table<GitLabJob> size="small" rowKey="id" loading={jobsLoading} dataSource={jobs} pagination={false} scroll={{ x: 600, y: 280 }} locale={{ emptyText: "此流水线暂无 Jobs" }} columns={[
        { title: "Job", dataIndex: "name" }, { title: "阶段", dataIndex: "stage" }, { title: "状态", render: (_, item) => status(item.status) }, { title: "操作", render: (_, item) => <Button size="small" onClick={() => setJob(item.id)}>查看日志 #{item.id}</Button> },
      ]} /></div></>}
      {job !== undefined && <section aria-label="Job 日志"><Typography.Title level={5}>Job #{job} · 最近 200 行</Typography.Title>{logLoading ? <Typography.Text>正在读取 Job 日志…</Typography.Text> : <><pre className="gitlab-hub-log">{log?.tail || "暂无日志内容"}</pre>{log?.truncated && <Typography.Text type="secondary">仅显示日志尾部，前文已截断</Typography.Text>}</>}</section>}
    </> : !loading && <Empty description="选择纳管项目后查看流水线与日志" />}
  </section>;
}
