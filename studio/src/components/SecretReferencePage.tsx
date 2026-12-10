import { useEffect, useMemo, useRef, useState } from "react";
import {
  Badge,
  Button,
  Descriptions,
  Drawer,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Typography,
  message,
} from "antd";
import { CheckCircleOutlined, DeleteOutlined, PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import {
  createSecretReference,
  deleteSecretReference,
  getSecretReferenceReadiness,
  listSecretReferences,
  updateSecretReference,
  verifySecretReference,
} from "../lib/api";
import type { SecretReference, SecretReferenceReadiness } from "../types/vela";
import { InlineNotice } from "./InlineNotice";
import { PrimaryCell, StatusDot, TableCard } from "./TablePrimitives";
import "./secret-reference-page.css";

const { Title, Text } = Typography;

interface SecretReferenceFormState {
  id: string;
  name: string;
  secretRef: string;
  purpose: string;
  owner: string;
  status: string;
  version: string;
  rotatedAt: string;
  expiresAt: string;
}

interface ReadinessSignal {
  label: string;
  color: string;
}

const emptyForm: SecretReferenceFormState = {
  id: "",
  name: "",
  secretRef: "",
  purpose: "",
  owner: "",
  status: "enabled",
  version: "",
  rotatedAt: "",
  expiresAt: "",
};
const verificationMaxAgeMs = 7 * 24 * 60 * 60 * 1000;

function when(value?: string): string {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "—";
}

function toInputTime(value?: string): string {
  if (!value) return "";
  const instant = new Date(value);
  const localTime = new Date(instant.getTime() - instant.getTimezoneOffset() * 60 * 1000);
  return localTime.toISOString().slice(0, 16);
}

function toPayload(form: SecretReferenceFormState): Partial<SecretReference> {
  return {
    id: form.id.trim(),
    name: form.name.trim(),
    secretRef: form.secretRef.trim(),
    purpose: form.purpose.trim(),
    owner: form.owner.trim(),
    status: form.status,
    version: form.version.trim(),
    rotatedAt: form.rotatedAt ? new Date(form.rotatedAt).toISOString() : undefined,
    expiresAt: form.expiresAt ? new Date(form.expiresAt).toISOString() : undefined,
  };
}

function health(reference: SecretReference): [string, string] {
  if (reference.status !== "enabled") return ["已停用", "default"];
  if (reference.expiresAt && Date.parse(reference.expiresAt) <= Date.now()) return ["已过期", "error"];
  if (!reference.lastCheckAt) return ["未验证", "warning"];
  if (
    reference.lastFailureAt &&
    (!reference.lastSuccessAt || Date.parse(reference.lastFailureAt) > Date.parse(reference.lastSuccessAt))
  ) {
    return ["验证失败", "error"];
  }
  if (!reference.lastSuccessAt) return ["未验证", "warning"];
  if (Date.now() - Date.parse(reference.lastSuccessAt) > verificationMaxAgeMs) return ["待复验", "warning"];
  return ["可用", "success"];
}

function readinessSignals(readiness: SecretReferenceReadiness | null): ReadinessSignal[] {
  if (!readiness) return [];
  const entries: Array<[boolean, string, string]> = [
    [readiness.backendEnabled === false, "解析后端未启用", "error"],
    [readiness.backendEnabled === true, "解析后端已启用", "success"],
    [readiness.inventoryComplete === false, "使用清单盘点不完整", "error"],
    [readiness.inventoryComplete === true, "使用清单盘点完整", "success"],
    [readiness.unmanaged > 0, `未登记且使用中 ${readiness.unmanaged}`, "error"],
    [readiness.disabledInUse > 0, `已停用但使用中 ${readiness.disabledInUse}`, "error"],
    [readiness.failing > 0, `验证失败 ${readiness.failing}`, "error"],
    [readiness.expired > 0, `已过期 ${readiness.expired}`, "error"],
    [readiness.stale > 0, `待复验 ${readiness.stale}`, "warning"],
    [readiness.unchecked > 0, `未验证 ${readiness.unchecked}`, "warning"],
    [readiness.expiring > 0, `即将到期 ${readiness.expiring}`, "warning"],
  ];
  return entries.filter(([visible]) => visible).map(([, label, color]) => ({ label, color }));
}

function getErrorMessage(error: unknown): string {
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string" && error.message) {
    return error.message;
  }
  return String(error);
}

