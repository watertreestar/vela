import { useEffect, useMemo, useState } from "react";
import { Alert, Badge, Button, Descriptions, Empty, Form, Input, List, Modal, Popconfirm, Select, Space, Spin, Tag, Typography, message } from "antd";
import { CheckCircleOutlined, DeleteOutlined, PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import {
  createSecretReference, deleteSecretReference, getSecretReferenceReadiness,
  listSecretReferences, updateSecretReference, verifySecretReference,
} from "../lib/api";
import "./secret-reference-page.css";

const { Title, Text } = Typography;
const emptyForm = { id: "", name: "", secretRef: "", purpose: "", owner: "", status: "enabled", version: "", rotatedAt: "", expiresAt: "" };

function when(value) { return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—"; }
function toInputTime(value) { return value ? new Date(value).toISOString().slice(0, 16) : ""; }
function toPayload(form) {
  return {
    ...form,
    id: form.id.trim(), name: form.name.trim(), secretRef: form.secretRef.trim(),
    purpose: form.purpose.trim(), owner: form.owner.trim(), version: form.version.trim(),
    rotatedAt: form.rotatedAt ? new Date(form.rotatedAt).toISOString() : null,
    expiresAt: form.expiresAt ? new Date(form.expiresAt).toISOString() : null,
  };
}
function health(reference) {
  if (reference.status !== "enabled") return ["已停用", "default"];
  if (reference.expiresAt && Date.parse(reference.expiresAt) <= Date.now()) return ["已过期", "error"];
  if (!reference.lastCheckAt) return ["未验证", "warning"];
  if (reference.lastFailureAt && (!reference.lastSuccessAt || Date.parse(reference.lastFailureAt) > Date.parse(reference.lastSuccessAt))) return ["验证失败", "error"];
  return ["可用", "success"];
}

export function SecretReferencePage({ canManage = true, canVerify = true }) {
  const [notice, holder] = message.useMessage();
  const [references, setReferences] = useState([]);
  const [readiness, setReadiness] = useState(null);
  const [selectedId, setSelectedId] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [verifying, setVerifying] = useState("");
  const [error, setError] = useState("");
  const [editorOpen, setEditorOpen] = useState(false);
  const [form, setForm] = useState(emptyForm);
  const selected = useMemo(() => references.find((item) => item.id === selectedId) || references[0], [references, selectedId]);

  async function load(preferredId = "") {
    setLoading(true); setError("");
    try {
      const [items, state] = await Promise.all([listSecretReferences(), getSecretReferenceReadiness()]);
      setReferences(items || []); setReadiness(state);
      setSelectedId((current) => preferredId || current || items?.[0]?.id || "");
    } catch (cause) { setError(cause); } finally { setLoading(false); }
  }
  useEffect(() => { load(); }, []);

  function edit(reference) {
    setForm(reference ? { ...emptyForm, ...reference, rotatedAt: toInputTime(reference.rotatedAt), expiresAt: toInputTime(reference.expiresAt) } : emptyForm);
    setEditorOpen(true);
  }
  async function save() {
    if (!form.name.trim() || !form.secretRef.trim()) { setError("名称和密钥引用不能为空"); return; }
    setSaving(true); setError("");
    try {
      const payload = toPayload(form);
      const saved = selected && form.id === selected.id ? await updateSecretReference(selected.id, payload) : await createSecretReference(payload);
      setEditorOpen(false); notice.success(form.id ? "密钥引用已更新" : "密钥引用已创建"); await load(saved.id);
    } catch (cause) { setError(cause); } finally { setSaving(false); }
  }
  async function verify(reference) {
    setVerifying(reference.id); setError("");
    try { await verifySecretReference(reference.id); notice.success("引用验证通过，密钥值未被返回"); await load(reference.id); }
    catch (cause) { await load(reference.id); setError(cause); }
    finally { setVerifying(""); }
  }
  async function remove(reference) {
    setError("");
    try { await deleteSecretReference(reference.id); notice.success("密钥引用元数据已删除"); setSelectedId(""); await load(); }
    catch (cause) { setError(cause); }
  }

  if (loading && !references.length) return <div className="secret-loading" role="status"><Spin /><Text type="secondary">加载密钥引用</Text></div>;
  return <div className="secret-page">{holder}
    {error && <Alert closable onClose={() => setError("")} type="error" showIcon message={error?.message || String(error)} description={error?.code ? `${error.code}${error.requestId ? ` · Request ${error.requestId}` : ""}` : null} />}
    <section className="secret-readiness" aria-label="密钥引用就绪状态">
      <div><Badge status={readiness?.status === "ready" ? "success" : readiness?.status === "degraded" ? "warning" : "error"} /><span>控制面状态</span><strong>{readiness?.status === "ready" ? "就绪" : readiness?.status === "degraded" ? "需关注" : "未就绪"}</strong></div>
      <div><span>已启用</span><strong>{readiness?.enabled ?? 0}</strong></div><div><span>可用</span><strong>{readiness?.healthy ?? 0}</strong></div><div><span>失败 / 过期</span><strong>{(readiness?.failing ?? 0) + (readiness?.expired ?? 0)}</strong></div>
      <Button icon={<ReloadOutlined />} onClick={() => load(selected?.id)}>刷新</Button>
    </section>
    <div className="secret-workspace">
      <aside className="secret-index"><div className="secret-index-heading"><div><Text strong>引用目录</Text><Text type="secondary">{references.length} 个引用</Text></div><Button aria-label="新建密钥引用" type="text" icon={<PlusOutlined />} disabled={!canManage} onClick={() => edit(null)} /></div>
        <List dataSource={references} locale={{ emptyText: "尚未登记密钥引用" }} renderItem={(item) => { const state = health(item); return <List.Item className={item.id === selected?.id ? "is-active" : ""}><button type="button" onClick={() => setSelectedId(item.id)}><span><strong>{item.name}</strong><Tag color={state[1]}>{state[0]}</Tag></span><code>{item.secretRef}</code></button></List.Item>; }} />
      </aside>
      <main className="secret-detail">{selected ? <>
        <div className="secret-detail-heading"><div><Space><Title level={2}>{selected.name}</Title><Tag>{selected.status === "enabled" ? "已启用" : "已停用"}</Tag></Space><code>{selected.secretRef}</code></div><Space wrap><Button disabled={!canVerify || selected.status !== "enabled"} loading={verifying === selected.id} icon={<CheckCircleOutlined />} onClick={() => verify(selected)}>在线验证</Button><Button disabled={!canManage} onClick={() => edit(selected)}>编辑</Button><Popconfirm title="删除此引用元数据？" description="不会删除外部密钥，但 Vela 将失去其治理记录。" onConfirm={() => remove(selected)}><Button danger disabled={!canManage} icon={<DeleteOutlined />}>删除</Button></Popconfirm></Space></div>
        <Alert type="info" showIcon message="Vela 只保存引用" description="在线验证只确认外部后端能够解析且结果非空；密钥值不会保存、显示或写入审计。" />
        <Descriptions className="secret-description" bordered size="small" column={{ xs: 1, sm: 2 }} items={[
          { key: "health", label: "当前状态", children: <Tag color={health(selected)[1]}>{health(selected)[0]}</Tag> },
          { key: "owner", label: "负责人", children: selected.owner || "未填写" },
          { key: "purpose", label: "用途", children: selected.purpose || "未填写" },
          { key: "version", label: "外部版本", children: selected.version || "未填写" },
          { key: "lastCheck", label: "最近验证", children: when(selected.lastCheckAt) },
          { key: "lastSuccess", label: "最近成功", children: when(selected.lastSuccessAt) },
          { key: "rotated", label: "最近轮换", children: when(selected.rotatedAt) },
          { key: "expires", label: "到期时间", children: when(selected.expiresAt) },
          { key: "updated", label: "记录更新", children: when(selected.updatedAt) },
          { key: "failure", label: "最近失败", children: selected.lastFailureAt ? `${when(selected.lastFailureAt)} · ${selected.lastError || "解析失败"}` : "—" },
        ]} />
      </> : <Empty description="尚未登记密钥引用；管理员可先创建引用，再执行在线验证"><Button type="primary" disabled={!canManage} onClick={() => edit(null)}>新建密钥引用</Button></Empty>}</main>
    </div>
    <Modal title={form.id ? "编辑密钥引用" : "新建密钥引用"} open={editorOpen} onCancel={() => setEditorOpen(false)} onOk={save} okText="保存" confirmLoading={saving} destroyOnHidden>
      <Form layout="vertical" className="secret-form">
        {!form.id && <Form.Item label="引用 ID" extra="可选；留空由服务端生成。创建后不可修改。"><Input value={form.id} onChange={(event) => setForm({ ...form, id: event.target.value })} placeholder="gitlab-reader" /></Form.Item>}
        <Form.Item required label="名称"><Input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="GitLab 制品读取凭据" /></Form.Item>
        <Form.Item required label="密钥引用" extra="只填写引用，不要粘贴 token、密码或私钥。"><Input value={form.secretRef} onChange={(event) => setForm({ ...form, secretRef: event.target.value })} placeholder="secret:gitlab/corp-reader" /></Form.Item>
        <Form.Item label="用途"><Input value={form.purpose} onChange={(event) => setForm({ ...form, purpose: event.target.value })} placeholder="读取受控项目的 Package 与 Registry" /></Form.Item>
        <Form.Item label="负责人"><Input value={form.owner} onChange={(event) => setForm({ ...form, owner: event.target.value })} placeholder="团队或值班组" /></Form.Item>
        <div className="secret-form-grid"><Form.Item label="状态"><Select value={form.status} onChange={(status) => setForm({ ...form, status })} options={[{ value: "enabled", label: "启用" }, { value: "disabled", label: "停用" }]} /></Form.Item><Form.Item label="外部版本"><Input value={form.version} onChange={(event) => setForm({ ...form, version: event.target.value })} placeholder="v3" /></Form.Item><Form.Item label="最近轮换"><Input type="datetime-local" value={form.rotatedAt} onChange={(event) => setForm({ ...form, rotatedAt: event.target.value })} /></Form.Item><Form.Item label="到期时间"><Input type="datetime-local" value={form.expiresAt} onChange={(event) => setForm({ ...form, expiresAt: event.target.value })} /></Form.Item></div>
      </Form>
    </Modal>
  </div>;
}
