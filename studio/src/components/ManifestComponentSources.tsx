import { useMemo, useRef, useState } from "react";
import { Button, Collapse, Drawer, Empty, Form, Input, Select, Table, Tag, Typography } from "antd";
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
  const components = parsed.manifest?.components || [];
  const selectedIndex = components.findIndex((component) => component.id === selectedId);
  const component = selectedIndex >= 0 ? components[selectedIndex] : undefined;
  const latest = useRef({ manifest: parsed.manifest, component, selectedIndex, disabled, onChange });
  latest.current = { manifest: parsed.manifest, component, selectedIndex, disabled, onChange };

  function patchComponent(patch: Partial<Pick<ProductComponent, "source" | "targets">>) {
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
    if (current.component.source?.kind !== component.source?.kind) return;
    const nextComponents = [...(current.manifest.components || [])];
    nextComponents[selectedIndex] = { ...current.component, ...patch };
    current.onChange(JSON.stringify({ ...current.manifest, components: nextComponents }, null, 2));
  }

  if (!parsed.manifest) return <InlineNotice title="组件来源编辑器等待有效产品配置" detail={parsed.error} />;

  const source = component?.source || {};
  const kind = source.kind;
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
      {components.length === 0 ? (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚无组件，可在「查看 JSON 源码」中添加组件配置。" />
      ) : (
        <TableCard>
          <Table<ProductComponent>
            size="small"
            rowKey="id"
            pagination={false}
            dataSource={components}
            scroll={{ x: 760 }}
            columns={[
              {
                title: "组件 / 类型",
                dataIndex: "id",
                render: (id: string, item) => (
                  <PrimaryCell
                    title={id}
                    badge={item.required ? <SubtleChip tone="accent">必需</SubtleChip> : undefined}
                    subtitle={item.type || "未声明类型"}
                    monoSubtitle
                  />
                ),
              },
              {
                title: "来源类型",
                key: "sourceKind",
                width: 150,
                render: (_, item) => <SubtleChip>{sourceKindLabel(item.source?.kind)}</SubtleChip>,
              },
              {
                title: "来源目标",
                key: "sourceSummary",
                render: (_, item) => <MonoText>{summarizeSource(item.source)}</MonoText>,
              },
              {
                title: "适用平台",
                dataIndex: "targets",
                width: 140,
                render: (targets?: string[]) => (targets?.length ? targets.map((target) => formatTargetLabel(target)).join(" / ") : "全部平台"),
              },
              {
                title: "操作",
                key: "actions",
                align: "right",
                width: 88,
                render: (_, item) => (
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
                  </span>
                ),
              },
            ]}
          />
        </TableCard>
      )}
      <Drawer
        title={component ? `配置组件来源 · ${component.id}` : "配置组件来源"}
        open={drawerOpen && Boolean(component)}
        onClose={() => setDrawerOpen(false)}
        width={560}
        destroyOnHidden
      >
        {component && (
          <Form component="div" layout="vertical" disabled={disabled}>
            <div className="advanced-workload-grid">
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
