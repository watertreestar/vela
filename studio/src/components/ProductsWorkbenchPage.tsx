import { useEffect, useMemo, useState } from "react";
import { Button, Descriptions, Drawer, Empty, Form, Input, Popconfirm, Radio, Select, Space, Switch, Table, Tabs, Tag, Typography } from "antd";
import { CodeOutlined, PlusOutlined } from "@ant-design/icons";
import { createProduct, restoreProductManifestRevision, uploadArtifact } from "../lib/api";
import { can, errorText, toErrorValue, when } from "../lib/appPermissions";
import type { PageProps } from "../lib/appTypes";
import type { ErrorLike } from "../lib/i18n";
import { formatProfileLabel, formatTargetLabel } from "../lib/statusLabels";
import type { JSONObject, ManifestRevision, Product, TargetConfig } from "../types/vela";
import { AdvancedWorkloadEditor } from "./AdvancedWorkloadEditor";
import { componentSourceLabel, GuardedButton } from "./BuildCommon";
import { InlineNotice } from "./InlineNotice";
import { asJson, inspectJson, JsonCodeBlock, JsonEditor } from "./JsonEditor";
import { ManifestComponentSources } from "./ManifestComponentSources";
import { ManifestTargetAndDefaultsEditor } from "./ManifestTargetAndDefaultsEditor";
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
  useEffect(() => {
    setEditing(false);
    setSourceOpen(false);
  }, [product?.id]);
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
  const cancelEdit = async () => {
    if (dirty && !(await confirmDiscard("产品配置"))) return;
    setManifest(savedManifest);
    setEditing(false);
    setSourceOpen(false);
  };
  const commitEdit = async () => {
    if (await saveManifest()) {
      setEditing(false);
      setSourceOpen(false);
    }
  };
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

  const targets = parsedManifest?.targets?.length ? parsedManifest.targets : Object.keys(parsedManifest?.targetConfig || {});

  const basicsContent = !parsedManifest ? (
    <InlineNotice
      title="产品配置 JSON 语法待修正"
      detail={!syntax.valid && syntax.message ? syntax.message : "请点击右上角「查看 JSON 源码」修正 JSON 语法后继续结构化编辑。"}
    />
  ) : (
    <div className="vela-product-basics">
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
      <Form layout="vertical" disabled={!canWrite}>
        <div className="vela-form-grid">
          <Form.Item label="产品名称">
            <Input
              aria-label="产品名称"
              value={parsedManifest.name || ""}
              onChange={(event) => patchManifest((current) => ({ ...current, name: event.target.value }))}
            />
          </Form.Item>
          <Form.Item label="预设版本">
            <Select
              aria-label="预设版本"
              mode="tags"
              tokenSeparators={[","]}
              placeholder="输入版本号后回车"
              value={parsedManifest.versions || []}
              onChange={(versions: string[]) => patchManifest((current) => ({ ...current, versions }))}
            />
          </Form.Item>
          <Form.Item className="is-wide" label="产品描述">
            <Input
              aria-label="产品描述"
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
        <ManifestTargetAndDefaultsEditor
          targets={targets}
          parsedManifest={parsedManifest}
          disabled={!canWrite}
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
                <Button
                  onClick={() => {
                    if (!["basics", "components", "workloads"].includes(section)) setSection("basics");
                    setEditing(true);
                  }}
                >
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
            children: editing ? (
              basicsContent
            ) : product ? (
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
            children: !editing ? (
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
            ) : (
              <ManifestComponentSources manifestText={manifest} onChange={setManifest} disabled={!canWrite} />
            ),
          },
          {
            key: "workloads",
            label: `工作负载 (${parsedManifest?.workloads?.length || 0})`,
            children: !editing ? (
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
            ) : (
              <AdvancedWorkloadEditor manifestText={manifest} onChange={setManifest} disabled={!canWrite} />
            ),
          },
          {
            key: "overlays",
            disabled: editing,
            label: "覆盖配置",
            children: <Overlays product={product} overlay={overlay} auth={auth} />,
          },
          {
            key: "configFiles",
            disabled: editing,
            label: "配置文件",
            children: <ProductConfigFilesPanel product={product || null} canWrite={canWrite} />,
          },
          {
            key: "revisions",
            disabled: editing,
            label: `修订历史 (${revisions.length})`,
            children: revisionsContent,
          },
        ]}
      />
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
