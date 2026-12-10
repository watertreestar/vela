import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Button,
  Collapse,
  Drawer,
  Empty,
  Form,
  Input,
  Popconfirm,
  Radio,
  Select,
  Space,
  Switch,
  Table,
  Tooltip,
  Typography,
  message,
} from "antd";
import { DeleteOutlined, EyeOutlined, PlusOutlined, ReloadOutlined } from "@ant-design/icons";
import { deleteProductConfigFile, listProductConfigFiles, saveProductConfigFile } from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { formatProfileLabel } from "../lib/statusLabels";
import type { ConfigFileScope, Product, ProductConfigFile, ResolvedConfigFile } from "../types/vela";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";

const { Text } = Typography;

const MAX_CONFIG_FILE_BYTES = 1024 * 1024;

export interface ProductConfigFilesPanelProps {
  product: Product | null;
  canWrite: boolean;
}

interface ConfigFileTableRow {
  path: string;
  currentRecord?: ProductConfigFile;
  inheritedRecord?: ProductConfigFile;
  resolved?: ResolvedConfigFile;
}

function scopeLabel(scope: string, scopeName?: string): string {
  if (scope === "disk") return "磁盘模板兜底";
  if (scope === "default") return "产品默认";
  if (scope === "profile") return `环境覆盖（${formatProfileLabel(scopeName || "")}）`;
  if (scope === "customer") return `客户覆盖（${scopeName || "—"}）`;
  if (scope === "build") return "本次构建覆盖";
  return scope;
}

function formatWhen(value?: string): string {
  if (!value) return "—";
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? value : new Date(parsed).toLocaleString("zh-CN", { hour12: false });
}

