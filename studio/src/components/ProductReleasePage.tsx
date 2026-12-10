import { useEffect, useRef, useState } from "react";
import {
  Breadcrumb,
  Button,
  Descriptions,
  Drawer,
  Form,
  Input,
  List,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from "antd";
import { ArrowLeftOutlined, PlusOutlined, ReloadOutlined, SettingOutlined } from "@ant-design/icons";
import type { AuthState, BuildRecord, Product, SecretReference } from "../types/vela";
import { listSecretReferences } from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { canReleaseAction } from "../lib/releasePermissions";
import {
  channelDownloadUrl,
  channelLatestUrl,
  createProductRelease,
  downloadChannelRelease,
  getProductChannels,
  getProductRelease,
  listProductReleases,
  patchPublishedNotes,
  releaseAction,
  rollbackChannel,
  saveChannelPolicies,
  saveEngineeringNotes,
  saveProductNotes,
  unbindReleaseBuild,
  type ChannelPointer,
  type ChannelPolicy,
  type EngineeringNotes,
  type ProductNotes,
  type ProductRelease,
  type ReleaseChannel,
} from "../lib/releaseApi";
import {
  formatChannelLabel,
  formatTargetLabel,
  getChannelAccessModeMeta,
  getDriftStatusMeta,
  getReleaseArtifactsMeta,
  getReleaseDocsMeta,
  getReleaseRepackageMeta,
  getReleaseStatusMeta,
} from "../lib/statusLabels";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";
import "./release-workspace.css";

const emptyProduct: ProductNotes = {
  releaseTitle: "",
  releaseNotesMarkdown: "",
  upgradeNotice: "",
  audience: "",
  changeItems: [],
  confirmed: false,
};
const emptyEngineering: EngineeringNotes = {
  migrationGuide: "",
  noMigrationRequired: false,
  breakingChanges: [],
  noBreakingChanges: false,
  rollbackGuide: "",
  minDependencies: "",
  baselineComponentCommits: {},
  confirmed: false,
};

interface ProductForm extends ProductNotes {
  changeItemsText: string;
}
interface EngineeringForm extends EngineeringNotes {
  breakingChangesText: string;
  baselineText: string;
}

function resolveChannelAccessMode(
  policies: ChannelPolicy[],
  pointer: Pick<ChannelPointer, "channel" | "target">,
): ChannelPolicy["accessMode"] {
  const exact = policies.find((item) => item.channel === pointer.channel && item.target === pointer.target);
  if (exact) return exact.accessMode;
  const fallback = policies.find((item) => item.channel === pointer.channel && !item.target);
  return fallback?.accessMode || "platform";
}

function StatusTag({ meta }: { meta: { label: string; color: string } }) {
  return <StatusDot meta={meta} />;
}

export function ProductReleasePage({
  products,
  builds,
  auth,
  initialReleaseId = "",
  initialProductId = "",
  windowsSigningConfigured = false,
}: {
  products: Product[];
  builds: BuildRecord[];
  auth: AuthState;
  initialReleaseId?: string;
  initialProductId?: string;
  windowsSigningConfigured?: boolean;
}) {
  const [notice, holder] = message.useMessage();
  const [productId, setProductId] = useState(initialProductId || products[0]?.id || "");
  const [releases, setReleases] = useState<ProductRelease[]>([]);
  const [selected, setSelected] = useState<ProductRelease | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ErrorLike | null>(null);
  const [createModalOpen, setCreateModalOpen] = useState(false);
  const [createPrefill, setCreatePrefill] = useState<{
    version?: string;
    targetChannel?: ReleaseChannel;
    targetPlatforms?: string[];
    cloneFromReleaseId?: string;
  } | null>(null);
  const [policyDrawerOpen, setPolicyDrawerOpen] = useState(false);
  const [historyPointer, setHistoryPointer] = useState<ChannelPointer | null>(null);
  const [createForm] = Form.useForm<{
    version: string;
    targetChannel: ReleaseChannel;
    targetPlatforms: string[];
    windowsSigning?: boolean;
    cloneFromReleaseId?: string;
  }>();
  const watchedCreatePlatforms = Form.useWatch("targetPlatforms", createForm) || [];
  const [productForm] = Form.useForm<ProductForm>();
  const [engineeringForm] = Form.useForm<EngineeringForm>();
  const [reason, setReason] = useState("");
  const [comment, setComment] = useState("");
  const [binding, setBinding] = useState<Record<string, string>>({});
  const [channels, setChannels] = useState<ChannelPointer[]>([]);
  const [policies, setPolicies] = useState<ChannelPolicy[]>([]);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const sequence = useRef(0);
  const linkedReleaseLoaded = useRef(false);
  const product = products.find((item) => item.id === productId);
  const currentSelection = useRef({ productId, releaseId: selected?.id });
  currentSelection.current = { productId, releaseId: selected?.id };
  const permitted = (action: Parameters<typeof canReleaseAction>[1]) =>
    canReleaseAction(auth, action, selected?.targetChannel);

  async function refresh() {
    const requestId = ++sequence.current;
    setBusy(true);
    setError(null);
    try {
      const [items, channelData] = await Promise.all([listProductReleases(productId), getProductChannels(productId)]);
      if (requestId !== sequence.current) return;
      setReleases(items);
      if (initialReleaseId && !linkedReleaseLoaded.current) {
        linkedReleaseLoaded.current = true;
        const linked = items.find((item) => item.id === initialReleaseId);
        if (linked) loadRelease(linked);
        else notice.info("发布单已不可用，已返回发布列表");
      }
      setChannels(channelData.pointers || []);
      setPolicies(channelData.policies || []);
    } catch (cause) {
      if (requestId === sequence.current) setError(cause as ErrorLike);
    } finally {
      if (requestId === sequence.current) setBusy(false);
    }
  }

  useEffect(() => {
    if (!productId && products[0]) setProductId(products[0].id);
  }, [products, productId]);

  useEffect(() => {
    setSelected(null);
    setBinding({});
    setCreateModalOpen(false);
    if (productId) void refresh();
    return () => {
      sequence.current += 1;
    };
  }, [productId]);

  useEffect(() => {
    if (!createModalOpen) return;
    createForm.setFieldsValue({
      version: createPrefill?.version || "",
      targetChannel: createPrefill?.targetChannel || "beta",
      targetPlatforms: createPrefill?.targetPlatforms || [],
      windowsSigning: windowsSigningConfigured,
      cloneFromReleaseId: createPrefill?.cloneFromReleaseId,
    });
  }, [createModalOpen, createPrefill, createForm, windowsSigningConfigured]);

  const syncedReleaseId = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!selected) {
      syncedReleaseId.current = undefined;
      return;
    }
    if (syncedReleaseId.current === selected.id) return;
    syncedReleaseId.current = selected.id;
    const notes = { ...emptyProduct, ...selected.productNotes };
    productForm.setFieldsValue({
      ...notes,
      changeItemsText: JSON.stringify(notes.changeItems || [], null, 2),
    });
    const engineering = { ...emptyEngineering, ...selected.engineeringNotes };
    engineeringForm.setFieldsValue({
      ...engineering,
      breakingChangesText: (engineering.breakingChanges || []).join("\n"),
      baselineText: JSON.stringify(engineering.baselineComponentCommits || {}, null, 2),
    });
  }, [selected, productForm, engineeringForm]);

  useEffect(() => {
    if (permitted("policy")) {
      let active = true;
      void listSecretReferences()
        .then((items) => {
          if (active) setReferences(items);
        })
        .catch((cause: unknown) => {
          if (active) setError(cause as ErrorLike);
        });
      return () => {
        active = false;
      };
    }
  }, [auth.token, auth.role]);

  function loadRelease(release: ProductRelease) {
    syncedReleaseId.current = undefined;
    setSelected(release);
    setReason("");
    setComment("");
    setBinding({});
  }

  async function mutate(
    operation: () => Promise<ProductRelease>,
    savedBlock?: "product" | "engineering",
    reload = false,
  ) {
    if (busy) return;
    setBusy(true);
    setError(null);
    const requestId = sequence.current;
    try {
      const updated = await operation();
      if (
        requestId !== sequence.current ||
        currentSelection.current.productId !== updated.productId ||
        (selected && currentSelection.current.releaseId !== selected.id)
      ) {
        return;
      }
      setReleases((items) => [updated, ...items.filter((item) => item.id !== updated.id)]);
      if (reload || !selected || selected.id !== updated.id) {
        loadRelease(updated);
      } else {
        setSelected({
          ...updated,
          ...(savedBlock !== "product"
            ? { productNotes: selected.productNotes, productNotesRevision: selected.productNotesRevision }
            : {}),
          ...(savedBlock !== "engineering"
            ? {
                engineeringNotes: selected.engineeringNotes,
                engineeringNotesRevision: selected.engineeringNotesRevision,
              }
            : {}),
        });
        if (savedBlock === "product") {
          const notes = { ...emptyProduct, ...updated.productNotes };
          productForm.setFieldsValue({
            ...notes,
            changeItemsText: JSON.stringify(notes.changeItems || [], null, 2),
          });
        }
        if (savedBlock === "engineering") {
          const notes = { ...emptyEngineering, ...updated.engineeringNotes };
          engineeringForm.setFieldsValue({
            ...notes,
            breakingChangesText: (notes.breakingChanges || []).join("\n"),
            baselineText: JSON.stringify(notes.baselineComponentCommits || {}, null, 2),
          });
        }
      }
      const nextChannels = await getProductChannels(updated.productId);
      if (requestId === sequence.current) {
        setChannels(nextChannels.pointers || []);
        setPolicies(nextChannels.policies || []);
      }
    } catch (cause) {
      if (requestId === sequence.current) setError(cause as ErrorLike);
    } finally {
      if (requestId === sequence.current) setBusy(false);
    }
  }

  async function copyEndpoint(text: string, label: string) {
    try {
      if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(text);
      else {
        const input = document.createElement("textarea");
        input.value = text;
        input.style.position = "fixed";
        input.style.opacity = "0";
        document.body.appendChild(input);
        input.select();
        document.execCommand?.("copy");
        input.remove();
      }
      notice.success(`已复制${label}`);
    } catch {
      notice.warning(`无法自动复制${label}，请手动复制`);
    }
  }

  async function downloadChannel(pointer: ChannelPointer) {
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      await downloadChannelRelease(pointer);
    } catch (cause) {
      setError(cause as ErrorLike);
    } finally {
      setBusy(false);
    }
  }

  async function saveNotes(kind: "product" | "engineering") {
    if (!selected) return;
    try {
      if (kind === "product") {
        const { changeItemsText, ...values } = await productForm.validateFields();
        const changeItems: unknown = JSON.parse(changeItemsText || "[]");
        if (
          !Array.isArray(changeItems) ||
          !changeItems.every(
            (item: unknown) =>
              item &&
              typeof item === "object" &&
              "type" in item &&
              typeof item.type === "string" &&
              "text" in item &&
              typeof item.text === "string",
          )
        ) {
          throw new Error("变更条目必须为包含 type、text 的 JSON 数组");
        }
        const notes: ProductNotes = { ...values, changeItems: changeItems as ProductNotes["changeItems"] };
        if (notes.confirmed && (!notes.releaseTitle.trim() || !notes.releaseNotesMarkdown.trim())) {
          throw new Error("确认产品说明前，请填写发布标题和发布说明");
        }
        if (selected.releaseStatus === "published") {
          if (reason.trim().length < 2) throw new Error("发布后修订必须填写 2 到 500 字的原因");
          await mutate(() => patchPublishedNotes(selected, { reason, productNotes: notes }), "product");
        } else {
          await mutate(() => saveProductNotes(selected, notes), "product");
        }
      } else {
        const { breakingChangesText, baselineText, ...values } = await engineeringForm.validateFields();
        const baseline: unknown = JSON.parse(baselineText || "{}");
        if (
          !baseline ||
          Array.isArray(baseline) ||
          typeof baseline !== "object" ||
          !Object.values(baseline).every((value) => typeof value === "string")
        ) {
          throw new Error("组件基线必须为字符串映射 JSON");
        }
        const notes: EngineeringNotes = {
          ...values,
          breakingChanges: breakingChangesText
            .split("\n")
            .map((value) => value.trim())
            .filter(Boolean),
          baselineComponentCommits: baseline as Record<string, string>,
        };
        if (
          notes.confirmed &&
          ((!notes.migrationGuide?.trim() && !notes.noMigrationRequired) ||
            (!(notes.breakingChanges || []).length && !notes.noBreakingChanges) ||
            (notes.noMigrationRequired && Boolean(notes.migrationGuide?.trim())) ||
            (notes.noBreakingChanges && Boolean(notes.breakingChanges?.length)))
        ) {
          throw new Error(
            "确认研发说明前，请填写迁移 / 不兼容内容，或明确声明无需迁移 / 无不兼容变更，不能同时填写互斥内容",
          );
        }
        if (selected.releaseStatus === "published") {
          if (reason.trim().length < 2) throw new Error("发布后修订必须填写 2 到 500 字的原因");
          await mutate(() => patchPublishedNotes(selected, { reason, engineeringNotes: notes }), "engineering");
        } else {
          await mutate(() => saveEngineeringNotes(selected, notes), "engineering");
        }
      }
    } catch (cause) {
      if (cause instanceof Error) setError(cause as ErrorLike);
    }
  }

  function openCreateModal(prefill?: {
    version?: string;
    targetChannel?: ReleaseChannel;
    targetPlatforms?: string[];
    cloneFromReleaseId?: string;
  }) {
    setCreatePrefill(prefill || null);
    setCreateModalOpen(true);
  }

  const editable =
    selected &&
    !selected.notesRepackagePending &&
    ["open", "pending_final_approval", "published"].includes(selected.releaseStatus);
  const releaseReady =
    selected?.docsStatus === "approved" &&
    selected.artifactsStatus === "ready" &&
    selected.repackageStatus === "succeeded" &&
    (selected.boundBuilds || []).every((item) => item.smokeVerifiedAt && item.driftStatus !== "drift_detected");
  const canBind =
    selected?.releaseStatus === "open" &&
    !selected.publishedAt &&
    !selected.notesRepackagePending &&
    permitted("bind");

  const errorBanner = error ? (
    <InlineNotice
      title={translateError(error)}
      code={error.code}
      detail={
        error.code === "RELEASE_REVISION_CONFLICT"
          ? "草稿已保留。重新载入当前发布单，合并后再保存，不能覆盖他人的新修订。"
          : error.code === "RELEASE_APPROVAL_SOD_VIOLATION"
            ? "Stable 终审必须由不同于发布单创建人及任一源 QA 验收人的管理员执行。"
            : undefined
      }
      onClose={() => setError(null)}
    />
  ) : null;

  return (
    <div className="vela-release-workspace">
      {holder}
      {!selected ? (
        <>
          {errorBanner}
          <Tabs
            tabBarExtraContent={
              <Space wrap size="small">
                <Select
                  aria-label="发布产品"
                  value={productId || undefined}
                  style={{ minWidth: 160 }}
                  options={products.map((item) => ({ value: item.id, label: item.name || item.id }))}
                  onChange={setProductId}
                />
                <Button icon={<ReloadOutlined />} onClick={() => void refresh()} loading={busy}>
                  刷新
                </Button>
                <Button
                  type="primary"
                  icon={<PlusOutlined />}
                  disabled={!productId || !permitted("create")}
                  onClick={() => openCreateModal()}
                >
                  新建发布单
                </Button>
              </Space>
            }
            items={[
              {
                key: "releases",
                label: `发布单 (${releases.length})`,
                children: (
                  <TableCard>
                    <Table<ProductRelease>
                      size="small"
                      rowKey="id"
                      loading={busy}
                      dataSource={releases}
                      scroll={{ x: 920 }}
                      pagination={{ pageSize: 10 }}
                      locale={{ emptyText: "此产品尚无发布单" }}
                      columns={[
                        {
                          title: "版本 / 通道",
                          key: "version",
                          width: "26%",
                          render: (_, item) => (
                            <PrimaryCell
                              title={
                                <Button
                                  type="link"
                                  size="small"
                                  disabled={busy}
                                  onClick={() => {
                                    setError(null);
                                    loadRelease(item);
                                  }}
                                >
                                  {item.version} / {formatChannelLabel(item.targetChannel)}
                                </Button>
                              }
                              subtitle={`${item.id} · ${(item.targetPlatforms || []).map((target) => formatTargetLabel(target)).join(" / ") || "—"}`}
                              monoSubtitle
                            />
                          ),
                        },
                        {
                          title: "文档",
                          dataIndex: "docsStatus",
                          render: (value: string) => <StatusTag meta={getReleaseDocsMeta(value)} />,
                        },
                        {
                          title: "绑定",
                          dataIndex: "artifactsStatus",
                          render: (value: string) => <StatusTag meta={getReleaseArtifactsMeta(value)} />,
                        },
                        {
                          title: "封包",
                          dataIndex: "repackageStatus",
                          render: (value: string) => <StatusTag meta={getReleaseRepackageMeta(value)} />,
                        },
                        {
                          title: "发布",
                          dataIndex: "releaseStatus",
                          render: (value: string) => <StatusTag meta={getReleaseStatusMeta(value)} />,
                        },
                        { title: "创建人", dataIndex: "createdBy" },
                        {
                          title: "修订",
                          dataIndex: "revision",
                          align: "right",
                          width: 72,
                          render: (value: number) => <span className="vela-num-cell">r{value}</span>,
                        },
                      ]}
                    />
                  </TableCard>
                ),
              },
              {
                key: "channels",
                label: `通道与回滚 (${channels.length})`,
                children: (
                  <TableCard
                    toolbar={
                      <>
                        <div className="vela-table-card-toolbar-meta">
                          <Typography.Text strong>通道指针</Typography.Text>
                          <Typography.Text type="secondary">
                            {policies.length ? `已配置 ${policies.length} 条访问策略` : "默认仅平台用户可下载"}
                          </Typography.Text>
                        </div>
                        <div className="vela-table-card-toolbar-actions">
                          <Button icon={<SettingOutlined />} onClick={() => setPolicyDrawerOpen(true)}>
                            通道访问策略
                          </Button>
                        </div>
                      </>
                    }
                  >
                    <Table<ChannelPointer>
                      rowKey={(item) => `${item.target}-${item.channel}`}
                      size="small"
                      scroll={{ x: 1000 }}
                      dataSource={channels}
                      pagination={false}
                      locale={{ emptyText: "此产品尚无已发布通道指针" }}
                      columns={[
                        {
                          title: "平台 / 通道",
                          key: "targetChannel",
                          width: 170,
                          render: (_, pointer) => (
                            <PrimaryCell
                              title={formatTargetLabel(pointer.target)}
                              badge={<SubtleChip tone={pointer.channel === "stable" ? "accent" : "info"}>{formatChannelLabel(pointer.channel)}</SubtleChip>}
                              subtitle={pointer.currentVersion || "—"}
                              monoSubtitle
                            />
                          ),
                        },
                        {
                          title: "访问模式",
                          key: "accessMode",
                          width: 120,
                          render: (_, pointer) => (
                            <StatusTag meta={getChannelAccessModeMeta(resolveChannelAccessMode(policies, pointer))} />
                          ),
                        },
                        {
                          title: "当前封包 / SHA-256",
                          key: "currentBuildId",
                          render: (_, pointer) => (
                            <PrimaryCell
                              title={<MonoText>{pointer.currentBuildId || "—"}</MonoText>}
                              subtitle={pointer.sha256 || "—"}
                              monoSubtitle
                            />
                          ),
                        },
                        {
                          title: "分发与回滚",
                          key: "distribution",
                          align: "right",
                          render: (_, pointer) => {
                            const accessMode = resolveChannelAccessMode(policies, pointer);
                            return (
                              <span className="vela-table-actions">
                                {accessMode === "token" ? (
                                  <>
                                    <Button
                                      type="text"
                                      size="small"
                                      onClick={() => void copyEndpoint(channelDownloadUrl(pointer), "通道下载地址")}
                                    >
                                      复制下载地址
                                    </Button>
                                    <Typography.Text type="secondary">需携带 X-Release-Token</Typography.Text>
                                  </>
                                ) : (
                                  <Button
                                    size="small"
                                    type="primary"
                                    disabled={busy}
                                    onClick={() => void downloadChannel(pointer)}
                                  >
                                    下载当前成品
                                  </Button>
                                )}
                                <Button
                                  type="text"
                                  size="small"
                                  onClick={() => void copyEndpoint(channelLatestUrl(pointer), "最新版本元数据地址")}
                                >
                                  复制最新版本地址
                                </Button>
                                <Button type="text" size="small" onClick={() => setHistoryPointer(pointer)}>
                                  历史与回滚
                                </Button>
                              </span>
                            );
                          },
                        },
                      ]}
                    />
                  </TableCard>
                ),
              },
            ]}
          />
        </>
      ) : (
        <section className="vela-release-detail">
          <Breadcrumb
            items={[
              {
                title: (
                  <Button
                    type="link"
                    size="small"
                    icon={<ArrowLeftOutlined />}
                    style={{ padding: 0 }}
                    onClick={() => {
                      setSelected(null);
                      setError(null);
                    }}
                  >
                    产品发布单
                  </Button>
                ),
              },
              { title: `${selected.version} / ${formatChannelLabel(selected.targetChannel)}` },
            ]}
          />
          <div className="vela-panel-bar">
            <Space wrap>
              <Typography.Title level={2}>
                {selected.version} / {formatChannelLabel(selected.targetChannel)}
              </Typography.Title>
              <StatusTag meta={getReleaseStatusMeta(selected.releaseStatus)} />
              <Typography.Text code>{selected.id}</Typography.Text>
              {selected.notesRepackagePending && <Tag color="processing">修订文档重封包中</Tag>}
            </Space>
            <Space wrap>
              <Button
                icon={<ReloadOutlined />}
                loading={busy}
                onClick={() => void mutate(() => getProductRelease(selected.id), undefined, true)}
              >
                重新载入
              </Button>
              <Button
                disabled={!permitted("create")}
                onClick={() =>
                  openCreateModal({
                    version: selected.version,
                    targetChannel: selected.targetChannel === "beta" ? "rc" : "stable",
                    targetPlatforms: selected.targetPlatforms,
                    cloneFromReleaseId: selected.id,
                  })
                }
              >
                克隆到新通道
              </Button>
            </Space>
          </div>
          {errorBanner}
          <Descriptions
            size="small"
            bordered
            column={{ xs: 1, sm: 2, lg: 4 }}
            items={[
              { key: "docs", label: "文档", children: <StatusTag meta={getReleaseDocsMeta(selected.docsStatus)} /> },
              {
                key: "artifacts",
                label: "产物",
                children: <StatusTag meta={getReleaseArtifactsMeta(selected.artifactsStatus)} />,
              },
              {
                key: "repackage",
                label: "封包",
                children: <StatusTag meta={getReleaseRepackageMeta(selected.repackageStatus)} />,
              },
              { key: "revision", label: "动作修订", children: selected.revision },
            ]}
          />
          <Space wrap className="vela-release-actions">
            <Button
              disabled={
                busy ||
                !permitted("repackage") ||
                selected.releaseStatus !== "open" ||
                selected.docsStatus !== "approved" ||
                selected.artifactsStatus !== "ready" ||
                (selected.boundBuilds || []).some((item) => item.driftStatus === "drift_detected")
              }
              onClick={() => void mutate(() => releaseAction(selected, "repackage"))}
            >
              开始 / 重试未完成封包
            </Button>
            <Popconfirm
              title={selected.targetChannel === "stable" ? "确认终审并原子切换 Stable 通道？" : "确认发布并切换通道？"}
              onConfirm={() => mutate(() => releaseAction(selected, "publish", { comment }))}
            >
              <Button
                type="primary"
                disabled={
                  busy ||
                  !permitted("publish") ||
                  !releaseReady ||
                  (selected.targetChannel === "stable"
                    ? selected.releaseStatus !== "pending_final_approval"
                    : !["open", "published"].includes(selected.releaseStatus))
                }
              >
                {selected.targetChannel === "stable" ? "Stable 管理员终审" : "发布 / 刷新通道"}
              </Button>
            </Popconfirm>
            <Button
              disabled={busy || !permitted("repackage") || selected.releaseStatus !== "published"}
              onClick={() => void mutate(() => releaseAction(selected, "repackage-notes"))}
            >
              基于原构建快照重封包文档
            </Button>
            <Popconfirm
              title="取消发布单并释放此单据占用？"
              onConfirm={() => mutate(() => releaseAction(selected, "cancel"))}
            >
              <Button
                danger
                disabled={
                  busy ||
                  !permitted("cancel") ||
                  Boolean(selected.publishedAt) ||
                  selected.notesRepackagePending ||
                  !["open", "pending_final_approval"].includes(selected.releaseStatus)
                }
              >
                取消发布单
              </Button>
            </Popconfirm>
          </Space>

          <Tabs
            items={[
              {
                key: "notes",
                label: "发布说明",
                children: (
                  <Space direction="vertical" size={12} style={{ width: "100%" }}>
                    {selected.releaseStatus === "published" && (
                      <Form.Item label="本次在线文案修订原因（必填）" style={{ marginBottom: 0 }}>
                        <Input.TextArea
                          maxLength={500}
                          value={reason}
                          onChange={(event) => setReason(event.target.value)}
                          rows={2}
                        />
                      </Form.Item>
                    )}
                    <div className="vela-release-notes">
                      <section>
                        <Typography.Title level={4}>产品说明 · r{selected.productNotesRevision}</Typography.Title>
                        <Form
                          name="product-notes"
                          form={productForm}
                          layout="vertical"
                          disabled={!editable || !permitted("productNotes") || busy}
                          onValuesChange={(changed: Partial<ProductForm>) => {
                            if (!("confirmed" in changed)) productForm.setFieldValue("confirmed", false);
                          }}
                        >
                          <Form.Item name="releaseTitle" label="发布标题" rules={[{ max: 120 }]}>
                            <Input />
                          </Form.Item>
                          <Form.Item name="releaseNotesMarkdown" label="发布说明（Markdown）">
                            <Input.TextArea rows={6} maxLength={65536} />
                          </Form.Item>
                          <Form.Item name="changeItemsText" label="变更条目（JSON）">
                            <Input.TextArea rows={3} />
                          </Form.Item>
                          <Form.Item name="upgradeNotice" label="升级注意事项">
                            <Input.TextArea rows={2} />
                          </Form.Item>
                          <Form.Item name="audience" label="面向用户">
                            <Input />
                          </Form.Item>
                          <Form.Item name="confirmed" label="产品确认" valuePropName="checked">
                            <Switch />
                          </Form.Item>
                          <Button
                            type="primary"
                            disabled={!editable || !permitted("productNotes")}
                            loading={busy}
                            onClick={() => void saveNotes("product")}
                          >
                            保存产品说明
                          </Button>
                        </Form>
                      </section>
                      <section>
                        <Typography.Title level={4}>研发说明 · r{selected.engineeringNotesRevision}</Typography.Title>
                        <Form
                          name="engineering-notes"
                          form={engineeringForm}
                          layout="vertical"
                          disabled={!editable || !permitted("engineeringNotes") || busy}
                          onValuesChange={(changed: Partial<EngineeringForm>) => {
                            if (!("confirmed" in changed)) engineeringForm.setFieldValue("confirmed", false);
                          }}
                        >
                          <Form.Item name="migrationGuide" label="迁移指南">
                            <Input.TextArea rows={3} />
                          </Form.Item>
                          <Form.Item name="noMigrationRequired" label="无需迁移" valuePropName="checked">
                            <Switch />
                          </Form.Item>
                          <Form.Item name="breakingChangesText" label="不兼容变更（每行一项）">
                            <Input.TextArea rows={3} />
                          </Form.Item>
                          <Form.Item name="noBreakingChanges" label="无不兼容变更" valuePropName="checked">
                            <Switch />
                          </Form.Item>
                          <Form.Item name="rollbackGuide" label="回滚指引">
                            <Input.TextArea rows={2} />
                          </Form.Item>
                          <Form.Item name="minDependencies" label="最低依赖版本">
                            <Input />
                          </Form.Item>
                          <Form.Item name="baselineText" label="组件基线（JSON）">
                            <Input.TextArea rows={3} />
                          </Form.Item>
                          <Form.Item name="confirmed" label="研发确认" valuePropName="checked">
                            <Switch />
                          </Form.Item>
                          <Button
                            type="primary"
                            disabled={!editable || !permitted("engineeringNotes")}
                            loading={busy}
                            onClick={() => void saveNotes("engineering")}
                          >
                            保存研发说明
                          </Button>
                        </Form>
                      </section>
                    </div>
                  </Space>
                ),
              },
              {
                key: "bindings",
                label: `平台绑定与封包 (${selected.targetPlatforms.length})`,
                children: (
                  <Space direction="vertical" size={12} style={{ width: "100%" }}>
                    <div className="vela-table-surface">
                      <Table
                        size="small"
                        rowKey="target"
                        pagination={false}
                        scroll={{ x: 960 }}
                        dataSource={selected.targetPlatforms.map((target) => ({
                          target,
                          bound: selected.boundBuilds?.find((item) => item.target === target),
                        }))}
                        columns={[
                          { title: "平台", dataIndex: "target", width: 100, render: (value: string) => formatTargetLabel(value) },
                          {
                            title: "源验收构建",
                            key: "source",
                            render: (_, row) => (
                              <Space direction="vertical" size={4}>
                                <span>{row.bound?.sourceQaBuildId || "未绑定"}</span>
                                <Select
                                  aria-label={`${row.target} QA 构建`}
                                  style={{ width: 240 }}
                                  value={binding[row.target]}
                                  placeholder="选择同版本已验收构建"
                                  onChange={(value) => setBinding((current) => ({ ...current, [row.target]: value }))}
                                  options={builds
                                    .filter(
                                      (item) =>
                                        item.productId === selected.productId &&
                                        item.target === row.target &&
                                        item.version === selected.version &&
                                        item.kind !== "release_repackage" &&
                                        item.status === "succeeded" &&
                                        item.qaQualification?.status === "release_eligible" &&
                                        item.qaQualification.eligibleChannels?.includes(selected.targetChannel),
                                    )
                                    .map((item) => ({ value: item.id, label: item.id }))}
                                  disabled={!canBind}
                                />
                              </Space>
                            ),
                          },
                          {
                            title: "漂移 / 证据",
                            key: "drift",
                            render: (_, row) => (
                              <Space direction="vertical" size={2}>
                                <StatusTag meta={getDriftStatusMeta(row.bound?.driftStatus)} />
                                {row.bound?.driftDiffs?.map((diff) => (
                                  <span key={diff.componentId}>
                                    {diff.componentId}: {diff.fromRef || "空"} → {diff.toRef || "空"}
                                  </span>
                                ))}
                                <Typography.Text code>{row.bound?.buildLockHash}</Typography.Text>
                              </Space>
                            ),
                          },
                          {
                            title: "封包 / 冒烟",
                            key: "package",
                            render: (_, row) => (
                              <Space direction="vertical" size={2}>
                                <StatusTag meta={getReleaseRepackageMeta(row.bound?.repackageStatus)} />
                                {row.target === "windows" && (
                                  row.bound?.windowsSigningStatus === "signed" || row.bound?.windowsSigningApplied ? (
                                    <StatusDot label="已签名" tone="success" />
                                  ) : row.bound?.windowsSigningStatus === "pending" ? (
                                    <StatusDot label="待签名" tone="processing" />
                                  ) : row.bound?.windowsSigningStatus === "skipped" || selected.windowsSigning === false ? (
                                    <StatusDot label="未签名（已跳过）" tone="default" />
                                  ) : (
                                    <StatusDot label="未签名" tone="warning" />
                                  )
                                )}
                                <span>{row.bound?.repackagedBuildId}</span>
                                <span>{row.bound?.smokeVerifiedAt ? "冒烟通过" : "未验证"}</span>
                                {row.bound?.repackageError && (
                                  <Typography.Text type="danger">{row.bound.repackageError}</Typography.Text>
                                )}
                                <Typography.Text code>{row.bound?.finalSha256}</Typography.Text>
                              </Space>
                            ),
                          },
                          {
                            title: "操作",
                            key: "actions",
                            render: (_, row) => (
                              <Space wrap size="small">
                                <Button
                                  size="small"
                                  type="primary"
                                  disabled={busy || !binding[row.target] || !canBind}
                                  onClick={() =>
                                    void mutate(() =>
                                      releaseAction(selected, "bind-build", { buildId: binding[row.target] }),
                                    )
                                  }
                                >
                                  绑定
                                </Button>
                                <Button
                                  size="small"
                                  disabled={busy || !row.bound || !canBind}
                                  onClick={() => void mutate(() => unbindReleaseBuild(selected, row.target))}
                                >
                                  解绑
                                </Button>
                                {row.bound?.repackageStatus === "failed" && (
                                  <Button
                                    size="small"
                                    disabled={busy || !permitted("repackage") || selected.releaseStatus !== "open"}
                                    onClick={() =>
                                      void mutate(() => releaseAction(selected, "repackage", { targets: [row.target] }))
                                    }
                                  >
                                    重试此平台
                                  </Button>
                                )}
                              </Space>
                            ),
                          },
                        ]}
                      />
                    </div>
                    <Form.Item label="漂移确认 / 终审意见" style={{ marginBottom: 0 }}>
                      <Input.TextArea
                        value={comment}
                        onChange={(event) => setComment(event.target.value)}
                        rows={2}
                      />
                    </Form.Item>
                    <div>
                      <Button
                        disabled={
                          busy ||
                          !permitted("drift") ||
                          !comment.trim() ||
                          !(selected.boundBuilds || []).some((item) => item.driftStatus === "drift_detected")
                        }
                        onClick={() => void mutate(() => releaseAction(selected, "acknowledge-drift", { comment }))}
                      >
                        确认全部组件漂移
                      </Button>
                    </div>
                  </Space>
                ),
              },
              {
                key: "history",
                label: `修订历史 (${selected.notesRevisions?.length || 0})`,
                children: (
                  <List
                    size="small"
                    dataSource={selected.notesRevisions || []}
                    locale={{ emptyText: "暂无发布后文案修订记录" }}
                    renderItem={(item) => (
                      <List.Item>
                        r{item.revision} · {item.reason} · {item.editedBy} · {item.editedAt}
                      </List.Item>
                    )}
                  />
                ),
              },
            ]}
          />
        </section>
      )}

      <Modal
        title="新建发布单"
        open={createModalOpen}
        onCancel={() => setCreateModalOpen(false)}
        okText="创建发布单"
        cancelText="取消"
        confirmLoading={busy}
        okButtonProps={{ disabled: !productId || !permitted("create") }}
        onOk={() => {
          void createForm.validateFields().then(async (values) => {
            await mutate(() => createProductRelease({ productId, ...values }));
            setCreateModalOpen(false);
          });
        }}
      >
        <Form
          form={createForm}
          layout="vertical"
          initialValues={{ targetChannel: "beta", targetPlatforms: [] }}
        >
          <Form.Item
            name="version"
            label="发布版本"
            rules={[
              { required: true, message: "请输入发布版本" },
              { pattern: /^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$/, message: "版本格式不正确" },
              {
                validator: (_, value: string) =>
                  value?.trim().toLowerCase() === "latest"
                    ? Promise.reject(new Error("发布单不能使用 latest"))
                    : Promise.resolve(),
              },
            ]}
          >
            <Input placeholder="2.4.0" />
          </Form.Item>
          <Form.Item name="targetChannel" label="目标通道" rules={[{ required: true }]}>
            <Select options={["beta", "rc", "stable"].map((value) => ({ value, label: formatChannelLabel(value) }))} />
          </Form.Item>
          <Form.Item name="targetPlatforms" label="目标平台" rules={[{ required: true, type: "array", min: 1 }]}>
            <Select mode="multiple" options={(product?.targets || []).map((value) => ({ value, label: formatTargetLabel(value) }))} />
          </Form.Item>
          {watchedCreatePlatforms.includes("windows") && (
            <Form.Item
              name="windowsSigning"
              label="Windows 代码签名"
              valuePropName="checked"
              extra={
                windowsSigningConfigured
                  ? "当前服务端已配置签名命令，可自由开启或跳过签名（结果会写入发布证据）"
                  : "当前服务端未配置签名命令（WINDOWS_SIGNING_CMD），请保持关闭以跳过签名，或在服务端配置后开启"
              }
            >
              <Switch aria-label="发布单 Windows 代码签名" />
            </Form.Item>
          )}
          <Form.Item name="cloneFromReleaseId" label="克隆文案自（可选）">
            <Select
              allowClear
              options={releases.map((item) => ({
                value: item.id,
                label: `${item.version} / ${formatChannelLabel(item.targetChannel)} / ${item.id}`,
              }))}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        title="通道访问策略"
        open={policyDrawerOpen}
        width={620}
        onClose={() => setPolicyDrawerOpen(false)}
        extra={
          <Space>
            <Button
              disabled={!permitted("policy")}
              onClick={() =>
                setPolicies((items) => [
                  ...items,
                  {
                    channel:
                      ["beta", "rc", "stable"].find(
                        (channel) => !items.some((item) => item.channel === channel && !item.target),
                      ) || "beta",
                    accessMode: "platform",
                  },
                ])
              }
            >
              添加策略
            </Button>
            <Button
              type="primary"
              disabled={!permitted("policy") || busy || policies.some((item) => item.accessMode === "token" && !item.tokenSecretRef)}
              loading={busy}
              onClick={async () => {
                setBusy(true);
                setError(null);
                try {
                  await saveChannelPolicies(productId, policies);
                  await refresh();
                  setPolicyDrawerOpen(false);
                  notice.success("通道访问策略已保存");
                } catch (cause) {
                  setError(cause as ErrorLike);
                } finally {
                  setBusy(false);
                }
              }}
            >
              保存访问策略
            </Button>
          </Space>
        }
      >
        <Space direction="vertical" size={12} style={{ width: "100%" }}>
          {policies.length === 0 ? (
            <Typography.Text type="secondary">暂无自定义策略，默认仅平台登录用户访问。</Typography.Text>
          ) : (
            policies.map((policy, index) => (
              <Space wrap key={index} className="vela-release-policy">
                <Select
                  aria-label="策略通道"
                  value={policy.channel}
                  disabled={!permitted("policy")}
                  options={["beta", "rc", "stable"].map((value) => ({ value, label: formatChannelLabel(value) }))}
                  onChange={(channel) =>
                    setPolicies((items) => items.map((item, i) => (i === index ? { ...item, channel } : item)))
                  }
                />
                <Select
                  aria-label="策略平台"
                  allowClear
                  placeholder="所有平台"
                  value={policy.target}
                  disabled={!permitted("policy")}
                  options={(product?.targets || []).map((value) => ({ value, label: formatTargetLabel(value) }))}
                  onChange={(target: string | undefined) =>
                    setPolicies((items) => items.map((item, i) => (i === index ? { ...item, target } : item)))
                  }
                />
                <Select
                  aria-label="访问模式"
                  value={policy.accessMode}
                  disabled={!permitted("policy")}
                  options={(["platform", "token", "public"] as const).map((value) => ({
                    value,
                    label: getChannelAccessModeMeta(value).label,
                  }))}
                  onChange={(accessMode: ChannelPolicy["accessMode"]) =>
                    setPolicies((items) =>
                      items.map((item, i) =>
                        i === index
                          ? { ...item, accessMode, tokenSecretRef: accessMode === "token" ? item.tokenSecretRef : undefined }
                          : item,
                      ),
                    )
                  }
                />
                {policy.accessMode === "token" && (
                  <Select
                    aria-label="分发令牌密钥引用"
                    showSearch
                    value={policy.tokenSecretRef}
                    style={{ minWidth: 200 }}
                    disabled={!permitted("policy")}
                    options={references.map((item) => ({ value: item.secretRef, label: item.name || item.secretRef }))}
                    onChange={(tokenSecretRef) =>
                      setPolicies((items) =>
                        items.map((item, i) => (i === index ? { ...item, tokenSecretRef } : item)),
                      )
                    }
                  />
                )}
                <Button
                  size="small"
                  danger
                  disabled={!permitted("policy")}
                  onClick={() => setPolicies((items) => items.filter((_, i) => i !== index))}
                >
                  移除
                </Button>
              </Space>
            ))
          )}
        </Space>
      </Drawer>

      <Drawer
        title={historyPointer ? `${formatTargetLabel(historyPointer.target)} / ${formatChannelLabel(historyPointer.channel)} · 历史与回滚` : "历史与回滚"}
        open={Boolean(historyPointer)}
        width={580}
        onClose={() => setHistoryPointer(null)}
      >
        {historyPointer && (
          <ChannelHistory
            pointer={historyPointer}
            canRollback={permitted("rollback")}
            onChanged={async () => {
              await refresh();
              setHistoryPointer(null);
            }}
            onError={setError}
          />
        )}
      </Drawer>
    </div>
  );
}

