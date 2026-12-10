import { useMemo, useRef, useState } from "react";
import { AutoComplete, Button, Collapse, Drawer, Empty, Form, Input, Popconfirm, Select, Space, Switch, Table, Typography } from "antd";
import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, SubtleChip, TableCard } from "./TablePrimitives";
import type { ComponentSource, Product, ProductComponent } from "../types/vela";
import { formatTargetLabel } from "../lib/statusLabels";
import { GitLabContainerImageSourceEditor } from "./GitLabContainerImageSourceEditor";
import { GitLabJobArtifactSourceEditor } from "./GitLabJobArtifactSourceEditor";
import { GitLabPackageSourceEditor } from "./GitLabPackageSourceEditor";
import { OCIImageSourceEditor } from "./OCIImageSourceEditor";
import "./advanced-workload-editor.css";

const { Text } = Typography;

const componentTypes = [
  { value: "docker-image", label: "docker-image（容器镜像）" },
  { value: "database", label: "database（数据库引擎/升级包）" },
  { value: "binary", label: "binary（可执行程序）" },
  { value: "archive", label: "archive（压缩归档包）" },
  { value: "config", label: "config（配置文件包）" },
  { value: "license", label: "license（授权许可）" },
  { value: "artifact", label: "artifact（通用制品）" },
];

const componentIdPattern = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

const sourceKinds = [
  { value: "oci-image", label: "OCI 镜像" },
  { value: "component-version", label: "组件目录版本" },
  { value: "managed", label: "平台托管来源" },
  { value: "artifact-repository", label: "制品仓库" },
  { value: "gitlab-package", label: "GitLab Package（历史来源）" },
  { value: "gitlab-job-artifact", label: "GitLab Job Artifact（历史来源）" },
  { value: "gitlab-container-image", label: "GitLab Image（历史来源）" },
  { value: "manual-upload", label: "上传文件" },
  { value: "fixed-url", label: "固定链接" },
  { value: "previous-build", label: "历史构建" },
];

const sourceKindLabel = (kind?: string): string =>
  sourceKinds.find((item) => item.value === kind)?.label || kind || "未配置";

function summarizeSource(source?: ComponentSource): string {
  if (!source?.kind) return "未配置来源";
  if (source.sourceRef) return source.sourceRef;
  if (source.url) return source.url;
  if (source.imageRepository) return `${source.imageRepository}${source.tag ? `:${source.tag}` : ""}`;
  if (source.repository || source.path) return [source.repository, source.path].filter(Boolean).join(" / ");
  if (source.uploadId || source.uri) return source.uploadId || source.uri || "手动上传";
  if (source.accept?.length) return `允许 ${source.accept.join(", ")}`;
  if (source.project) return `${source.project}${source.packageName ? ` / ${source.packageName}` : ""}`;
  return sourceKindLabel(source.kind);
}

function isObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isStringList(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item: unknown) => typeof item === "string");
}

function parseManifest(text: string): { manifest: Product | null; error: string } {
  try {
    const value: unknown = JSON.parse(text);
    if (!isObject(value)) return { manifest: null, error: "产品配置必须是 JSON 对象。" };
    if (value.targets !== undefined && !isStringList(value.targets)) {
      return { manifest: null, error: "产品配置中的目标平台必须是平台名称数组。" };
    }
    if (value.components !== undefined && (!Array.isArray(value.components) || !value.components.every((component: unknown) =>
      isObject(component) && typeof component.id === "string" && component.id.trim() !== "" &&
      (component.version === undefined || typeof component.version === "string") &&
      (component.targets === undefined || isStringList(component.targets)) &&
      (component.source === undefined || (isObject(component.source) &&
        (component.source.kind === undefined || typeof component.source.kind === "string"))),
    ))) {
      return { manifest: null, error: "产品配置中的组件列表必须包含组件 ID、有效来源配置和目标平台数组。" };
    }
    return { manifest: value as unknown as Product, error: "" };
  } catch {
    return { manifest: null, error: "请输入有效的产品配置 JSON，再编辑组件来源。" };
  }
}

