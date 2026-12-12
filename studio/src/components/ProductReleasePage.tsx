import { useDiscardDialog } from "./useDiscardDialog";
import { useEffect, useRef, useState } from "react";
import {
  Breadcrumb,
  Button,
  Descriptions,
  Drawer,
  Form,
  Grid,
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
  windowsSigningConfigured = false, onBuild, onInspect, onDownload, onDirtyChange,
}: {
  products: Product[];
  builds: BuildRecord[];
  auth: AuthState;
  initialReleaseId?: string;
  initialProductId?: string;
  windowsSigningConfigured?: boolean;
  onDirtyChange?: (dirty: boolean) => void;
  onBuild?: (release: ProductRelease, target: string) => void;
  onInspect?: (id: string, channel?: ReleaseChannel) => void;
  onDownload?: (build: BuildRecord) => void;
}) {
  const compact = Grid.useBreakpoint().xs;
  const [notice, holder] = message.useMessage();
  const [productId, setProductId] = useState(initialProductId || products[0]?.id || "");
  const [releases, setReleases] = useState<ProductRelease[]>([]);
  const [selected, setSelected] = useState<ProductRelease | null>(null);
  const [stage, setStage] = useState(0);
  const [drafts, setDrafts] = useState({ product: false, engineering: false });
  const editing = drafts.product || drafts.engineering;
  const { confirmDiscard, discardHolder } = useDiscardDialog();
  const [changed, setChanged] = useState({ product: false, engineering: false });
  const dirty = changed.product || changed.engineering;
  useEffect(() => {
    onDirtyChange?.(dirty);
    return () => onDirtyChange?.(false);
  }, [dirty, onDirtyChange]);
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
  const [driftComment, setDriftComment] = useState("");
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
    setDrafts({ product: false, engineering: false });
    setChanged({ product: false, engineering: false });
    resetProductNotes(selected);
    resetEngineeringNotes(selected);
  }, [selected, productForm, engineeringForm]);

  function resetProductNotes(release: ProductRelease) {
    const notes = { ...emptyProduct, ...release.productNotes };
    productForm.setFieldsValue({
      ...notes,
      changeItemsText: JSON.stringify(notes.changeItems || [], null, 2),
    });
  }

  function resetEngineeringNotes(release: ProductRelease) {
    const engineering = { ...emptyEngineering, ...release.engineeringNotes };
    engineeringForm.setFieldsValue({
      ...engineering,
      breakingChangesText: (engineering.breakingChanges || []).join("\n"),
      baselineText: JSON.stringify(engineering.baselineComponentCommits || {}, null, 2),
    });
  }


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
    if (selected?.id !== release.id) {
      setStage(release.releaseStatus !== "open" || release.repackageStatus === "succeeded" ? 4
        : release.artifactsStatus !== "ready" ? 1 : release.docsStatus !== "approved" ? 2 : 3);
    }
    setSelected(release);
    setReason("");
    setComment("");
    setDriftComment("");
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
      if (savedBlock) {
        setDrafts(current => ({ ...current, [savedBlock]: false }));
        setChanged(current => ({ ...current, [savedBlock]: false }));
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
        if (savedBlock === "product") resetProductNotes(updated);
        if (savedBlock === "engineering") resetEngineeringNotes(updated);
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

  const drift = selected?.boundBuilds?.some(item => item.driftStatus === "drift_detected");
  const published = selected?.releaseStatus === "published";
  const steps = ["发布计划", "选择发布包", "发布说明", "正式封包与验证", "审批与发布"];
  const complete = [true, selected?.artifactsStatus === "ready" && !drift, selected?.docsStatus === "approved", releaseReady, published];
  const pendingStage = !complete[1] ? 1 : !complete[2] ? 2 : !releaseReady ? 3 : 4;
  const blockedStage = !published && selected?.releaseStatus !== "canceled" && stage > pendingStage && stage > 2;
  const cancelNotes = async (block: keyof typeof drafts) => {
    if (!selected || (changed[block] && !(await confirmDiscard(block === "product" ? "产品说明" : "研发说明")))) return;
    if (block === "product") resetProductNotes(selected);
    else resetEngineeringNotes(selected);
    if (!(drafts.product && drafts.engineering)) setReason("");
    setChanged(current => ({ ...current, [block]: false }));
    setDrafts({ ...drafts, [block]: false });
  };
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
      {discardHolder}
      {!selected ? (
        <>
          {errorBanner}
          <div className="product-actions">
                <Select
                  aria-label="发布产品"
                  value={productId || undefined}
                  options={products.map((item) => ({ value: item.id, label: item.name || item.id }))}
                  onChange={setProductId}
                />
              <Space wrap size="small">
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
          </div>
          <Tabs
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
                      scroll={compact ? undefined : { x: 920 }}
                      tableLayout={compact ? "fixed" : undefined}
                      pagination={{ pageSize: 10 }}
                      locale={{ emptyText: "此产品尚无发布单" }}
                      columns={[
                        {
                          title: "版本 / 通道",
                          key: "version",
                          width: compact ? "70%" : "26%",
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
                          hidden: compact,
                          dataIndex: "docsStatus",
                          render: (value: string) => <StatusTag meta={getReleaseDocsMeta(value)} />,
                        },
                        {
                          title: "绑定",
                          hidden: compact,
                          dataIndex: "artifactsStatus",
                          render: (value: string) => <StatusTag meta={getReleaseArtifactsMeta(value)} />,
                        },
                        {
                          title: "封包",
                          hidden: compact,
                          dataIndex: "repackageStatus",
                          render: (value: string) => <StatusTag meta={getReleaseRepackageMeta(value)} />,
                        },
                        {
                          title: "发布",
                          dataIndex: "releaseStatus",
                          render: (value: string) => <StatusTag meta={getReleaseStatusMeta(value)} />,
                        },
                        { title: "创建人", dataIndex: "createdBy", hidden: compact },
                        {
                          title: "修订",
                          hidden: compact,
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
                    disabled={busy}
                    onClick={async () => {
                      if (dirty && !(await confirmDiscard("发布说明"))) return;
                      setChanged({ product: false, engineering: false });
                      setDrafts({ product: false, engineering: false });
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
                loading={busy} disabled={editing}
                onClick={() => void mutate(() => getProductRelease(selected.id), undefined, true)}
              >
                重新载入
              </Button>
              {!editing && <details className="release-more">
                <summary>更多操作</summary>
                <div>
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
                {published && (
            <Button
              disabled={busy || !permitted("repackage") || selected.releaseStatus !== "published"}
              onClick={() => void mutate(() => releaseAction(selected, "repackage-notes"))}
            >
              基于原构建快照重封包文档
            </Button>
                )}
                {!selected.publishedAt && selected.releaseStatus !== "canceled" && (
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
                )}
                </div>
              </details>}
            </Space>
          </div>
          {errorBanner}
          <nav className="release-progress" aria-label="发布步骤">
            {steps.map((label, index) => <Button type="text" key={label} aria-current={index === stage ? "step" : undefined}
              disabled={busy || editing} onClick={() => setStage(index)}>
              <span aria-hidden="true">{complete[index] ? "✓" : index + 1}</span>{label}
            </Button>)}
          </nav>
          {stage === 0 && <Descriptions className="flow-panel" size="small" column={{xs:1, sm:2}}>
            <Descriptions.Item label="产品">{products.find(p => p.id === selected.productId)?.name || selected.productId}</Descriptions.Item>
            <Descriptions.Item label="发布版本">{selected.version}</Descriptions.Item>
            <Descriptions.Item label="目标通道">{formatChannelLabel(selected.targetChannel)}</Descriptions.Item>
            <Descriptions.Item label="目标平台">{selected.targetPlatforms.map(t => formatTargetLabel(t)).join("、")}</Descriptions.Item>
            <Descriptions.Item label="创建人">{selected.createdBy}</Descriptions.Item>
            {selected.targetPlatforms.includes("windows") && <Descriptions.Item label="Windows 签名">{selected.windowsSigning ? "开启" : "关闭"}</Descriptions.Item>}
          </Descriptions>}
          {stage === 1 && <section className="release-stage">
            <Typography.Text type="secondary">每个平台选择同产品、同版本且已通过当前通道 QA 验收的候选包。发布说明可同时准备。</Typography.Text>
            {selected.targetPlatforms.map(target => {
              const bound = selected.boundBuilds?.find(b => b.target === target);
              const matches = builds.filter(b => b.productId === selected.productId && b.target === target && b.version === selected.version && b.kind !== "release_repackage");
              const eligible = matches.filter(b => b.status === "succeeded" && b.qaQualification?.status === "release_eligible" && b.qaQualification.eligibleChannels?.includes(selected.targetChannel));
              const pending = matches.find(b => b.status === "succeeded" && b.qaQualification?.status !== "rejected") || matches.find(b => ["pending_approval","queued","running"].includes(b.status));
              return <div key={target} className="release-platform">
                <strong>{formatTargetLabel(target)}</strong>
                <div>{bound ? <Button type="link" onClick={() => onInspect?.(bound.sourceQaBuildId)}>{bound.sourceQaBuildId}</Button>
                  : eligible.length ? <Select aria-label={target + " QA 构建"} style={{width:"100%"}} placeholder="选择已验收候选包"
                    value={binding[target]} disabled={!canBind} options={eligible.map(b => ({label:b.id + " · " + (b.profile || "默认环境"),value:b.id}))}
                    onChange={id => setBinding(current => ({...current,[target]:id}))} />
                  : pending ? pending.status === "succeeded" ? "尚未通过当前通道 QA 验收" : "候选构建尚未完成" : "没有匹配的候选包"}
                  {bound?.driftStatus === "drift_detected" && <div>组件版本有变动{bound.driftDiffs?.map(d => <p key={d.componentId}>{d.componentId} · {d.fromRef} → {d.toRef}</p>)}</div>}
                  {bound && <details><summary>构建证据</summary><code>{bound.buildLockHash}</code></details>}
                </div>
                <Space wrap>
                  {bound ? <Button disabled={!canBind || busy} onClick={() => void mutate(() => unbindReleaseBuild(selected,target))}>解除绑定</Button>
                    : eligible.length ? <Button disabled={!binding[target] || !canBind || busy} onClick={() => void mutate(() => releaseAction(selected,"bind-build",{buildId:binding[target]}))}>确认选择</Button>
                    : pending?.status === "succeeded" ? <Button onClick={() => onInspect?.(pending.id, selected.targetChannel)}>查看{formatChannelLabel(selected.targetChannel)} 门禁</Button>
                    : pending ? <Button onClick={() => onInspect?.(pending.id)}>查看构建</Button>
                    : onBuild && selected.releaseStatus === "open" && <Button onClick={() => onBuild(selected,target)}>发起构建</Button>}
                </Space>
              </div>;
            })}
            {drift && <>
                    <Form.Item label="漂移确认意见" style={{ marginBottom: 0 }}>
                      <Input.TextArea
                        value={driftComment}
                        onChange={(event) => setDriftComment(event.target.value)}
                        rows={2}
                      />
                    </Form.Item>
                    <div>
                      <Button
                        disabled={
                          busy ||
                          !permitted("drift") ||
                          !driftComment.trim() ||
                          !(selected.boundBuilds || []).some((item) => item.driftStatus === "drift_detected")
                        }
                        onClick={() => void mutate(() => releaseAction(selected, "acknowledge-drift", { comment: driftComment }))}
                      >
                        确认全部组件漂移
                      </Button>
                    </div>
            </>}
          </section>}
          <div className="flow-panel" hidden={stage !== 2}>
                  <Space direction="vertical" size={12} style={{ width: "100%" }}>
                    {editing && published && (
                      <Form.Item label="本次在线文案修订原因（必填）" style={{ marginBottom: 0 }}>
                        <Input.TextArea
                          maxLength={500}
                          value={reason}
                          onChange={(event) => {
                            setReason(event.target.value);
                            setChanged(current => ({
                              product: current.product || drafts.product,
                              engineering: current.engineering || drafts.engineering,
                            }));
                          }}
                          rows={2}
                        />
                      </Form.Item>
                    )}
                    <div className="vela-release-notes">
                      <section>
                        <Typography.Title level={4}>产品说明 · r{selected.productNotesRevision}</Typography.Title>

            <StatusDot tone={selected.productNotes?.confirmed ? "success" : "default"} label={selected.productNotes?.confirmed ? "已确认" : "待确认"} />
            {!drafts.product && <>
              <div className="release-copy">
                <strong>{selected.productNotes?.releaseTitle || "尚未填写发布标题"}</strong>
                <p>{selected.productNotes?.releaseNotesMarkdown || "说明产品变化与用户收益。"}</p>
                {selected.productNotes?.changeItems?.map((item,i) => <p key={i}>{item.type} · {item.text}</p>)}
                {selected.productNotes?.upgradeNotice && <p>升级注意事项 · {selected.productNotes.upgradeNotice}</p>}
                {selected.productNotes?.audience && <p>面向用户 · {selected.productNotes.audience}</p>}
              </div>
              {editable && permitted("productNotes") && <Button disabled={busy} onClick={() => setDrafts({ ...drafts, product: true })}>编辑产品说明</Button>}
            </>}
            <div hidden={!drafts.product}>
                        <Form
                          name="product-notes"
                          form={productForm}
                          layout="vertical"
                          disabled={!editable || !permitted("productNotes") || busy}
                          onValuesChange={(changed: Partial<ProductForm>) => {
                            setChanged(current => ({ ...current, product: true }));
                            if (!("confirmed" in changed)) productForm.setFieldValue("confirmed", false);
                          }}
                        >
                          <Form.Item name="releaseTitle" label="发布标题" rules={[{ max: 120 }]}>
                            <Input />
                          </Form.Item>
                          <Form.Item name="releaseNotesMarkdown" label="发布说明（Markdown）">
                            <Input.TextArea rows={6} maxLength={65536} />
                          </Form.Item>
<details className="delivery-disclosure"><summary>高级变更条目</summary>
                          <Form.Item name="changeItemsText" label="变更条目（JSON）">
                            <Input.TextArea rows={3} />
                          </Form.Item>
</details>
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
              <Button disabled={busy} type="text" onClick={() => cancelNotes("product")}>取消编辑</Button></div>
                      </section>
                      <section>
                        <Typography.Title level={4}>研发说明 · r{selected.engineeringNotesRevision}</Typography.Title>
            <StatusDot tone={selected.engineeringNotes?.confirmed ? "success" : "default"} label={selected.engineeringNotes?.confirmed ? "已确认" : "待确认"} />
            {!drafts.engineering && <>
              <div className="release-copy">
                <p>{selected.engineeringNotes?.noMigrationRequired ? "无需迁移" : selected.engineeringNotes?.migrationGuide || "尚未填写迁移指南"}</p>
                <p>{selected.engineeringNotes?.noBreakingChanges ? "无不兼容变更" : selected.engineeringNotes?.breakingChanges?.join("、")}</p>
                {selected.engineeringNotes?.rollbackGuide && <p>回滚指引 · {selected.engineeringNotes.rollbackGuide}</p>}
                {selected.engineeringNotes?.minDependencies && <p>最低依赖 · {selected.engineeringNotes.minDependencies}</p>}
              </div>
              {editable && permitted("engineeringNotes") && <Button disabled={busy} onClick={() => setDrafts({ ...drafts, engineering: true })}>编辑研发说明</Button>}
            </>}
            <div hidden={!drafts.engineering}>
                        <Form
                          name="engineering-notes"
                          form={engineeringForm}
                          layout="vertical"
                          disabled={!editable || !permitted("engineeringNotes") || busy}
                          onValuesChange={(changed: Partial<EngineeringForm>) => {
                            setChanged(current => ({ ...current, engineering: true }));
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
                          <details className="delivery-disclosure"><summary>高级组件基线</summary><Form.Item name="baselineText" label="组件基线（JSON）">
                            <Input.TextArea rows={3} />
                          </Form.Item>
                          </details><Form.Item name="confirmed" label="研发确认" valuePropName="checked">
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
              <Button disabled={busy} type="text" onClick={() => cancelNotes("engineering")}>取消编辑</Button></div>
                      </section>
                    </div>
                  </Space>
            <details><summary>修订历史 ({selected.notesRevisions?.length || 0})</summary>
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
            </details>
          </div>
          {blockedStage && <section className="release-stage" key={stage}>
            <strong>{steps[stage]}前还需要完成以下事项</strong>
            {!complete[1] && <Button onClick={() => setStage(1)}>{drift ? "处理发布包漂移" : "补齐各平台发布包"}</Button>}
            {!complete[2] && <Button onClick={() => setStage(2)}>完成产品和研发说明确认</Button>}
            {pendingStage === 3 && <Button onClick={() => setStage(3)}>查看封包与验证进度</Button>}
          </section>}
          {stage === 3 && !blockedStage && <section className="release-stage">
            {selected.targetPlatforms.map(target => {
              const bound = selected.boundBuilds?.find(item => item.target === target);
              const outputId = bound?.repackagedBuildId;
              const output = builds.find(item => item.id === outputId);
              return <div key={target} className="release-platform">
                <strong>{formatTargetLabel(target)}</strong>
                <div><StatusTag meta={getReleaseRepackageMeta(bound?.repackageStatus)} />
                  {bound && <p>{bound.smokeVerifiedAt ? "冒烟通过" : "等待验证"}{target === "windows" && (" · " + (bound.windowsSigningApplied || bound.windowsSigningStatus === "signed" ? "已签名" : selected.windowsSigning === false ? "已跳过签名" : "待签名"))}</p>}
                  {bound?.repackageError && <Typography.Text type="danger">{bound.repackageError}</Typography.Text>}
                  {bound?.finalSha256 && <details><summary>SHA-256</summary><code>{bound.finalSha256}</code></details>}
                </div>
                <Space wrap>
                  {outputId && <Button onClick={() => onInspect?.(outputId)}>查看日志</Button>}
                  {output?.status === "succeeded" && onDownload && <Button onClick={() => onDownload(output)}>下载</Button>}
                  {bound?.repackageStatus === "failed" && <Button disabled={busy || !permitted("repackage") || selected.releaseStatus !== "open"} onClick={() => void mutate(() => releaseAction(selected,"repackage",{targets:[target]}))}>重试此平台</Button>}
                </Space>
              </div>;
            })}
            {complete[1] && complete[2] && !["succeeded","running"].includes(selected.repackageStatus) && (
            <Button type="primary"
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
              {selected.repackageStatus === "failed" ? "重试未完成封包" : "开始正式封包"}
            </Button>
            )}
          </section>}
          {stage === 4 && !blockedStage && <section className="release-stage">
            <strong>{selected.productNotes?.releaseTitle || selected.version}</strong>
            <div className="release-copy">{selected.productNotes?.releaseNotesMarkdown || "尚未填写发布说明"}</div>
            <Space wrap><StatusTag meta={getReleaseDocsMeta(selected.docsStatus)} /><StatusTag meta={getReleaseArtifactsMeta(selected.artifactsStatus)} /><StatusTag meta={getReleaseRepackageMeta(selected.repackageStatus)} /></Space>
            {selected.boundBuilds?.map(item => <div key={item.target}>{formatTargetLabel(item.target)} · {item.displayFileName || item.repackagedBuildId || "待封包"} · {item.smokeVerifiedAt ? "已验证" : "等待验证"}</div>)}
            {!releaseReady && !published && <Typography.Text type="secondary">完成选包、说明确认和封包验证后才能发布。</Typography.Text>}
            {!published && selected.releaseStatus !== "canceled" && <>
              <Input.TextArea aria-label="终审意见" placeholder="终审意见" rows={2} value={comment} onChange={event => setComment(event.target.value)} />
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
                {selected.targetChannel === "stable" ? "Stable 管理员终审" : "确认发布"}
              </Button>
            </Popconfirm>
            </>}
            {published && <p>已发布 · {selected.publishedAt}</p>}
          </section>}
          {!editing && <footer className="delivery-footer">
            <Button disabled={stage === 0 || busy} onClick={() => setStage(stage - 1)}>上一步</Button>
            {!blockedStage && stage < 4 && (
              stage === 2 && pendingStage < 3
                ? pendingStage === 1 ? <Button disabled={busy} onClick={() => setStage(1)}>返回补齐发布包</Button>
                  : <Typography.Text type="secondary">产品与研发说明确认后可正式封包</Typography.Text>
                : stage === 3 && !releaseReady
                  ? <Typography.Text type="secondary">封包与冒烟验证通过后可审批</Typography.Text>
                  : <Button disabled={busy} onClick={() => setStage(stage + 1)}>
                    {stage === 1 && !complete[1] ? "先准备发布说明" : "下一步 · " + steps[stage + 1]}
                  </Button>
            )}
          </footer>}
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
