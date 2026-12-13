import { useEffect, useMemo, useState } from "react";
import { Button, Descriptions, Drawer, Empty, Form, Input, Popconfirm, Radio, Select, Space, Steps, Switch, Table, Tabs, Tag, Typography } from "antd";
import { CodeOutlined, PlusOutlined } from "@ant-design/icons";
import { createProduct, restoreProductManifestRevision, uploadArtifact } from "../lib/api";
import { can, errorText, toErrorValue, when } from "../lib/appPermissions";
import type { PageProps } from "../lib/appTypes";
import type { ErrorLike } from "../lib/i18n";
import {
  getActiveTargets,
  toggleProductTarget,
  validateProductDraft,
  type ProductDraftIssue,
  type ProductEditStep,
} from "../lib/productDraftValidation";
import { formatProfileLabel, formatTargetLabel } from "../lib/statusLabels";
import type { JSONObject, ManifestRevision, Product, TargetConfig } from "../types/vela";
import { AdvancedWorkloadEditor } from "./AdvancedWorkloadEditor";
import { componentSourceLabel, GuardedButton } from "./BuildCommon";
import { InlineNotice } from "./InlineNotice";
import { asJson, inspectJson, JsonCodeBlock, JsonEditor } from "./JsonEditor";
import { ManifestComponentSources } from "./ManifestComponentSources";
import { ManifestRuntimeDefaultsEditor, ManifestTargetAndDefaultsEditor } from "./ManifestTargetAndDefaultsEditor";
import { Overlays } from "./OverlaysPanel";
import { ProductConfigFilesPanel } from "./ProductConfigFilesPanel";
import { PrimaryCell, TableCard } from "./TablePrimitives";
import { useDiscardDialog } from "./useDiscardDialog";

const { Text } = Typography;

export function validateManifest(data: JSONObject): JSONObject {
  const targets = data.targets;
  const targetConfig = data.targetConfig as Record<string, unknown> | undefined;
  if (!data.id || !Array.isArray(targets) || !targetConfig || typeof targetConfig !== "object") {
    throw new Error("Manifest 缺少 id、targets 或 targetConfig");
  }
  for (const target of targets) {
    if (typeof target !== "string" || !targetConfig[target]) {
      throw new Error(`Manifest 缺少 targetConfig.${String(target)}`);
    }
  }
  return data;
}