function SourceJSONEditor({ source, disabled, onChange }: {
  source: ComponentSource;
  disabled: boolean;
  onChange: (source: ComponentSource) => void;
}) {
  const [draft, setDraft] = useState(() => JSON.stringify(source, null, 2));
  const [error, setError] = useState("");
  function apply() {
    if (disabled) return;
    try {
      const value: unknown = JSON.parse(draft);
      if (!isObject(value)) {
        setError("来源必须是 JSON 对象。");
      } else if (value.kind !== source.kind) {
        setError("请通过来源类型选择器切换 kind，避免保留不兼容字段。");
      } else {
        setError("");
        onChange(value as ComponentSource);
      }
    } catch {
      setError("请输入有效来源 JSON；修正后失焦即可应用。");
    }
  }
  return (
    <Form.Item label="来源 JSON" validateStatus={error ? "error" : undefined} help={error || "失焦后应用，仅更新当前组件的 source。"}>
      <Input.TextArea
        aria-label="组件来源 JSON"
        value={draft}
        disabled={disabled}
        autoSize={{ minRows: 4, maxRows: 12 }}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={apply}
      />
    </Form.Item>
  );
}

function StructuredCommonSourceFields({ source, onChange }: {
  source: ComponentSource;
  onChange: (next: ComponentSource) => void;
}) {
  const kind = source.kind;
  const patch = (next: Partial<ComponentSource>) => onChange({ ...source, ...next });

  if (kind === "managed") {
    return (
      <Form.Item label="托管来源引用 (sourceRef)">
        <Input
          aria-label="托管来源引用"
          placeholder="例如 lsap.location-engine"
          value={source.sourceRef || ""}
          onChange={(event) => patch({ sourceRef: event.target.value })}
        />
      </Form.Item>
    );
  }
  if (kind === "fixed-url") {
    return (
      <Form.Item label="固定下载地址 (URL)">
        <Input
          aria-label="固定下载地址"
          placeholder="https://downloads.example.com/component.tar.gz"
          value={source.url || ""}
          onChange={(event) => patch({ url: event.target.value })}
        />
      </Form.Item>
    );
  }
  if (kind === "manual-upload") {
    return (
      <div className="advanced-workload-grid">
        <Form.Item label="允许扩展名">
          <Select
            aria-label="允许扩展名"
            mode="tags"
            allowClear
            placeholder="例如 .lic, .zip, .tar.gz"
            value={source.accept || []}
            onChange={(accept: string[]) => patch({ accept })}
          />
        </Form.Item>
        <Form.Item label="默认上传 ID（可选）">
          <Input
            aria-label="默认上传 ID"
            placeholder="构建时未指定则沿用此 uploadId"
            value={source.uploadId || ""}
            onChange={(event) => patch({ uploadId: event.target.value })}
          />
        </Form.Item>
      </div>
    );
  }
  if (kind === "artifact-repository") {
    return (
      <div className="advanced-workload-grid">
        <Form.Item label="仓库名称">
          <Input
            aria-label="制品仓库名称"
            placeholder="例如 release-artifacts"
            value={source.repository || ""}
            onChange={(event) => patch({ repository: event.target.value })}
          />
        </Form.Item>
        <Form.Item label="对象路径">
          <Input
            aria-label="制品对象路径"
            placeholder="例如 lsap/{{version}}/component.tar.gz"
            value={source.path || ""}
            onChange={(event) => patch({ path: event.target.value })}
          />
        </Form.Item>
      </div>
    );
  }
  if (kind === "component-version") {
    return (
      <div className="advanced-workload-grid">
        <Form.Item label="目录组件引用">
          <Input
            aria-label="目录组件引用"
            placeholder="例如 lsap.location-engine"
            value={source.sourceRef || ""}
            onChange={(event) => patch({ sourceRef: event.target.value })}
          />
        </Form.Item>
        <Form.Item label="目标平台（可选）">
          <Input
            aria-label="目录目标平台"
            placeholder="例如 linux/amd64"
            value={source.platform || ""}
            onChange={(event) => patch({ platform: event.target.value })}
          />
        </Form.Item>
      </div>
    );
  }
  if (kind === "previous-build") {
    return (
      <Form.Item label="来源 URI / 基线标识">
        <Input
          aria-label="基线来源 URI"
          placeholder="留空则在构建时选择历史构建"
          value={source.uri || ""}
          onChange={(event) => patch({ uri: event.target.value })}
        />
      </Form.Item>
    );
  }
  return null;
}

export interface ManifestComponentSourcesProps {
  manifestText: string;
  onChange: (text: string) => void;
  disabled: boolean;
}