function getErrorDescription(error: unknown): string | null {
  if (!error || typeof error !== "object") return null;
  const code = "code" in error && typeof error.code === "string" ? error.code : "";
  if (!code) return null;
  const requestId = "requestId" in error && typeof error.requestId === "string" ? error.requestId : "";
  return `${code}${requestId ? ` · Request ${requestId}` : ""}`;
}

export interface SecretReferencePageProps {
  canManage?: boolean;
  canVerify?: boolean;
}

export function SecretReferencePage({ canManage = true, canVerify = true }: SecretReferencePageProps) {
  const [notice, holder] = message.useMessage();
  const [references, setReferences] = useState<SecretReference[]>([]);
  const [readiness, setReadiness] = useState<SecretReferenceReadiness | null>(null);
  const [selectedId, setSelectedId] = useState("");
  const [detailOpen, setDetailOpen] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [verifying, setVerifying] = useState("");
  const [error, setError] = useState<unknown>("");
  const [editorOpen, setEditorOpen] = useState(false);
  const [editorMode, setEditorMode] = useState<"create" | "edit">("create");
  const [form, setForm] = useState<SecretReferenceFormState>(emptyForm);
  const loadSequence = useRef(0);
  const selectionSequence = useRef(0);
  const selected = useMemo(
    () => references.find((item) => item.id === selectedId) || references[0],
    [references, selectedId],
  );
  const governanceSignals = readinessSignals(readiness);

  async function load(preferredId = "") {
    const requestSequence = ++loadSequence.current;
    const selectionAtStart = selectionSequence.current;
    setLoading(true);
    setError("");
    try {
      const [items, state] = await Promise.all([listSecretReferences(), getSecretReferenceReadiness()]);
      if (requestSequence !== loadSequence.current) return;
      setReferences(items || []);
      setReadiness(state);
      setSelectedId((current) => {
        const has = (id: string) => Boolean(id && items?.some((item) => item.id === id));
        if (selectionSequence.current === selectionAtStart && has(preferredId)) return preferredId;
        if (has(current)) return current;
        return items?.[0]?.id || "";
      });
    } catch (cause) {
      if (requestSequence === loadSequence.current) setError(cause);
    } finally {
      if (requestSequence === loadSequence.current) setLoading(false);
    }
  }
  useEffect(() => {
    void load();
    return () => {
      loadSequence.current += 1;
    };
  }, []);

  function openDetail(id: string) {
    selectionSequence.current += 1;
    setSelectedId(id);
    setDetailOpen(true);
  }

  function edit(reference: SecretReference | null) {
    setEditorMode(reference ? "edit" : "create");
    setForm(
      reference
        ? {
            ...emptyForm,
            id: reference.id || "",
            name: reference.name || "",
            secretRef: reference.secretRef || "",
            purpose: reference.purpose || "",
            owner: reference.owner || "",
            status: reference.status || "enabled",
            version: reference.version || "",
            rotatedAt: toInputTime(reference.rotatedAt),
            expiresAt: toInputTime(reference.expiresAt),
          }
        : emptyForm,
    );
    setEditorOpen(true);
  }

  async function save() {
    if (!form.name.trim() || !form.secretRef.trim()) {
      setError("名称和密钥引用不能为空");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const payload = toPayload(form);
      const saved =
        editorMode === "edit"
          ? await updateSecretReference(form.id, payload)
          : await createSecretReference(payload);
      setEditorOpen(false);
      notice.success(editorMode === "edit" ? "密钥引用已更新" : "密钥引用已创建");
      await load(saved.id);
    } catch (cause) {
      setError(cause);
    } finally {
      setSaving(false);
    }
  }

  async function verify(reference: SecretReference) {
    setVerifying(reference.id);
    setError("");
    try {
      await verifySecretReference(reference.id);
      notice.success("引用验证通过，密钥值未被返回");
      await load();
    } catch (cause) {
      await load();
      setError(cause);
    } finally {
      setVerifying("");
    }
  }

  async function remove(reference: SecretReference) {
    setError("");
    try {
      await deleteSecretReference(reference.id);
      notice.success("密钥引用元数据已删除");
      setSelectedId("");
      await load();
    } catch (cause) {
      setError(cause);
    }
  }

  if (loading && !references.length) {
    return (
      <div className="secret-loading" role="status">
        <Spin />
        <Text type="secondary">加载密钥引用</Text>
      </div>
    );
  }

  return (
    <div className="secret-page">
      {holder}
      {Boolean(error) && (
        <InlineNotice
          title={getErrorMessage(error)}
          detail={getErrorDescription(error)}
          onClose={() => setError("")}
        />
      )}
      <div className="vela-panel-bar">
        <section className="secret-readiness" aria-label="密钥引用就绪状态">
          <div>
            <Badge status={readiness?.status === "ready" ? "success" : readiness?.status === "degraded" ? "warning" : "error"} />
            <span>控制面状态</span>
            <strong>{readiness?.status === "ready" ? "就绪" : readiness?.status === "degraded" ? "需关注" : "未就绪"}</strong>
          </div>
          <div>
            <span>已启用 / 使用中</span>
            <strong>{readiness?.enabled ?? 0} / {readiness?.inUse ?? 0}</strong>
          </div>
          <div>
            <span>可用</span>
            <strong>{readiness?.healthy ?? 0}</strong>
          </div>
          <div>
            <span>需处理</span>
            <strong>
              {(readiness?.failing ?? 0) +
                (readiness?.expired ?? 0) +
                (readiness?.stale ?? 0) +
                (readiness?.unmanaged ?? 0) +
                (readiness?.disabledInUse ?? 0)}
            </strong>
          </div>
          {governanceSignals.length > 0 && (
            <Space wrap>
              {governanceSignals.map((signal) => (
                <Tag key={signal.label} color={signal.color}>{signal.label}</Tag>
              ))}
            </Space>
          )}
        </section>
        <Space wrap>
          <Button icon={<ReloadOutlined />} onClick={() => void load()}>刷新</Button>
          <Button type="primary" icon={<PlusOutlined />} disabled={!canManage} onClick={() => edit(null)}>
            新建密钥引用
          </Button>
        </Space>
      </div>
      <TableCard>
        <Table<SecretReference>
          size="small"
          rowKey="id"
          loading={loading}
          dataSource={references}
          scroll={{ x: 860 }}
          pagination={{ pageSize: 10, hideOnSinglePage: true }}
          locale={{ emptyText: "尚未登记密钥引用" }}
          columns={[
            {
              title: "名称 / 密钥引用",
              key: "name",
              width: "30%",
              render: (_, item) => (
                <PrimaryCell
                  title={
                    <Button type="link" size="small" onClick={() => openDetail(item.id)}>
                      {item.name}
                    </Button>
                  }
                  subtitle={item.secretRef}
                  monoSubtitle
                />
              ),
            },
            {
              title: "状态",
              key: "status",
              width: 110,
              render: (_, item) => <StatusDot label={item.status === "enabled" ? "已启用" : "已停用"} tone={item.status === "enabled" ? "success" : "default"} />,
            },
            {
              title: "健康度",
              key: "health",
              width: 120,
              render: (_, item) => {
                const state = health(item);
                return <StatusDot label={state[0]} color={state[1]} />;
              },
            },
            { title: "负责人", dataIndex: "owner", render: (v?: string) => v || "—" },
            {
              title: "最近验证",
              dataIndex: "lastCheckAt",
              align: "right",
              width: 152,
              render: (v?: string) => <span className="vela-num-cell">{when(v)}</span>,
            },
            {
              title: "操作",
              key: "actions",
              align: "right",
              width: 224,
              render: (_, item) => (
                <span className="vela-table-actions">
                  <Button type="text" size="small" onClick={() => openDetail(item.id)}>详情</Button>
                  <Button type="text" size="small" disabled={!canVerify || item.status !== "enabled"} loading={verifying === item.id} onClick={() => void verify(item)}>验证</Button>
                  <Button type="text" size="small" disabled={!canManage} onClick={() => edit(item)}>编辑</Button>
                  <Popconfirm title="删除此引用元数据？" onConfirm={() => void remove(item)}>
                    <Button type="text" size="small" danger disabled={!canManage}>删除</Button>
                  </Popconfirm>
                </span>
              ),
            },
          ]}
        />
      </TableCard>
      <Drawer
        title={selected ? selected.name : "密钥引用详情"}
        open={detailOpen && Boolean(selected)}
        onClose={() => setDetailOpen(false)}
        width={560}
        extra={
          selected && (
            <Space wrap>
              <Button
                size="small"
                disabled={!canVerify || selected.status !== "enabled"}
                loading={verifying === selected.id}
                icon={<CheckCircleOutlined />}
                onClick={() => void verify(selected)}
              >
                在线验证
              </Button>
              <Button size="small" disabled={!canManage} onClick={() => edit(selected)}>编辑</Button>
              <Popconfirm
                title="删除此引用元数据？"
                onConfirm={() => {
                  setDetailOpen(false);
                  void remove(selected);
                }}
              >
                <Button size="small" danger disabled={!canManage} icon={<DeleteOutlined />}>删除</Button>
              </Popconfirm>
            </Space>
          )
        }
      >
        {selected && (
          <Descriptions
            className="secret-description"
            bordered
            size="small"
            column={1}
            items={[
              { key: "ref", label: "密钥引用", children: <Text code>{selected.secretRef}</Text> },
              { key: "status", label: "启用状态", children: <Tag>{selected.status === "enabled" ? "已启用" : "已停用"}</Tag> },
              { key: "health", label: "当前状态", children: <Tag color={health(selected)[1]}>{health(selected)[0]}</Tag> },
              { key: "owner", label: "负责人", children: selected.owner || "—" },
              { key: "purpose", label: "用途", children: selected.purpose || "—" },
              { key: "version", label: "外部版本", children: selected.version || "—" },
              { key: "lastCheck", label: "最近验证", children: when(selected.lastCheckAt) },
              { key: "lastSuccess", label: "最近成功", children: when(selected.lastSuccessAt) },
              { key: "rotated", label: "最近轮换", children: when(selected.rotatedAt) },
              { key: "expires", label: "到期时间", children: when(selected.expiresAt) },
              { key: "updated", label: "记录更新", children: when(selected.updatedAt) },
              {
                key: "failure",
                label: "最近失败",
                children: selected.lastFailureAt
                  ? `${when(selected.lastFailureAt)} · ${selected.lastError || "解析失败"}`
                  : "—",
              },
            ]}
          />
        )}
      </Drawer>
      <Modal
        title={editorMode === "edit" ? "编辑密钥引用" : "新建密钥引用"}
        open={editorOpen}
        onCancel={() => setEditorOpen(false)}
        onOk={() => void save()}
        okText="保存"
        confirmLoading={saving}
        destroyOnHidden
      >
        <Form layout="vertical" className="secret-form">
          {editorMode === "create" && (
            <Form.Item label="引用 ID" extra="可选；留空由服务端生成。创建后不可修改。">
              <Input
                value={form.id}
                onChange={(event) => setForm({ ...form, id: event.target.value })}
                placeholder="gitlab-reader"
              />
            </Form.Item>
          )}
          <Form.Item required label="名称">
            <Input
              value={form.name}
              onChange={(event) => setForm({ ...form, name: event.target.value })}
              placeholder="GitLab 制品读取凭据"
            />
          </Form.Item>
          <Form.Item required label="密钥引用" extra="仅填写密钥引用标识，请勿直接粘贴令牌、密码或私钥。">
            <Input
              value={form.secretRef}
              onChange={(event) => setForm({ ...form, secretRef: event.target.value })}
              placeholder="secret:gitlab/corp-reader"
            />
          </Form.Item>
          <Form.Item label="用途">
            <Input
              value={form.purpose}
              onChange={(event) => setForm({ ...form, purpose: event.target.value })}
              placeholder="用于读取受控项目的制品包与镜像仓库"
            />
          </Form.Item>
          <Form.Item label="负责人">
            <Input
              value={form.owner}
              onChange={(event) => setForm({ ...form, owner: event.target.value })}
              placeholder="团队或值班组"
            />
          </Form.Item>
          <div className="secret-form-grid">
            <Form.Item label="状态">
              <Select
                value={form.status}
                onChange={(status: string) => setForm({ ...form, status })}
                options={[
                  { value: "enabled", label: "启用" },
                  { value: "disabled", label: "停用" },
                ]}
              />
            </Form.Item>
            <Form.Item label="外部版本">
              <Input
                value={form.version}
                onChange={(event) => setForm({ ...form, version: event.target.value })}
                placeholder="v3"
              />
            </Form.Item>
            <Form.Item label="最近轮换">
              <Input
                type="datetime-local"
                value={form.rotatedAt}
                onChange={(event) => setForm({ ...form, rotatedAt: event.target.value })}
              />
            </Form.Item>
            <Form.Item label="到期时间">
              <Input
                type="datetime-local"
                value={form.expiresAt}
                onChange={(event) => setForm({ ...form, expiresAt: event.target.value })}
              />
            </Form.Item>
          </div>
        </Form>
      </Modal>
    </div>
  );
}