export function ProductConfigFilesPanel({ product, canWrite }: ProductConfigFilesPanelProps) {
  const [notice, holder] = message.useMessage();
  const [scope, setScope] = useState<ConfigFileScope>("default");
  const [profileName, setProfileName] = useState("");
  const [customerName, setCustomerName] = useState("");
  const [items, setItems] = useState<ProductConfigFile[]>([]);
  const [resolved, setResolved] = useState<ResolvedConfigFile[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const [editorOpen, setEditorOpen] = useState(false);
  const [editorIsNew, setEditorIsNew] = useState(false);
  const [draftPath, setDraftPath] = useState("");
  const [draftContent, setDraftContent] = useState("");
  const [draftRenderTemplate, setDraftRenderTemplate] = useState(true);

  const [previewItem, setPreviewItem] = useState<ResolvedConfigFile | null>(null);

  const profiles = useMemo(() => product?.profiles || ["qa", "prod"], [product?.profiles]);
  const activeScopeName = scope === "default" ? "" : scope === "profile" ? profileName || profiles[0] || "qa" : customerName.trim();

  useEffect(() => {
    if (profiles.length > 0 && (!profileName || !profiles.includes(profileName))) {
      setProfileName(profiles[0]);
    }
  }, [profiles, profileName]);

  const load = useCallback(async () => {
    if (!product?.id) {
      setItems([]);
      setResolved([]);
      return;
    }
    setLoading(true);
    setError("");
    try {
      const target = product.targets?.[0] || "linux";
      const resp = await listProductConfigFiles(product.id, {
        resolve: true,
        target,
        profile: scope === "profile" || scope === "customer" ? profileName || profiles[0] : undefined,
        customer: scope === "customer" ? customerName.trim() || undefined : undefined,
      });
      setItems(resp.items || []);
      setResolved(resp.resolved || []);
    } catch (cause) {
      setError(translateError(cause as ErrorLike));
    } finally {
      setLoading(false);
    }
  }, [product?.id, product?.targets, scope, profileName, customerName, profiles]);

  useEffect(() => {
    void load();
  }, [load]);

  const rows = useMemo<ConfigFileTableRow[]>(() => {
    const pathSet = new Set<string>();
    const currentByPath = new Map<string, ProductConfigFile>();
    const defaultByPath = new Map<string, ProductConfigFile>();
    const profileByPath = new Map<string, ProductConfigFile>();
    const resolvedByPath = new Map<string, ResolvedConfigFile>();

    for (const item of items) {
      pathSet.add(item.path);
      if (item.scope === "default") defaultByPath.set(item.path, item);
      if (item.scope === "profile" && item.scopeName === (profileName || profiles[0])) {
        profileByPath.set(item.path, item);
      }
      if (item.scope === scope && (scope === "default" ? !item.scopeName : item.scopeName === activeScopeName)) {
        currentByPath.set(item.path, item);
      }
    }
    for (const item of resolved) {
      pathSet.add(item.path);
      resolvedByPath.set(item.path, item);
    }

    return Array.from(pathSet)
      .sort()
      .map((filePath) => {
        const currentRecord = currentByPath.get(filePath);
        const inheritedRecord =
          scope === "customer"
            ? profileByPath.get(filePath) || defaultByPath.get(filePath)
            : scope === "profile"
              ? defaultByPath.get(filePath)
              : undefined;
        return {
          path: filePath,
          currentRecord,
          inheritedRecord,
          resolved: resolvedByPath.get(filePath),
        };
      });
  }, [items, resolved, scope, activeScopeName, profileName, profiles]);

  const openEditor = (row?: ConfigFileTableRow) => {
    if (!row) {
      setEditorIsNew(true);
      setDraftPath("");
      setDraftContent("");
      setDraftRenderTemplate(true);
    } else {
      const base = row.currentRecord || row.inheritedRecord;
      setEditorIsNew(false);
      setDraftPath(row.path);
      setDraftContent(base?.content ?? row.resolved?.content ?? "");
      setDraftRenderTemplate(base?.renderTemplate ?? row.resolved?.renderTemplate ?? true);
    }
    setEditorOpen(true);
  };

  const submitSave = async () => {
    if (!product?.id) return;
    if (scope === "customer" && !activeScopeName) {
      setError("请先填写客户标识，再保存客户级配置文件覆盖。");
      return;
    }
    setSaving(true);
    setError("");
    try {
      await saveProductConfigFile(product.id, {
        scope,
        scopeName: activeScopeName || undefined,
        path: draftPath.trim(),
        content: draftContent,
        renderTemplate: draftRenderTemplate,
      });
      notice.success(`已保存配置文件 ${draftPath.trim()}`);
      setEditorOpen(false);
      await load();
    } catch (cause) {
      setError(translateError(cause as ErrorLike));
    } finally {
      setSaving(false);
    }
  };

  const removeOverride = async (row: ConfigFileTableRow) => {
    if (!product?.id || !row.currentRecord) return;
    setSaving(true);
    setError("");
    try {
      await deleteProductConfigFile(product.id, row.currentRecord.scope, row.currentRecord.scopeName || "", row.path);
      notice.success(`已移除 ${row.path} 的当前层配置`);
      await load();
    } catch (cause) {
      setError(translateError(cause as ErrorLike));
    } finally {
      setSaving(false);
    }
  };

  const draftBytes = useMemo(() => new TextEncoder().encode(draftContent).length, [draftContent]);

  if (!product) {
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="请先选择产品" />;
  }

  return (
    <section aria-label="在线配置文件管理" style={{ display: "grid", gap: 12 }}>
      {holder}
      {error && <InlineNotice title="配置文件操作失败" detail={error} onClose={() => setError("")} />}
      <TableCard
        toolbar={
          <>
            <Space wrap size={8} align="center">
              <Radio.Group
                size="small"
                optionType="button"
                value={scope}
                onChange={(event) => setScope(event.target.value as ConfigFileScope)}
                options={[
                  { value: "default", label: "产品默认" },
                  { value: "profile", label: "环境覆盖" },
                  { value: "customer", label: "客户覆盖" },
                ]}
              />
              {scope === "profile" && (
                <Select
                  size="small"
                  aria-label="配置文件环境"
                  style={{ width: 140 }}
                  value={profileName || profiles[0]}
                  options={profiles.map((p) => ({ value: p, label: formatProfileLabel(p, true) }))}
                  onChange={setProfileName}
                />
              )}
              {scope === "customer" && (
                <Input
                  size="small"
                  aria-label="配置文件客户标识"
                  style={{ width: 180 }}
                  placeholder="输入客户标识，如 city-bank"
                  value={customerName}
                  onChange={(event) => setCustomerName(event.target.value)}
                />
              )}
            </Space>
            <div className="vela-table-card-toolbar-actions">
              <Button size="small" icon={<ReloadOutlined aria-hidden="true" />} loading={loading} onClick={() => void load()}>
                刷新
              </Button>
              {canWrite && (
                <Button
                  type="primary"
                  size="small"
                  icon={<PlusOutlined aria-hidden="true" />}
                  disabled={scope === "customer" && !activeScopeName}
                  onClick={() => openEditor()}
                >
                  新增配置文件
                </Button>
              )}
            </div>
          </>
        }
      >
        <Table<ConfigFileTableRow>
          size="small"
          rowKey="path"
          loading={loading}
          dataSource={rows}
          pagination={false}
          scroll={{ x: 820 }}
          locale={{
            emptyText: (
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={
                  scope === "customer" && !activeScopeName
                    ? "输入客户标识以查看或覆盖该客户的配置文件。"
                    : "尚无配置文件，点击「新增配置文件」在线编写应用或数据库配置模板。"
                }
              />
            ),
          }}
          columns={[
            {
              title: "文件路径 / 生效来源",
              dataIndex: "path",
              render: (filePath: string, row) => {
                const effective = row.resolved;
                const sourceText = effective
                  ? `生效：${scopeLabel(effective.sourceScope, effective.sourceScopeName)}`
                  : row.currentRecord
                    ? scopeLabel(row.currentRecord.scope, row.currentRecord.scopeName)
                    : "—";
                return <PrimaryCell title={<MonoText>{filePath}</MonoText>} subtitle={sourceText} />;
              },
            },
            {
              title: "当前层状态",
              width: 148,
              render: (_, row) => {
                if (row.currentRecord?.origin === "disk") {
                  return <StatusDot label="磁盘模板兜底" tone="warning" tip="当前来自服务端磁盘模板；在线编辑后将转为平台托管覆盖。" />;
                }
                if (row.currentRecord) {
                  return <StatusDot label={scope === "default" ? "已托管默认" : "当前层已覆盖"} tone="success" />;
                }
                return <StatusDot label="继承上层" tone="default" />;
              },
            },
            {
              title: "模板渲染",
              width: 108,
              render: (_, row) => {
                const enabled = row.currentRecord?.renderTemplate ?? row.resolved?.renderTemplate ?? true;
                return <SubtleChip tone={enabled ? "info" : "default"}>{enabled ? "渲染变量" : "原文保留"}</SubtleChip>;
              },
            },
            {
              title: "SHA-256",
              width: 160,
              render: (_, row) => {
                const sha = row.currentRecord?.sha256 || row.resolved?.sha256 || "";
                return (
                  <Tooltip title={sha || "无摘要"}>
                    <MonoText className="vela-digest">{sha ? sha.slice(0, 16) : "—"}</MonoText>
                  </Tooltip>
                );
              },
            },
            {
              title: "更新时间",
              align: "right",
              width: 152,
              render: (_, row) => <span className="vela-num-cell">{formatWhen(row.currentRecord?.updatedAt)}</span>,
            },
            {
              title: "操作",
              align: "right",
              width: 210,
              render: (_, row) => (
                <span className="vela-table-actions">
                  {row.resolved && (
                    <Button type="text" size="small" icon={<EyeOutlined aria-hidden="true" />} onClick={() => setPreviewItem(row.resolved || null)}>
                      预览
                    </Button>
                  )}
                  <Button
                    type="text"
                    size="small"
                    disabled={scope === "customer" && !activeScopeName}
                    onClick={() => openEditor(row)}
                  >
                    {canWrite ? (row.currentRecord?.origin === "managed" ? "编辑" : "覆盖") : "查看"}
                  </Button>
                  {canWrite && row.currentRecord?.origin === "managed" && (
                    <Popconfirm
                      title={scope === "default" ? `删除默认配置文件「${row.path}」？` : `移除当前层对「${row.path}」的覆盖？`}
                      description={scope === "default" ? "若存在同名磁盘模板将自动回退到磁盘模板。" : "移除后将自动恢复继承上层配置。"}
                      onConfirm={() => void removeOverride(row)}
                    >
                      <Button type="text" size="small" danger icon={<DeleteOutlined aria-hidden="true" />} loading={saving}>
                        {scope === "default" ? "删除" : "恢复继承"}
                      </Button>
                    </Popconfirm>
                  )}
                </span>
              ),
            },
          ]}
        />
      </TableCard>

      <Drawer
        title={editorIsNew ? `新增配置文件 · ${scopeLabel(scope, activeScopeName)}` : `编辑配置文件 · ${draftPath}`}
        open={editorOpen}
        onClose={() => setEditorOpen(false)}
        width={680}
        destroyOnHidden
        extra={
          canWrite ? (
            <Space>
              <Button onClick={() => setEditorOpen(false)}>取消</Button>
              <Button
                type="primary"
                loading={saving}
                disabled={!draftPath.trim() || draftBytes > MAX_CONFIG_FILE_BYTES}
                onClick={() => void submitSave()}
              >
                保存配置
              </Button>
            </Space>
          ) : null
        }
      >
        <Form layout="vertical" disabled={!canWrite || saving}>
          <Form.Item label="包内相对路径" required extra="例如 conf/app.yaml、conf/db.conf；禁止 ..、绝对路径及系统保留路径。">
            <Input
              aria-label="配置文件路径"
              disabled={!editorIsNew}
              placeholder="例如 conf/db.conf"
              value={draftPath}
              onChange={(event) => setDraftPath(event.target.value)}
            />
          </Form.Item>
          <Form.Item label="变量模板渲染">
            <Space align="center">
              <Switch
                aria-label="启用变量模板渲染"
                checked={draftRenderTemplate}
                onChange={setDraftRenderTemplate}
                checkedChildren="启用"
                unCheckedChildren="原文"
              />
              <Text type="secondary">开启后构建时将自动替换 {"{{ports.web}}"}、{"{{installDir}}"}、{"{{version}}"} 等变量。</Text>
            </Space>
          </Form.Item>
          <Form.Item
            label="配置文件正文（UTF-8）"
            extra={`当前大小 ${draftBytes.toLocaleString()} / ${MAX_CONFIG_FILE_BYTES.toLocaleString()} 字节；禁止明文私钥/密码，敏感值请使用 secret:<name> 引用。`}
            validateStatus={draftBytes > MAX_CONFIG_FILE_BYTES ? "error" : undefined}
          >
            <Input.TextArea
              aria-label="配置文件正文"
              rows={16}
              style={{ fontFamily: "var(--vela-font-mono)" }}
              value={draftContent}
              onChange={(event) => setDraftContent(event.target.value)}
            />
          </Form.Item>
          <Collapse
            ghost
            size="small"
            items={[
              {
                key: "vars",
                label: "常用占位符与密钥引用速查",
                children: (
                  <Space direction="vertical" size={4}>
                    <Text type="secondary">构建上下文：{"{{version}}"} · {"{{profile}}"} · {"{{customer}}"} · {"{{target}}"} · {"{{productId}}"}</Text>
                    <Text type="secondary">配置变量：{"{{installDir}}"} · {"{{ports.web}}"} · {"{{customer.name}}"} · {"{{database.passwordPolicy}}"}</Text>
                    <Text type="secondary">密钥引用：{"secret:db_password"}（仅存引用，构建时由受控 Secret 后端注入）</Text>
                  </Space>
                ),
              },
            ]}
          />
        </Form>
      </Drawer>

      <Drawer
        title={previewItem ? `生效渲染预览 · ${previewItem.path}` : "生效渲染预览"}
        open={Boolean(previewItem)}
        onClose={() => setPreviewItem(null)}
        width={640}
        destroyOnHidden
      >
        {previewItem && (
          <Space direction="vertical" size={12} style={{ width: "100%" }}>
            <Space wrap>
              <SubtleChip tone="info">{scopeLabel(previewItem.sourceScope, previewItem.sourceScopeName)}</SubtleChip>
              <MonoText>SHA-256: {previewItem.sha256}</MonoText>
            </Space>
            <pre className="vela-code">{previewItem.content}</pre>
          </Space>
        )}
      </Drawer>
    </section>
  );
}