export function ManifestComponentSources({ manifestText, onChange, disabled }: ManifestComponentSourcesProps) {
  const parsed = useMemo(() => parseManifest(manifestText), [manifestText]);
  const [selectedId, setSelectedId] = useState("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [newId, setNewId] = useState("");
  const [newType, setNewType] = useState("archive");
  const [newRequired, setNewRequired] = useState(true);
  const [newSourceKind, setNewSourceKind] = useState("manual-upload");
  const [newTargetPath, setNewTargetPath] = useState("");
  const [newExtract, setNewExtract] = useState(false);
  const [createError, setCreateError] = useState("");
  const components = parsed.manifest?.components || [];
  const workloads = parsed.manifest?.workloads || [];
  const selectedIndex = components.findIndex((component) => component.id === selectedId);
  const component = selectedIndex >= 0 ? components[selectedIndex] : undefined;
  const latest = useRef({ manifest: parsed.manifest, component, selectedIndex, disabled, onChange });
  latest.current = { manifest: parsed.manifest, component, selectedIndex, disabled, onChange };

  function patchComponent(
    patch: Partial<Pick<ProductComponent, "source" | "targets" | "type" | "version" | "required" | "targetPath" | "extract">>,
  ) {
    const current = latest.current;
    if (
      current.disabled ||
      !current.manifest ||
      !component ||
      !current.component ||
      current.component.id !== component.id ||
      current.selectedIndex !== selectedIndex
    ) {
      return;
    }
    if (patch.source && current.component.source?.kind !== component.source?.kind) return;
    const nextComponents = [...(current.manifest.components || [])];
    const merged: ProductComponent = { ...current.component, ...patch };
    if (merged.targetPath !== undefined && merged.targetPath.trim() === "") delete merged.targetPath;
    if (merged.version !== undefined && merged.version.trim() === "") delete merged.version;
    if (!merged.extract) delete merged.extract;
    if (merged.source?.kind === "oci-image" || merged.source?.kind === "gitlab-container-image") {
      delete merged.extract;
    }
    nextComponents[selectedIndex] = merged;
    current.onChange(JSON.stringify({ ...current.manifest, components: nextComponents }, null, 2));
  }

  function removeComponent(id: string) {
    const current = latest.current;
    if (current.disabled || !current.manifest) return;
    const nextComponents = (current.manifest.components || []).filter((item) => item.id !== id);
    current.onChange(JSON.stringify({ ...current.manifest, components: nextComponents }, null, 2));
    if (selectedId === id) {
      setDrawerOpen(false);
      setSelectedId("");
    }
  }

  function openCreateDrawer() {
    setNewId("");
    setNewType("database");
    setNewRequired(true);
    setNewSourceKind("manual-upload");
    setNewTargetPath("");
    setNewExtract(false);
    setCreateError("");
    setCreateOpen(true);
  }

  function submitCreateComponent() {
    const current = latest.current;
    if (current.disabled || !current.manifest) return;
    const trimmedId = newId.trim();
    if (!componentIdPattern.test(trimmedId)) {
      setCreateError("组件 ID 仅支持字母/数字开头，包含字母、数字、点、下划线或连字符（1-64 字符）。");
      return;
    }
    if ((current.manifest.components || []).some((item) => item.id === trimmedId)) {
      setCreateError(`组件 ID「${trimmedId}」已存在，请更换其他标识。`);
      return;
    }
    const isContainer = newSourceKind === "oci-image" || newSourceKind === "gitlab-container-image";
    const created: ProductComponent = {
      id: trimmedId,
      type: newType.trim() || "artifact",
      required: newRequired,
      source: { kind: newSourceKind },
      ...(newTargetPath.trim() ? { targetPath: newTargetPath.trim() } : {}),
      ...(!isContainer && newExtract ? { extract: true } : {}),
    };
    const nextComponents = [...(current.manifest.components || []), created];
    current.onChange(JSON.stringify({ ...current.manifest, components: nextComponents }, null, 2));
    setCreateOpen(false);
    setSelectedId(trimmedId);
    setDrawerOpen(true);
  }

  if (!parsed.manifest) return <InlineNotice title="组件来源编辑器等待有效产品配置" detail={parsed.error} />;

  const source = component?.source || {};
  const kind = source.kind;
  const isContainerKind = kind === "oci-image" || kind === "gitlab-container-image";
  const options = kind && !sourceKinds.some((option) => option.value === kind)
    ? [...sourceKinds, { value: kind, label: kind }]
    : sourceKinds;
  const editorProps = {
    value: source,
    version: component?.version || "",
    onChange: (next: ComponentSource) => patchComponent({ source: next }),
  };

  return (
    <section className="advanced-workload-editor" aria-label="组件来源配置">
      <TableCard
        toolbar={
          <>
            <div className="vela-table-card-toolbar-meta">
              <Text strong>产品组件清单</Text>
              <Text type="secondary">共 {components.length} 个组件 · 支持数据库引擎、容器镜像、二进制与授权文件</Text>
            </div>
            <div className="vela-table-card-toolbar-actions">
              <Button type="primary" icon={<PlusOutlined aria-hidden="true" />} disabled={disabled} onClick={openCreateDrawer}>
                新增组件
              </Button>
            </div>
          </>
        }
      >
        <Table<ProductComponent>
          size="small"
          rowKey="id"
          pagination={false}
          dataSource={components}
          scroll={{ x: 860 }}
          locale={{
            emptyText: (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚无组件，点击「新增组件」添加产品组件或数据库升级包。" />
            ),
          }}
          columns={[
            {
              title: "组件 / 类型",
              dataIndex: "id",
              render: (id: string, item) => (
                <PrimaryCell
                  title={id}
                  badge={item.required ? <SubtleChip tone="accent">必需</SubtleChip> : undefined}
                  subtitle={[item.type || "未声明类型", item.version ? `默认 ${item.version}` : ""].filter(Boolean).join(" · ")}
                  monoSubtitle
                />
              ),
            },
            {
              title: "来源类型",
              key: "sourceKind",
              width: 148,
              render: (_, item) => <SubtleChip>{sourceKindLabel(item.source?.kind)}</SubtleChip>,
            },
            {
              title: "来源目标",
              key: "sourceSummary",
              render: (_, item) => <MonoText>{summarizeSource(item.source)}</MonoText>,
            },
            {
              title: "包内落盘",
              key: "placement",
              width: 184,
              render: (_, item) =>
                item.targetPath || item.extract ? (
                  <Space size={4} wrap>
                    <MonoText>{item.targetPath || `components/${item.id}`}</MonoText>
                    {item.extract && <SubtleChip tone="info">自动解压</SubtleChip>}
                  </Space>
                ) : (
                  <Text type="secondary">默认 components/</Text>
                ),
            },
            {
              title: "适用平台",
              dataIndex: "targets",
              width: 132,
              render: (targets?: string[]) => (targets?.length ? targets.map((target) => formatTargetLabel(target)).join(" / ") : "全部平台"),
            },
            {
              title: "操作",
              key: "actions",
              align: "right",
              width: 132,
              render: (_, item) => {
                const refs = workloads.filter((w) => w.component === item.id).map((w) => w.id);
                return (
                  <span className="vela-table-actions">
                    <Button
                      type="text"
                      size="small"
                      onClick={() => {
                        setSelectedId(item.id);
                        setDrawerOpen(true);
                      }}
                    >
                      配置
                    </Button>
                    <Popconfirm
                      title={`确认删除组件「${item.id}」？`}
                      description={
                        refs.length
                          ? `注意：工作负载 ${refs.join("、")} 当前引用此组件，删除后请同步调整工作负载。`
                          : "删除组件仅影响当前草稿，保存产品配置后生效。"
                      }
                      onConfirm={() => removeComponent(item.id)}
                    >
                      <Button type="text" size="small" danger icon={<DeleteOutlined aria-hidden="true" />} disabled={disabled}>
                        删除
                      </Button>
                    </Popconfirm>
                  </span>
                );
              },
            },
          ]}
        />
      </TableCard>
      <Drawer
        title="新增产品组件"
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        width={520}
        destroyOnHidden
        extra={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button type="primary" disabled={disabled || !newId.trim()} onClick={submitCreateComponent}>
              创建并配置来源
            </Button>
          </Space>
        }
      >
        <Form component="div" layout="vertical" disabled={disabled}>
          {createError && <InlineNotice inline tone="warning" title={createError} onClose={() => setCreateError("")} />}
          <div className="advanced-workload-grid">
            <Form.Item label="组件 ID" required extra="唯一标识，例如 postgres-engine、app-server。">
              <Input aria-label="新组件 ID" placeholder="例如 postgres-engine" value={newId} onChange={(e) => { setNewId(e.target.value); setCreateError(""); }} />
            </Form.Item>
            <Form.Item label="组件类型" required>
              <AutoComplete
                aria-label="新组件类型"
                value={newType}
                options={componentTypes}
                placeholder="选择或输入类型"
                onChange={setNewType}
              />
            </Form.Item>
            <Form.Item label="默认来源类型">
              <Select aria-label="新组件来源类型" value={newSourceKind} options={sourceKinds} onChange={(v) => { setNewSourceKind(v); if (v === "oci-image" || v === "gitlab-container-image") setNewExtract(false); }} />
            </Form.Item>
            <Form.Item label="必需组件">
              <Switch aria-label="新组件是否必需" checked={newRequired} onChange={setNewRequired} checkedChildren="必需" unCheckedChildren="可选" />
            </Form.Item>
            <Form.Item label="包内落盘路径（可选）" extra="以 / 结尾表示目录（如 components/db/），否则为精确文件路径。">
              <Input aria-label="新组件落盘路径" placeholder="例如 components/db/" value={newTargetPath} onChange={(e) => setNewTargetPath(e.target.value)} />
            </Form.Item>
            <Form.Item label="自动解压归档" extra="仅支持 .tar.gz/.tgz/.zip 文件制品；容器镜像不可用。">
              <Switch
                aria-label="新组件自动解压"
                checked={newExtract}
                disabled={newSourceKind === "oci-image" || newSourceKind === "gitlab-container-image"}
                onChange={setNewExtract}
                checkedChildren="解压"
                unCheckedChildren="原样"
              />
            </Form.Item>
          </div>
        </Form>
      </Drawer>
      <Drawer
        title={component ? `配置组件来源 · ${component.id}` : "配置组件来源"}
        open={drawerOpen && Boolean(component)}
        onClose={() => setDrawerOpen(false)}
        width={580}
        destroyOnHidden
      >
        {component && (
          <Form component="div" layout="vertical" disabled={disabled}>
            <div className="advanced-workload-grid">
              <Form.Item label="组件类型">
                <AutoComplete
                  aria-label="组件类型"
                  value={component.type || ""}
                  options={componentTypes}
                  placeholder="例如 database / archive / docker-image"
                  onChange={(value: string) => patchComponent({ type: value })}
                />
              </Form.Item>
              <Form.Item label="默认版本（可选）">
                <Input
                  aria-label="组件默认版本"
                  placeholder="留空则跟随构建版本"
                  value={component.version || ""}
                  onChange={(event) => patchComponent({ version: event.target.value })}
                />
              </Form.Item>
              <Form.Item label="来源类型" extra="切换类型会清除原来源的不兼容字段。">
                <Select
                  aria-label="组件来源类型"
                  value={kind}
                  placeholder="选择来源类型"
                  options={options}
                  onChange={(nextKind: string) =>
                    patchComponent({ source: source.kind === nextKind ? source : { kind: nextKind } })
                  }
                />
              </Form.Item>
              <Form.Item label="适用平台" extra="留空表示对产品的所有目标平台生效。">
                <Select
                  aria-label="组件适用平台"
                  mode="multiple"
                  allowClear
                  value={component.targets || []}
                  options={(parsed.manifest.targets || []).map((target) => ({ value: target, label: formatTargetLabel(target) }))}
                  placeholder="全部平台"
                  onChange={(targets: string[]) => patchComponent({ targets })}
                />
              </Form.Item>
              <Form.Item label="包内落盘路径（可选）" extra="相对安装包根目录，如 components/db/ 或 conf/license.lic。">
                <Input
                  aria-label="组件包内落盘路径"
                  placeholder="留空默认放至 components/"
                  value={component.targetPath || ""}
                  onChange={(event) => patchComponent({ targetPath: event.target.value })}
                />
              </Form.Item>
              <Form.Item label="必需与解压策略">
                <Space size={16}>
                  <Switch
                    aria-label="组件是否必需"
                    checked={Boolean(component.required)}
                    onChange={(required) => patchComponent({ required })}
                    checkedChildren="必需"
                    unCheckedChildren="可选"
                  />
                  <Switch
                    aria-label="组件自动解压"
                    checked={Boolean(component.extract)}
                    disabled={disabled || isContainerKind}
                    onChange={(extract) => patchComponent({ extract })}
                    checkedChildren="自动解压"
                    unCheckedChildren="原样放置"
                  />
                </Space>
              </Form.Item>
            </div>
            <div key={`${component.id}:${kind || ""}`}>
              {kind === "oci-image" ? (
                <OCIImageSourceEditor {...editorProps} />
              ) : kind === "gitlab-package" ? (
                <GitLabPackageSourceEditor {...editorProps} />
              ) : kind === "gitlab-job-artifact" ? (
                <GitLabJobArtifactSourceEditor {...editorProps} />
              ) : kind === "gitlab-container-image" ? (
                <GitLabContainerImageSourceEditor {...editorProps} />
              ) : kind ? (
                <StructuredCommonSourceFields source={source} onChange={editorProps.onChange} />
              ) : (
                <Text type="secondary">此组件尚未配置来源，请选择来源类型。</Text>
              )}
              {kind && (
                <Collapse
                  ghost
                  size="small"
                  style={{ marginTop: 8 }}
                  items={[
                    {
                      key: "raw-source-json",
                      label: "高级来源 JSON",
                      children: (
                        <SourceJSONEditor
                          key={JSON.stringify(source)}
                          source={source}
                          disabled={disabled}
                          onChange={editorProps.onChange}
                        />
                      ),
                    },
                  ]}
                />
              )}
            </div>
          </Form>
        )}
      </Drawer>
    </section>
  );
}
