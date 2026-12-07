import { useEffect, useState } from "react";
import { Alert, Button, Drawer, Form, Input, Popconfirm, Select, Space, Switch, Table, Tag, Typography } from "antd";
import { PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import { InlineNotice } from "./InlineNotice";
import { listSecretReferences } from "../lib/api";
import type { SecretReference } from "../types/vela";
import { createOCIRegistry, deleteOCIRegistry, getOCIRegistry, listOCIRegistries, ociErrorText, testOCIRegistry, updateOCIRegistry } from "../lib/ociApi";
import type { OCIRegistry } from "../lib/ociApi";
import "./oci-registry.css";

export interface OCIRegistryPageProps { canManage: boolean }
const blank = (): OCIRegistry => ({ id: "", name: "", driver: "registry-v2", endpoint: "", insecure: false, authMode: "anonymous", allowedRepositories: [], enabled: true });

export function OCIRegistryPage({ canManage }: OCIRegistryPageProps) {
  const [items, setItems] = useState<OCIRegistry[]>([]);
  const [secrets, setSecrets] = useState<SecretReference[]>([]);
  const [draft, setDraft] = useState<OCIRegistry | null>(null);
  const [editing, setEditing] = useState(false);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [secretError, setSecretError] = useState("");
  const [result, setResult] = useState("");

  async function refresh() {
    setLoading(true);
    setError("");
    try {
      setItems((await listOCIRegistries()).items);
    } catch (cause) {
      setError(ociErrorText(cause));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => { void refresh(); }, []);
  useEffect(() => {
    if (!canManage) { setDraft(null); return; }
    let active = true;
    listSecretReferences()
      .then((rows) => { if (active) { setSecrets(rows); setSecretError(""); } })
      .catch((cause: unknown) => { if (active) setSecretError(ociErrorText(cause)); });
    return () => { active = false; };
  }, [canManage]);

  async function action(work: () => Promise<void>) {
    if (!canManage || busy) return;
    setBusy(true);
    setError("");
    setResult("");
    try { await work(); } catch (cause) { setError(ociErrorText(cause)); } finally { setBusy(false); }
  }

  function patch(value: Partial<OCIRegistry>) {
    setDraft((current) => current ? { ...current, ...value } : current);
  }

  const valid = Boolean(
    draft &&
    draft.id.trim() &&
    draft.name.trim() &&
    draft.endpoint.trim() &&
    (draft.authMode === "anonymous" || (draft.secretRef && (draft.authMode !== "basic" || draft.username?.trim()))),
  );

  const submitDraft = () => {
    if (!draft || !valid) return;
    void action(async () => {
      const input: OCIRegistry = {
        ...draft,
        id: draft.id.trim(),
        name: draft.name.trim(),
        endpoint: draft.endpoint.trim(),
        username: draft.authMode === "basic" ? draft.username?.trim() : undefined,
        secretRef: draft.authMode === "anonymous" ? undefined : draft.secretRef,
      };
      if (editing) await updateOCIRegistry(draft.id, input);
      else await createOCIRegistry(input);
      setDraft(null);
      await refresh();
    });
  };

  return (
    <section className="oci-workspace">
      <div className="oci-heading">
        <Space align="center">
          {!canManage && <Tag>只读</Tag>}
        </Space>
        <Space wrap>
          <Button icon={<ReloadOutlined aria-hidden="true" />} loading={loading} disabled={busy} onClick={() => void refresh()}>刷新仓库</Button>
          {canManage && (
            <Button type="primary" icon={<PlusOutlined aria-hidden="true" />} disabled={busy} onClick={() => { setEditing(false); setDraft(blank()); setResult(""); }}>
              新增仓库
            </Button>
          )}
        </Space>
      </div>
      {error && <InlineNotice title="仓库操作未完成" detail={error} onClose={() => setError("")} />}
      {result && <Alert type="success" showIcon message={result} />}
      <div className="vela-table-surface">
        <Table<OCIRegistry>
          size="small"
          loading={loading}
          dataSource={items}
          rowKey="id"
          scroll={{ x: 850 }}
          locale={{ emptyText: "尚未配置 OCI 镜像仓库，请联系管理员添加。" }}
          columns={[
            { title: "名称 / ID", render: (_, row) => <><div>{row.name}</div><Typography.Text type="secondary">{row.id}</Typography.Text></> },
            { title: "驱动 / 地址", render: (_, row) => <><div>{row.driver}</div><div className="oci-exact">{row.endpoint}</div>{row.insecure && <Tag color="warning">跳过 TLS</Tag>}</> },
            { title: "认证", dataIndex: "authMode" },
            { title: "允许的仓库", render: (_, row) => row.allowedRepositories.join("、") || "不限" },
            { title: "状态", render: (_, row) => <Tag color={row.enabled ? "success" : "default"}>{row.enabled ? "已启用" : "已停用"}</Tag> },
            ...(canManage ? [{
              title: "操作",
              key: "actions",
              render: (_: unknown, row: OCIRegistry) => (
                <Space wrap>
                  <Button size="small" disabled={busy} onClick={() => void action(async () => { const detail = await getOCIRegistry(row.id); setEditing(true); setDraft(detail); })}>编辑</Button>
                  <Button size="small" disabled={busy} onClick={() => void action(async () => { const check = await testOCIRegistry(row.id); setResult(`${row.name}：${check.status} (${check.checkedAt})`); })}>测试连接</Button>
                  <Popconfirm title={`删除仓库 ${row.name}？`} onConfirm={() => action(async () => { await deleteOCIRegistry(row.id); if (draft?.id === row.id) setDraft(null); await refresh(); })}>
                    <Button size="small" danger disabled={busy}>删除</Button>
                  </Popconfirm>
                </Space>
              ),
            }] : []),
          ]}
        />
      </div>
      <Drawer
        title={editing ? "编辑仓库" : "新增仓库"}
        open={Boolean(canManage && draft)}
        onClose={() => setDraft(null)}
        width={540}
        destroyOnHidden
        footer={
          <Space>
            <Button type="primary" loading={busy} disabled={!valid} onClick={submitDraft}>保存仓库</Button>
            <Button disabled={busy} onClick={() => setDraft(null)}>取消编辑</Button>
          </Space>
        }
      >
        {draft && (
          <Form layout="vertical" disabled={busy} onFinish={submitDraft}>
            <div className="oci-form-grid">
              <Form.Item label="仓库 ID" required><Input aria-label="仓库 ID" disabled={editing || busy} value={draft.id} onChange={(event) => patch({ id: event.target.value })} /></Form.Item>
              <Form.Item label="名称" required><Input aria-label="仓库名称" value={draft.name} onChange={(event) => patch({ name: event.target.value })} /></Form.Item>
              <Form.Item label="驱动" required><Select aria-label="仓库驱动" value={draft.driver} options={[
                { value: "harbor", label: "Harbor" },
                { value: "zot", label: "Zot" },
                { value: "registry-v2", label: "Docker Registry v2" },
                { value: "nexus", label: "Nexus" },
                { value: "gitlab", label: "GitLab Registry" },
              ]} onChange={(driver: OCIRegistry["driver"]) => patch({ driver })} /></Form.Item>
              <Form.Item label="仓库地址" required><Input aria-label="仓库 Endpoint" value={draft.endpoint} onChange={(event) => patch({ endpoint: event.target.value })} /></Form.Item>
              <Form.Item label="认证模式"><Select aria-label="仓库认证模式" value={draft.authMode} options={[
                { value: "anonymous", label: "匿名访问" },
                { value: "basic", label: "基础认证（Basic）" },
                { value: "bearer-robot", label: "机器人令牌（Bearer）" },
              ]} onChange={(authMode: OCIRegistry["authMode"]) => patch({ authMode, username: undefined, secretRef: undefined })} /></Form.Item>
              {draft.authMode === "basic" && <Form.Item label="用户名" required><Input aria-label="仓库用户名" value={draft.username || ""} onChange={(event) => patch({ username: event.target.value })} /></Form.Item>}
              {draft.authMode !== "anonymous" && <Form.Item label="凭据引用" required help={secretError || undefined} validateStatus={secretError ? "error" : undefined}><Select aria-label="仓库凭据引用" showSearch optionFilterProp="label" value={draft.secretRef} options={secrets.map((secret) => ({ value: secret.secretRef, label: `${secret.name} (${secret.secretRef})` }))} onChange={(secretRef: string) => patch({ secretRef })} /></Form.Item>}
              <Form.Item label="允许的仓库规则"><Select aria-label="允许的仓库规则" mode="tags" tokenSeparators={[","]} value={draft.allowedRepositories} onChange={(allowedRepositories: string[]) => patch({ allowedRepositories })} /></Form.Item>
              <Form.Item label="受信任的鉴权来源（Token Realm）"><Select aria-label="受信任的 Token Realm Origins" mode="tags" tokenSeparators={[","]} value={draft.allowedTokenRealmOrigins || []} onChange={(allowedTokenRealmOrigins: string[]) => patch({ allowedTokenRealmOrigins })} /></Form.Item>
              <Form.Item label="跳过 TLS 证书校验"><Switch aria-label="跳过 TLS 校验" checked={draft.insecure} onChange={(insecure) => patch({ insecure })} /></Form.Item>
              <Form.Item label="启用仓库"><Switch aria-label="启用仓库" checked={draft.enabled} onChange={(enabled) => patch({ enabled })} /></Form.Item>
            </div>
          </Form>
        )}
      </Drawer>
    </section>
  );
}