export function ProductsWorkbench({
  products,
  product,
  selectProduct,
  onProductCreated,
  manifest,
  setManifest,
  savedManifest,
  revisions,
  saveManifest,
  manifestDryRun,
  dryRun,
  busy,
  auth,
  overlay,
  changePage,
  initialSection = "basics",
}: Pick<
  PageProps,
  | "products"
  | "product"
  | "selectProduct"
  | "onProductCreated"
  | "manifest"
  | "setManifest"
  | "savedManifest"
  | "revisions"
  | "saveManifest"
  | "manifestDryRun"
  | "dryRun"
  | "busy"
  | "auth"
  | "overlay"
  | "changePage"
> & { initialSection?: "basics" | "overlays" }) {
  const [section, setSection] = useState<string>(initialSection);
  const [editing, setEditing] = useState(false);
  const [editStep, setEditStep] = useState<ProductEditStep>(0);
  const [activeTarget, setActiveTarget] = useState<string>("linux");
  const [stashedTargets, setStashedTargets] = useState<Record<string, TargetConfig>>({});
  const [sourceOpen, setSourceOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [createMode, setCreateMode] = useState<"blank" | "clone">("blank");
  const [creatingProduct, setCreatingProduct] = useState(false);
  const [createProductError, setCreateProductError] = useState("");
  const [createProductForm] = Form.useForm<{
    id: string;
    name: string;
    description?: string;
    cloneFromProductId?: string;
    targets: string[];
    profiles: string[];
    defaultVersion: string;
    linuxInstallDir?: string;
    windowsInstallDir?: string;
    candidateApprovalRequired: boolean;
  }>();
  const watchedCreateTargets = Form.useWatch("targets", createProductForm) || ["linux"];

  useEffect(() => {
    setEditing(false);
    setSourceOpen(false);
    setEditStep(0);
    setStashedTargets({});
  }, [product?.id]);

  useEffect(() => {
    setSection(initialSection);
  }, [initialSection]);

  const openCreateProductDrawer = () => {
    setCreateProductError("");
    setCreateMode("blank");
    createProductForm.resetFields();
    createProductForm.setFieldsValue({
      id: "",
      name: "",
      description: "",
      cloneFromProductId: product?.id || products[0]?.id,
      targets: ["linux"],
      profiles: ["qa", "prod"],
      defaultVersion: "1.0.0",
      linuxInstallDir: "",
      windowsInstallDir: "",
      candidateApprovalRequired: false,
    });
    setCreateOpen(true);
  };

  const submitCreateProduct = async () => {
    try {
      const values = await createProductForm.validateFields();
      setCreatingProduct(true);
      setCreateProductError("");
      const installDirs: Record<string, string> = {};
      if (values.linuxInstallDir?.trim()) installDirs.linux = values.linuxInstallDir.trim();
      if (values.windowsInstallDir?.trim()) installDirs.windows = values.windowsInstallDir.trim();
      const created = await createProduct(
        createMode === "clone"
          ? {
              id: values.id.trim(),
              name: values.name.trim(),
              description: values.description?.trim() || undefined,
              cloneFromProductId: values.cloneFromProductId,
              candidateApprovalRequired: values.candidateApprovalRequired,
            }
          : {
              id: values.id.trim(),
              name: values.name.trim(),
              description: values.description?.trim() || undefined,
              targets: values.targets,
              profiles: values.profiles,
              versions: [values.defaultVersion?.trim() || "1.0.0"],
              installDirs,
              candidateApprovalRequired: values.candidateApprovalRequired,
            },
      );
      setCreateOpen(false);
      await onProductCreated(created);
      setSection("basics");
    } catch (cause) {
      if (cause && typeof cause === "object" && "errorFields" in cause) return;
      setCreateProductError(errorText(toErrorValue(cause) as ErrorLike));
    } finally {
      setCreatingProduct(false);
    }
  };

  const dirty = manifest !== savedManifest;
  const { confirmDiscard, discardHolder } = useDiscardDialog();

  const syntax = useMemo(() => inspectJson(manifest), [manifest]);
  const parsedManifest = useMemo<Product | null>(() => {
    if (!syntax.valid) return null;
    try {
      const value = JSON.parse(manifest) as unknown;
      return value && typeof value === "object" && !Array.isArray(value) ? (value as Product) : null;
    } catch {
      return null;
    }
  }, [manifest, syntax.valid]);
  const canWrite = can(auth, "manifest.write");
  const dryRunErrors = Array.isArray(dryRun?.errors) ? dryRun.errors : [];

  const targets = useMemo(() => getActiveTargets(parsedManifest), [parsedManifest]);
  const draftIssues = useMemo(() => validateProductDraft(parsedManifest), [parsedManifest]);

  useEffect(() => {
    if (targets.length > 0 && !targets.includes(activeTarget)) {
      setActiveTarget(targets[0]);
    }
  }, [targets, activeTarget]);

  const enterEditMode = () => {
    const initialStep: ProductEditStep = section === "components" ? 2 : section === "workloads" ? 3 : 0;
    if (!["basics", "components", "workloads"].includes(section)) setSection("basics");
    setEditStep(initialStep);
    setStashedTargets({});
    setActiveTarget(targets[0] || "linux");
    setEditing(true);
  };

  const cancelEdit = async () => {
    if (dirty && !(await confirmDiscard("产品配置"))) return;
    setManifest(savedManifest);
    setEditing(false);
    setSourceOpen(false);
    setStashedTargets({});
  };

  const jumpToIssue = (issue: ProductDraftIssue) => {
    setEditStep(issue.step);
    if (issue.target) setActiveTarget(issue.target);
  };

  const commitEdit = async () => {
    if (draftIssues.length > 0) {
      setSourceOpen(false);
      jumpToIssue(draftIssues[0]);
      return;
    }
    if (await saveManifest()) {
      setEditing(false);
      setSourceOpen(false);
      setStashedTargets({});
    }
  };

  const patchManifest = (updater: (current: Product) => Product) => {
    if (!parsedManifest || !canWrite) return;
    setManifest(asJson(updater(parsedManifest) as unknown as JSONObject));
  };

  const patchTarget = (target: string, patch: Partial<TargetConfig>) => {
    patchManifest((current) => ({
      ...current,
      targetConfig: {
        ...(current.targetConfig || {}),
        [target]: {
          ...((current.targetConfig || {})[target] || {}),
          ...patch,
        },
      },
    }));
  };

  const handleToggleTarget = (target: string, enabled: boolean) => {
    if (!parsedManifest || !canWrite) return;
    const result = toggleProductTarget(parsedManifest, target, enabled, stashedTargets, activeTarget);
    if (!result.changed) return;
    setStashedTargets(result.nextStashed);
    if (result.nextActiveTarget) setActiveTarget(result.nextActiveTarget);
    setManifest(asJson(result.nextManifest as unknown as JSONObject));
  };

  const stepHasIssue = (step: ProductEditStep): boolean => draftIssues.some((issue) => issue.step === step);

  const editStepItems = [
    {
      title: "基础信息",
      status: stepHasIssue(0) ? ("error" as const) : undefined,
    },
    {
      title: "平台与打包",
      status: stepHasIssue(1) ? ("error" as const) : undefined,
    },
    {
      title: `组件来源 (${parsedManifest?.components?.length || 0})`,
      status: stepHasIssue(2) ? ("error" as const) : undefined,
    },
    {
      title: `工作负载 (${parsedManifest?.workloads?.length || 0})`,
    },
  ];

  const profileOptions = useMemo(() => {
    const preset = ["qa", "prod", "staging"];
    const existing = (parsedManifest?.profiles || []).filter((item) => item && !preset.includes(item));
    return [...preset, ...existing].map((value) => ({ value, label: formatProfileLabel(value, true) }));
  }, [parsedManifest?.profiles]);

  const guidedEditorContent = !parsedManifest ? (
    <InlineNotice
      title="产品配置 JSON 语法待修正"
      detail={!syntax.valid && syntax.message ? syntax.message : "请点击右上角「查看 JSON 源码」修正 JSON 语法后继续结构化编辑。"}
    />
  ) : (
    <div className="vela-product-editor">
      <Steps
        size="small"
        responsive={false}
        current={editStep}
        items={editStepItems}
        onChange={(next) => setEditStep(next as ProductEditStep)}
      />

      <Text type="secondary">
        按步骤核对产品定义，可点击上方步骤自由切换；「覆盖配置」「配置文件」与「修订历史」在保存或取消编辑后继续管理。
      </Text>

      {dryRun &&
        (dryRun.valid ? (
          <div className="vela-source-guidance" role="status">
            <Tag color="success">配置预检通过</Tag>
            <Text type="secondary">当前产品配置可以解析为不可变构建快照。</Text>
            {dryRun.buildLock && <code>{dryRun.buildLock.buildId || "预览快照"}</code>}
          </div>
        ) : (
          <InlineNotice
            inline
            tone="warning"
            title={`配置预检未通过${dryRunErrors.length ? `（${dryRunErrors.length} 项）` : ""}`}
            detail={
              dryRunErrors.length ? (
                <ul className="vela-validation-list">
                  {dryRunErrors.map((item, index) => (
                    <li key={`${item}-${index}`}>{item}</li>
                  ))}
                </ul>
              ) : (
                "服务端未返回具体错误；请检查产品配置结构和所选目标平台。"
              )
            }
          />
        ))}

      {draftIssues.length > 0 && (
        <InlineNotice
          inline
          tone="warning"
          title={`保存前还有 ${draftIssues.length} 项必填或冲突待处理`}
          detail={
            <ul className="vela-product-issue-list">
              {draftIssues.map((issue) => (
                <li key={issue.id}>
                  <span>{issue.message}</span>
                  <Button type="link" size="small" onClick={() => jumpToIssue(issue)}>
                    去处理
                  </Button>
                </li>
              ))}
            </ul>
          }
        />
      )}

      {editStep === 0 && (
        <div className="vela-product-basics">
          <div className="vela-product-step-intro">
            <Text strong>步骤 1 · 基础信息</Text>
            <Text type="secondary">填写产品展示名称、可用交付环境与预设版本，带 * 为必填项。</Text>
          </div>
          <Form layout="vertical" disabled={!canWrite}>
            <div className="vela-form-grid">
              <Form.Item
                label="产品名称"
                required
                validateStatus={!parsedManifest.name?.trim() ? "warning" : undefined}
                extra="展示在构建记录、发布单与默认安装信息中。"
              >
                <Input
                  aria-label="产品名称"
                  placeholder="例如 智能定位平台"
                  value={parsedManifest.name || ""}
                  onChange={(event) => patchManifest((current) => ({ ...current, name: event.target.value }))}
                />
              </Form.Item>
              <Form.Item
                label="可用环境"
                required
                validateStatus={!(parsedManifest.profiles || []).filter((v) => v.trim()).length ? "warning" : undefined}
                extra="发起构建与维护环境级覆盖配置时可选择的环境列表。"
              >
                <Select
                  aria-label="可用环境"
                  mode="tags"
                  tokenSeparators={[","]}
                  placeholder="选择或输入环境标识后回车"
                  value={parsedManifest.profiles || []}
                  options={profileOptions}
                  onChange={(profiles: string[]) =>
                    patchManifest((current) => ({
                      ...current,
                      profiles: profiles.map((item) => item.trim()).filter(Boolean),
                    }))
                  }
                />
              </Form.Item>
              <Form.Item
                className="is-wide"
                label="预设版本"
                required
                validateStatus={!(parsedManifest.versions || []).filter((v) => v.trim()).length ? "warning" : undefined}
                extra="发起构建时的默认候选版本选项，例如 1.0.0、2.0.0。"
              >
                <Select
                  aria-label="预设版本"
                  mode="tags"
                  tokenSeparators={[","]}
                  placeholder="输入版本号后回车，例如 1.0.0"
                  value={parsedManifest.versions || []}
                  onChange={(versions: string[]) =>
                    patchManifest((current) => ({
                      ...current,
                      versions: versions.map((item) => item.trim()).filter(Boolean),
                    }))
                  }
                />
              </Form.Item>
              <Form.Item className="is-wide" label="产品描述（可选）">
                <Input
                  aria-label="产品描述"
                  placeholder="简要说明产品用途与交付范围"
                  value={parsedManifest.description || ""}
                  onChange={(event) => patchManifest((current) => ({ ...current, description: event.target.value }))}
                />
              </Form.Item>
            </div>
            <div className="vela-switch-row">
              <div>
                <strong>候选构建需要审批</strong>
                <Text type="secondary">关闭时，候选构建创建并锁定输入后直接排队，仅影响新构建。</Text>
              </div>
              <Switch
                aria-label="候选构建需要审批"
                disabled={!canWrite}
                checked={Boolean(parsedManifest.candidateApprovalRequired)}
                onChange={(checked) => patchManifest((current) => ({ ...current, candidateApprovalRequired: checked }))}
              />
            </div>
          </Form>
        </div>
      )}

      {editStep === 1 && (
        <div className="vela-product-basics">
          <div className="vela-product-step-intro">
            <Text strong>步骤 2 · 平台与打包</Text>
            <Text type="secondary">先勾选需要交付的平台，再逐个核对对应平台的安装目录与安装包命名。</Text>
          </div>
          <Form layout="vertical" disabled={!canWrite}>
            <ManifestTargetAndDefaultsEditor
              targets={targets}
              parsedManifest={parsedManifest}
              disabled={!canWrite}
              activeTarget={activeTarget}
              onActiveTargetChange={setActiveTarget}
              onToggleTarget={handleToggleTarget}
              stashedTargets={stashedTargets}
              showRuntimeDefaults={false}
              onPatchManifest={patchManifest}
              onPatchTarget={patchTarget}
              onUploadIcon={(file) =>
                uploadArtifact(file, {
                  metadata: {
                    productId: parsedManifest.id || "",
                    purpose: "windows-installer-icon",
                  },
                })
              }
            />
          </Form>
        </div>
      )}

      {editStep === 2 && (
        <div className="vela-product-basics">
          <div className="vela-product-step-intro">
            <Text strong>步骤 3 · 组件来源</Text>
            <Text type="secondary">至少配置 1 个组件（镜像、数据库包、二进制或授权文件）；单平台组件请在「配置」抽屉中指定适用平台。</Text>
          </div>
          <ManifestComponentSources manifestText={manifest} onChange={setManifest} disabled={!canWrite} />
        </div>
      )}

      {editStep === 3 && (
        <div className="vela-product-basics">
          <div className="vela-product-step-intro">
            <Text strong>步骤 4 · 工作负载与默认配置（可选）</Text>
            <Text type="secondary">按需编排 Docker / systemd 服务及默认运行时变量；无需服务编排可直接保存。</Text>
          </div>
          <AdvancedWorkloadEditor manifestText={manifest} onChange={setManifest} disabled={!canWrite} />
          <Form layout="vertical" disabled={!canWrite}>
            <ManifestRuntimeDefaultsEditor
              parsedManifest={parsedManifest}
              disabled={!canWrite}
              onPatchManifest={patchManifest}
            />
          </Form>
        </div>
      )}

      <div className="vela-step-tools">
        <Space wrap>
          <Button
            disabled={editStep === 0}
            onClick={() => setEditStep((current) => Math.max(0, current - 1) as ProductEditStep)}
          >
            上一步
          </Button>
        </Space>
        <Space wrap>
          {editStep < 3 ? (
            <Button
              type="primary"
              onClick={() => setEditStep((current) => Math.min(3, current + 1) as ProductEditStep)}
            >
              下一步
            </Button>
          ) : (
            <>
              <Button disabled={!syntax.valid} loading={busy === "dryrun"} onClick={() => void manifestDryRun()}>
                配置预检
              </Button>
              <Button type="primary" disabled={!syntax.valid} loading={busy === "manifest"} onClick={() => void commitEdit()}>
                保存产品配置
              </Button>
            </>
          )}
        </Space>
      </div>
    </div>
  );

  const revisionsContent = (
    <TableCard>
      <Table<ManifestRevision>
        size="small"
        rowKey={(rev) => rev.id || rev.revisionId || String(rev.revision || "")}
        dataSource={revisions}
        pagination={{ pageSize: 10, hideOnSinglePage: true }}
        locale={{ emptyText: "还没有历史修订" }}
        columns={[
          {
            title: "修订版本",
            render: (_, rev) => (
              <PrimaryCell
                title={String(rev.id || rev.revision || "—")}
                subtitle={rev.actorId ? `操作者：${rev.actorId}` : "操作者未记录"}
                monoSubtitle
              />
            ),
          },
          {
            title: "创建时间",
            dataIndex: "createdAt",
            align: "right",
            width: 170,
            render: (value?: string) => <span className="vela-num-cell">{when(value)}</span>,
          },
          {
            title: "操作",
            key: "actions",
            align: "right",
            width: 136,
            render: (_, rev) => (
              <span className="vela-table-actions">
                <Popconfirm
                  title="确认恢复此历史版本？"
                  description="恢复会创建新的当前修订，不会改写既有构建快照。"
                  onConfirm={() => {
                    if (!product) return;
                    void restoreProductManifestRevision(product.id, rev.id || rev.revisionId || "").then(() => selectProduct(product));
                  }}
                >
                  <Button type="text" size="small" disabled={!canWrite}>
                    恢复为新版本
                  </Button>
                </Popconfirm>
              </span>
            ),
          },
        ]}
      />
    </TableCard>
  );

  return (
    <div className="vela-product-workbench">
      {discardHolder}
      <div className="product-actions">
        <Select
          showSearch
          optionFilterProp="label"
          aria-label="选择产品配置"
          value={product?.id}
          options={products.map((item) => ({ value: item.id, label: `${item.name || item.id} (${item.id})` }))}
          onChange={(id) => void selectProduct(products.find((item) => item.id === id))}
        />
        {dirty && <Tag color="warning">未保存</Tag>}
        <Space wrap size={6}>
          {editing ? (
            <>
              <Button disabled={busy === "manifest"} onClick={cancelEdit}>
                取消编辑
              </Button>
              <Button icon={<CodeOutlined />} onClick={() => setSourceOpen(true)}>
                查看 JSON 源码
              </Button>
              <Button disabled={!syntax.valid} loading={busy === "dryrun"} onClick={() => void manifestDryRun()}>
                配置预检
              </Button>
              <Button type="primary" disabled={!syntax.valid} loading={busy === "manifest"} onClick={() => void commitEdit()}>
                保存产品配置
              </Button>
            </>
          ) : (
            <>
              {product && (
                <Button type="text" onClick={() => setSourceOpen(true)}>
                  查看完整配置
                </Button>
              )}
              {canWrite && (
                <Button icon={<PlusOutlined aria-hidden="true" />} onClick={openCreateProductDrawer}>
                  新建产品
                </Button>
              )}
              {canWrite && product && (
                <Button onClick={enterEditMode}>
                  编辑产品
                </Button>
              )}
              {product && can(auth, "build.create") && (
                <Button type="primary" onClick={() => changePage("create")}>
                  发起构建
                </Button>
              )}
            </>
          )}
        </Space>
      </div>
      {editing ? (
        guidedEditorContent
      ) : (
        <Tabs
          destroyOnHidden
          activeKey={section}
          onChange={async (key) => {
            if (key === "overlays" && !(await changePage("overlays"))) return;
            if (initialSection === "overlays" && key !== "overlays" && !(await changePage("products"))) return;
            setSection(key);
          }}
          items={[
            {
              key: "basics",
              label: "基础与目标平台",
              children: product ? (
                <div className="product-summary">
                  <Descriptions size="small" column={{ xs: 1, sm: 2, lg: 3 }}>
                    <Descriptions.Item label="产品标识">{product.id}</Descriptions.Item>
                    <Descriptions.Item label="预设版本">{product.versions?.join("、") || "—"}</Descriptions.Item>
                    <Descriptions.Item label="候选审批">{product.candidateApprovalRequired ? "需要审批" : "自动排队"}</Descriptions.Item>
                    <Descriptions.Item label="可用环境">{product.profiles?.join("、") || "—"}</Descriptions.Item>
                    <Descriptions.Item label="产品描述">{product.description || "—"}</Descriptions.Item>
                  </Descriptions>
                  <Table
                    size="small"
                    pagination={false}
                    rowKey={(target) => target}
                    dataSource={product.targets || []}
                    columns={[
                      { title: "平台", render: (_, target) => formatTargetLabel(target) },
                      { title: "安装目录", render: (_, target) => product.targetConfig?.[target]?.installDir || "—" },
                      {
                        title: "打包方式",
                        render: (_, target) =>
                          String(
                            product.targetConfig?.[target]?.config?.installer ||
                              product.targetConfig?.[target]?.config?.runtime ||
                              (target === "windows" ? "inno" : "—"),
                          ),
                      },
                      { title: "包名", render: (_, target) => product.targetConfig?.[target]?.packageName || "—" },
                    ]}
                  />
                </div>
              ) : (
                <Empty description="暂无产品" />
              ),
            },
            {
              key: "components",
              label: `组件来源 (${parsedManifest?.components?.length || 0})`,
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={product?.components || []}
                  pagination={false}
                  columns={[
                    { title: "组件", dataIndex: "id" },
                    { title: "类型", dataIndex: "type" },
                    { title: "来源", render: (_, item) => componentSourceLabel(item.source) },
                    { title: "要求", render: (_, item) => (item.required ? "必需" : "可选") },
                    { title: "目标路径", render: (_, item) => item.targetPath || "默认" },
                  ]}
                />
              ),
            },
            {
              key: "workloads",
              label: `工作负载 (${parsedManifest?.workloads?.length || 0})`,
              children: (
                <Table
                  size="small"
                  rowKey="id"
                  dataSource={product?.workloads || []}
                  pagination={false}
                  columns={[
                    { title: "工作负载", dataIndex: "id" },
                    { title: "运行方式", dataIndex: "runtime" },
                    { title: "组件", dataIndex: "component" },
                    { title: "模块", dataIndex: "module" },
                  ]}
                />
              ),
            },
            {
              key: "overlays",
              label: "覆盖配置",
              children: <Overlays product={product} overlay={overlay} auth={auth} />,
            },
            {
              key: "configFiles",
              label: "配置文件",
              children: <ProductConfigFilesPanel product={product || null} canWrite={canWrite} />,
            },
            {
              key: "revisions",
              label: `修订历史 (${revisions.length})`,
              children: revisionsContent,
            },
          ]}
        />
      )}
      <Drawer
        title="产品配置源码（JSON）"
        open={sourceOpen}
        onClose={() => setSourceOpen(false)}
        width={720}
        extra={
          editing && (
            <Space size="small">
              <Button size="small" disabled={!syntax.valid} loading={busy === "dryrun"} onClick={() => void manifestDryRun()}>
                配置预检
              </Button>
              <GuardedButton
                auth={auth}
                permission="manifest.write"
                size="small"
                type="primary"
                disabled={!syntax.valid}
                loading={busy === "manifest"}
                onClick={() => void commitEdit()}
              >
                保存产品配置
              </GuardedButton>
            </Space>
          )
        }
      >
        {editing ? (
          <JsonEditor label="产品配置 JSON" rows={26} value={manifest} onChange={setManifest} />
        ) : (
          <JsonCodeBlock value={product} label="已保存的产品配置" />
        )}
      </Drawer>
      <Drawer
        title="新建产品定义"
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        width={560}
        destroyOnHidden
        footer={
          <Space>
            <Button type="primary" loading={creatingProduct} onClick={() => void submitCreateProduct()}>
              创建产品
            </Button>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
          </Space>
        }
      >
        <Space direction="vertical" size={12} style={{ width: "100%" }}>
          {createProductError && (
            <InlineNotice title="创建产品失败" detail={createProductError} onClose={() => setCreateProductError("")} />
          )}
          <Form form={createProductForm} layout="vertical" disabled={creatingProduct}>
            <Form.Item label="创建方式">
              <Radio.Group
                aria-label="创建产品方式"
                optionType="button"
                buttonStyle="solid"
                value={createMode}
                onChange={(event) => setCreateMode(event.target.value as "blank" | "clone")}
                options={[
                  { value: "blank", label: "空白配置" },
                  { value: "clone", label: "克隆已有产品", disabled: products.length === 0 },
                ]}
              />
            </Form.Item>
            {createMode === "clone" && (
              <Form.Item name="cloneFromProductId" label="源产品" rules={[{ required: true, message: "请选择源产品" }]}>
                <Select
                  aria-label="克隆源产品"
                  options={products.map((item) => ({ value: item.id, label: `${item.name || item.id} (${item.id})` }))}
                />
              </Form.Item>
            )}
            <div className="vela-form-grid">
              <Form.Item
                name="id"
                label="产品标识（ID）"
                rules={[
                  { required: true, message: "请输入产品标识" },
                  { pattern: /^[a-z0-9][a-z0-9._-]{1,63}$/, message: "仅支持 2~64 位小写字母、数字、点、下划线或短横线" },
                ]}
              >
                <Input aria-label="新产品标识" placeholder="例如 edge-gateway" />
              </Form.Item>
              <Form.Item name="name" label="产品名称" rules={[{ required: true, whitespace: true, message: "请输入产品名称" }]}>
                <Input aria-label="新产品名称" placeholder="例如 边缘网关平台" />
              </Form.Item>
              <Form.Item className="is-wide" name="description" label="产品描述（可选）">
                <Input aria-label="新产品描述" placeholder="简要说明产品用途" />
              </Form.Item>
            </div>
            {createMode === "blank" && (
              <div className="vela-form-grid">
                <Form.Item name="targets" label="目标平台" rules={[{ required: true, type: "array", min: 1, message: "至少选择一个目标平台" }]}>
                  <Select
                    aria-label="新产品目标平台"
                    mode="multiple"
                    options={["linux", "windows"].map((value) => ({ value, label: formatTargetLabel(value) }))}
                  />
                </Form.Item>
                <Form.Item name="profiles" label="目标环境" rules={[{ required: true, type: "array", min: 1, message: "至少保留一个目标环境" }]}>
                  <Select
                    aria-label="新产品目标环境"
                    mode="tags"
                    options={["qa", "prod", "staging"].map((value) => ({ value, label: formatProfileLabel(value, true) }))}
                  />
                </Form.Item>
                <Form.Item name="defaultVersion" label="初始版本" rules={[{ required: true, whitespace: true, message: "请输入初始版本" }]}>
                  <Input aria-label="新产品初始版本" placeholder="1.0.0" />
                </Form.Item>
                {watchedCreateTargets.includes("linux") && (
                  <Form.Item name="linuxInstallDir" label="Linux 默认安装目录（可选）">
                    <Input aria-label="Linux 默认安装目录" placeholder="留空默认 /opt/<产品标识>" />
                  </Form.Item>
                )}
                {watchedCreateTargets.includes("windows") && (
                  <Form.Item name="windowsInstallDir" label="Windows 默认安装目录（可选）">
                    <Input aria-label="Windows 默认安装目录" placeholder="留空默认 C:\Program Files\<产品标识>" />
                  </Form.Item>
                )}
              </div>
            )}
            <Form.Item name="candidateApprovalRequired" label="候选构建需要审批" valuePropName="checked">
              <Switch aria-label="新产品候选构建需要审批" />
            </Form.Item>
          </Form>
        </Space>
      </Drawer>
    </div>
  );
}
