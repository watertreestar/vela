import { useEffect, useState } from "react";
import { Alert, AutoComplete, Button, Form, Input, InputNumber, Select, Space, Table, Tabs, Tag, Typography } from "antd";
import { ApiError, componentBuildAction, createComponentBuildRequest, downloadComponentVersion, getComponentBuildPolicy, listComponentBuildRequests, listComponentVersions } from "../lib/api";
import type { ComponentBuildPolicy, ComponentBuildRequest, ComponentExpectedOutput, ComponentVersion } from "../types/vela";
import { ArtifactStoragePage } from "./ArtifactStoragePage";
import "./component-delivery-page.css";

function errorText(error: unknown): string { return error instanceof ApiError ? `${error.code}: ${error.message}` : error instanceof Error ? error.message : String(error); }
const choices = (values: string[]) => values.map((value) => ({ value, label: value }));

export function ComponentDeliveryPage({ canManage = false, canOperate = false }: { canManage?: boolean; canOperate?: boolean }) {
  const [policies, setPolicies] = useState<ComponentBuildPolicy[]>([]);
  const [requests, setRequests] = useState<ComponentBuildRequest[]>([]);
  const [versions, setVersions] = useState<ComponentVersion[]>([]);
  const [total, setTotal] = useState(0);
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [policyIndex, setPolicyIndex] = useState<number>();
  const [ref, setRef] = useState("");
  const [expected, setExpected] = useState<ComponentExpectedOutput[]>([{ componentId: "", version: "", platform: "" }]);
  const [variables, setVariables] = useState<Record<string, string>>({});
  const [idempotencyKey, setIdempotencyKey] = useState(() => crypto.randomUUID());
  const [resolution, setResolution] = useState<Record<string, { pipelineId?: number; reason?: string }>>({});
  const policy = policyIndex === undefined ? undefined : policies[policyIndex];
  async function refresh() {
    setLoading(true); setError("");
    const results = await Promise.allSettled([getComponentBuildPolicy(), listComponentBuildRequests(), listComponentVersions(search, offset)]);
    if (results[0].status === "fulfilled") setPolicies(results[0].value || []);
    if (results[1].status === "fulfilled") setRequests(results[1].value || []);
    if (results[2].status === "fulfilled") { setVersions(results[2].value.items || []); setTotal(results[2].value.total); }
    setError(results.flatMap((result) => result.status === "rejected" ? [errorText(result.reason)] : []).join("；"));
    setLoading(false);
  }
  useEffect(() => { void refresh(); }, [search, offset]);
  async function mutate(action: () => Promise<unknown>) { setBusy(true); setError(""); try { await action(); await refresh(); } catch (cause) { setError(errorText(cause)); } finally { setBusy(false); } }
  function editExpected(index: number, patch: Partial<ComponentExpectedOutput>) { setExpected((rows) => rows.map((row, position) => position === index ? { ...row, ...patch } : row)); setIdempotencyKey(crypto.randomUUID()); }
  const valid = Boolean(policy && ref.trim() && expected.length && expected.every((row) => policy.componentIds.includes(row.componentId) && policy.platforms.includes(row.platform) && row.version.trim()) && new Set(expected.map((row) => `${row.componentId}\u0000${row.version}\u0000${row.platform}`)).size === expected.length);
  return <div className="component-delivery">
    <div className="storage-editor-heading"><Typography.Title level={2}>组件交付</Typography.Title><Button onClick={() => void refresh()} loading={loading} disabled={busy}>刷新目录与请求</Button></div>
    {error && <Alert type="error" showIcon message="组件交付操作未完成" description={error} />}
    <Tabs items={[
      { key: "catalog", label: "组件目录", children: <>
        <Input.Search aria-label="搜索组件目录" placeholder="搜索组件、版本或平台" allowClear onSearch={(value) => { setSearch(value); setOffset(0); }} />
        <Table<ComponentVersion> size="small" loading={loading} dataSource={versions} rowKey={(row) => row.id || `${row.output.componentId}:${row.output.version}:${row.output.platform}`} scroll={{ x: 1100 }} locale={{ emptyText: search ? "没有匹配的组件，请调整搜索条件。" : "尚无组件版本，提交构建后等待清单与文件验证。" }} pagination={{ current: offset / 50 + 1, pageSize: 50, total, showSizeChanger: false, onChange: (page) => setOffset((page - 1) * 50) }} columns={[
          { title: "组件 / 目录 ID", render: (_, row) => <><div>{row.output.componentId}</div><Typography.Text copyable={Boolean(row.id)}>{row.id || "历史记录，无目录 ID"}</Typography.Text></> }, { title: "版本", render: (_, row) => row.output.version }, { title: "平台", render: (_, row) => row.output.platform },
          { title: "验证", render: (_, row) => <Tag color={row.verification?.status === "verified" ? "success" : "warning"}>{row.verification?.status === "verified" ? "已验证" : "历史版本，未验证"}</Tag> },
          { title: "位置 / 字节", render: (_, row) => <><div>{row.location?.backend || "历史声明"} / {row.output.objectKey}</div><div>{row.output.size.toLocaleString()} B</div></> },
          { title: "SHA-256 / 来源", render: (_, row) => <><span className="component-digest">{row.output.sha256}</span>{row.gitlab && <div>Project {row.gitlab.projectId} / Pipeline {row.gitlab.pipelineId} / Job {row.gitlab.jobId}<br />{row.gitlab.commit}</div>}</> },
          { title: "下载", render: (_, row) => <Button size="small" disabled={!row.id || row.verification?.status !== "verified" || busy} onClick={() => void mutate(() => downloadComponentVersion(row.id || "", row.output.objectKey.split("/").at(-1) || "component"))}>授权下载</Button> },
        ]} />
      </> },
      { key: "requests", label: "构建请求", children: <>
        {!canOperate && <Alert type="info" message="只读视图，只有操作员或管理员可以提交、取消和重试请求。" />}
        {!loading && policies.length === 0 && <Alert type="info" message="尚未配置组件构建策略，创建请求已禁用。请联系管理员配置允许的项目、Ref、组件和平台。" />}
        <Form layout="vertical" disabled={!canOperate || busy || loading} onFinish={() => { if (!policy || !valid) return; void mutate(async () => { await createComponentBuildRequest({ providerId: policy.providerId, project: policy.project, ref, expected, variables }, idempotencyKey); setIdempotencyKey(crypto.randomUUID()); }); }}>
          <div className="storage-form-grid"><Form.Item label="允许的项目" required><Select aria-label="允许的项目" value={policyIndex} options={policies.map((item, index) => ({ value: index, label: `${item.providerId} / ${item.project}` }))} onChange={(value: number) => { setPolicyIndex(value); setRef(""); setExpected([{ componentId: "", version: "", platform: "" }]); setVariables({}); setIdempotencyKey(crypto.randomUUID()); }} /></Form.Item>
          <Form.Item label="Ref" required extra={`允许规则：${policy?.refs.join("、") || "未选择项目"}`}><AutoComplete aria-label="组件构建 Ref" value={ref} options={choices((policy?.refs || []).filter((value) => !/[?*[]/.test(value)))} onChange={(value: string) => { setRef(value); setIdempotencyKey(crypto.randomUUID()); }} placeholder="输入规则允许的分支或标签" /></Form.Item></div>
          {expected.map((row, index) => <div className="component-expected" key={index}>
            <Form.Item required label="组件"><Select aria-label={`组件 ${index + 1}`} value={row.componentId || undefined} options={choices(policy?.componentIds || [])} onChange={(value: string) => editExpected(index, { componentId: value })} /></Form.Item>
            <Form.Item required label="版本"><Input aria-label={`版本 ${index + 1}`} value={row.version} onChange={(event) => editExpected(index, { version: event.target.value })} /></Form.Item>
            <Form.Item required label="平台"><Select aria-label={`平台 ${index + 1}`} value={row.platform || undefined} options={choices(policy?.platforms || [])} onChange={(value: string) => editExpected(index, { platform: value })} /></Form.Item>
            <Button disabled={expected.length === 1 || !canOperate || busy} onClick={() => { setExpected((rows) => rows.filter((_, position) => position !== index)); setIdempotencyKey(crypto.randomUUID()); }}>移除</Button>
          </div>)}
          {(policy?.variableKeys || []).map((key) => <Form.Item key={key} label={key}><Input aria-label={`构建变量 ${key}`} value={variables[key] || ""} onChange={(event) => { setVariables((current) => ({ ...current, [key]: event.target.value })); setIdempotencyKey(crypto.randomUUID()); }} /></Form.Item>)}
          <Space wrap><Button disabled={!policy || !canOperate || busy} onClick={() => { setExpected((rows) => [...rows, { componentId: "", version: "", platform: "" }]); setIdempotencyKey(crypto.randomUUID()); }}>添加预期输出</Button><Button type="primary" htmlType="submit" loading={busy} disabled={!canOperate || !valid || loading}>创建构建请求</Button></Space>
        </Form>
        <Table<ComponentBuildRequest> size="small" dataSource={requests} rowKey="id" loading={loading} scroll={{ x: 950 }} locale={{ emptyText: "尚无组件构建请求。" }} columns={[
          { title: "请求 / 项目", render: (_, row) => <><div>{row.id}</div><div>{row.projectPath} / {row.ref}</div><div>{row.commitSha}</div></> },
          { title: "预期输出", render: (_, row) => (row.expected || []).map((item) => <div key={`${item.componentId}:${item.version}:${item.platform}`}>{item.componentId} {item.version} / {item.platform}</div>) },
          { title: "状态", render: (_, row) => <><Tag>{row.status}</Tag><div>Pipeline: {row.pipelineId || "未绑定"} / Job: {row.jobId || "未绑定"}</div><div>{row.updatedAt}</div>{row.deadline && <div>截止：{row.deadline}</div>}</> },
          { title: "错误", render: (_, row) => <><div>{row.errorCode}</div><div>{row.message}</div>{row.cancellationError && <div>取消错误：{row.cancellationError}</div>}</> },
          { title: "操作", render: (_, row) => <Space direction="vertical">
            {!["succeeded", "failed", "canceled"].includes(row.status) && <Button size="small" disabled={!canOperate || busy} onClick={() => void mutate(() => componentBuildAction(row.id, "cancel"))}>取消</Button>}
            {["failed", "canceled"].includes(row.status) && <Button size="small" disabled={!canOperate || busy} onClick={() => void mutate(() => componentBuildAction(row.id, "retry"))}>重试为新请求</Button>}
            {row.status === "submission_unknown" && canManage && <>
              <InputNumber aria-label={`Pipeline ID ${row.id}`} min={1} precision={0} value={resolution[row.id]?.pipelineId} disabled={busy} onChange={(value) => setResolution((current) => ({ ...current, [row.id]: { ...current[row.id], pipelineId: value ?? undefined } }))} />
              <Button size="small" disabled={busy || !resolution[row.id]?.pipelineId || !Number.isSafeInteger(resolution[row.id]?.pipelineId)} onClick={() => void mutate(() => componentBuildAction(row.id, "bind-pipeline", { pipelineId: resolution[row.id]?.pipelineId || 0 }))}>绑定 Pipeline</Button>
              <Input aria-label={`失败原因 ${row.id}`} value={resolution[row.id]?.reason || ""} disabled={busy} onChange={(event) => setResolution((current) => ({ ...current, [row.id]: { ...current[row.id], reason: event.target.value } }))} placeholder="人工判定失败原因" />
              <Button danger size="small" disabled={busy || !resolution[row.id]?.reason?.trim()} onClick={() => void mutate(() => componentBuildAction(row.id, "fail", { reason: resolution[row.id]?.reason?.trim() || "" }))}>标记失败</Button>
            </>}
          </Space> },
        ]} />
      </> },
      { key: "output", label: "输出存储", children: <ArtifactStoragePage canManage={canManage} /> },
      { key: "input", label: "输入存储", children: <ArtifactStoragePage canManage={canManage} input /> },
    ]} />
  </div>;
}