function ChannelHistory({
  pointer,
  canRollback,
  onChanged,
  onError,
}: {
  pointer: ChannelPointer;
  canRollback: boolean;
  onChanged: () => Promise<void>;
  onError: (error: ErrorLike) => void;
}) {
  const [targetBuildId, setTargetBuildId] = useState<string>();
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <Space direction="vertical" size={16} style={{ width: "100%" }}>
      <List
        size="small"
        dataSource={pointer.history || []}
        locale={{ emptyText: "尚无可回滚的历史指针" }}
        renderItem={(item) => (
          <List.Item>
            {item.version} · {item.buildId} · {item.action} · {item.reason || ""} · {item.actorId}
          </List.Item>
        )}
      />
      <Space wrap>
        <Select
          aria-label="回滚目标构建"
          placeholder="选择历史成品"
          style={{ minWidth: 220 }}
          options={(pointer.history || []).map((item) => ({
            value: item.buildId,
            label: `${item.version} / ${item.buildId}`,
          }))}
          value={targetBuildId}
          onChange={setTargetBuildId}
          disabled={!canRollback}
        />
        <Input
          aria-label="回滚原因"
          placeholder="回滚原因（2 到 500 字）"
          maxLength={500}
          value={reason}
          onChange={(event) => setReason(event.target.value)}
          disabled={!canRollback}
        />
        <Popconfirm
          title="确认回滚通道指针？不会改写任何历史文件。"
          onConfirm={async () => {
            if (!targetBuildId) return;
            setBusy(true);
            try {
              await rollbackChannel(pointer, targetBuildId, reason);
              await onChanged();
            } catch (cause) {
              onError(cause as ErrorLike);
            } finally {
              setBusy(false);
            }
          }}
        >
          <Button danger loading={busy} disabled={!canRollback || !targetBuildId || reason.trim().length < 2}>
            回滚通道
          </Button>
        </Popconfirm>
      </Space>
    </Space>
  );
}
