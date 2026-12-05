import { useMemo, useRef, useState } from "react";
import { Alert, Empty, Form, Input, Select, Typography } from "antd";
import type { ComponentSource, Product, ProductComponent } from "../types/vela";
import { GitLabContainerImageSourceEditor } from "./GitLabContainerImageSourceEditor";
import { GitLabJobArtifactSourceEditor } from "./GitLabJobArtifactSourceEditor";
import { GitLabPackageSourceEditor } from "./GitLabPackageSourceEditor";
import { OCIImageSourceEditor } from "./OCIImageSourceEditor";
import "./advanced-workload-editor.css";

const { Text, Title } = Typography;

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

function isObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isStringList(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item: unknown) => typeof item === "string");
}

function parseManifest(text: string): { manifest: Product | null; error: string } {
  try {
    const value: unknown = JSON.parse(text);
    if (!isObject(value)) return { manifest: null, error: "Manifest 必须是 JSON 对象。" };
    if (value.targets !== undefined && !isStringList(value.targets)) {
      return { manifest: null, error: "Manifest targets 必须是平台名称数组。" };
    }
    if (value.components !== undefined && (!Array.isArray(value.components) || !value.components.every((component: unknown) =>
      isObject(component) && typeof component.id === "string" && component.id.trim() !== "" &&
      (component.version === undefined || typeof component.version === "string") &&
      (component.targets === undefined || isStringList(component.targets)) &&
      (component.source === undefined || (isObject(component.source) &&
        (component.source.kind === undefined || typeof component.source.kind === "string"))),
    ))) {
      return { manifest: null, error: "Manifest components 必须是具有组件 ID、有效 source 对象和 targets 数组的组件列表。" };
    }
    return { manifest: value as unknown as Product, error: "" };
  } catch {
    return { manifest: null, error: "请输入有效的 Manifest JSON，再编辑组件来源。" };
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
  return <Form.Item label="来源 JSON" validateStatus={error ? "error" : undefined} help={error || "失焦后应用，仅更新当前组件的 source。"}>
    <Input.TextArea aria-label="组件来源 JSON" value={draft} disabled={disabled} autoSize={{ minRows: 5, maxRows: 14 }} onChange={(event) => setDraft(event.target.value)} onBlur={apply} />
  </Form.Item>;
}

export interface ManifestComponentSourcesProps {
  manifestText: string;
  onChange: (text: string) => void;
  disabled: boolean;
}

export function ManifestComponentSources({ manifestText, onChange, disabled }: ManifestComponentSourcesProps) {
  const parsed = useMemo(() => parseManifest(manifestText), [manifestText]);
  const [selectedId, setSelectedId] = useState("");
  const components = parsed.manifest?.components || [];
  const selectedIndex = Math.max(0, components.findIndex((component) => component.id === selectedId));
  const component = components[selectedIndex];
  const latest = useRef({ manifest: parsed.manifest, component, selectedIndex, disabled, onChange });
  latest.current = { manifest: parsed.manifest, component, selectedIndex, disabled, onChange };

  function patchComponent(patch: Partial<Pick<ProductComponent, "source" | "targets">>) {
    const current = latest.current;
    if (current.disabled || !current.manifest || !component || !current.component || current.component.id !== component.id || current.selectedIndex !== selectedIndex) return;
    // Ignore late callbacks from an editor that was replaced by a source-kind switch.
    if (current.component.source?.kind !== component.source?.kind) return;
    const nextComponents = [...(current.manifest.components || [])];
    nextComponents[selectedIndex] = { ...current.component, ...patch };
    current.onChange(JSON.stringify({ ...current.manifest, components: nextComponents }, null, 2));
  }

  if (!parsed.manifest) return <Alert type="error" showIcon message="组件来源编辑器等待有效 Manifest" description={parsed.error} />;

  const source = component?.source || {};
  const kind = source.kind;
  const options = kind && !sourceKinds.some((option) => option.value === kind)
    ? [...sourceKinds, { value: kind, label: kind }]
    : sourceKinds;
  const editorProps = { value: source, version: component?.version || "", onChange: (next: ComponentSource) => patchComponent({ source: next }) };

  return <section className="advanced-workload-editor">
    <header><div>
      <Text className="advanced-workload-kicker">结构化组件字段</Text>
      <Title level={2}>组件来源</Title>
      <Text type="secondary">直接更新所选组件的来源和适用平台；其他 Manifest 字段保持不变。</Text>
    </div></header>
    {components.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚无组件，请先在 Manifest JSON 中添加 components。" /> :
      <Form component="div" layout="vertical" disabled={disabled}>
        <div className="advanced-workload-layout">
          <aside><Form.Item label="组件">
            <Select aria-label="Manifest 组件" value={component?.id} options={components.map((item) => ({ value: item.id, label: item.id }))} onChange={(id: string) => setSelectedId(id)} />
          </Form.Item></aside>
          <main>
            <div className="advanced-workload-grid">
              <Form.Item label="来源类型" extra="切换类型会清除原来源的不兼容字段。">
                <Select aria-label="组件来源类型" value={kind} placeholder="选择来源类型" options={options} onChange={(nextKind: string) => patchComponent({ source: source.kind === nextKind ? source : { kind: nextKind } })} />
              </Form.Item>
              <Form.Item label="适用平台" extra="留空表示对产品的所有目标平台生效。">
                <Select aria-label="组件适用平台" mode="multiple" allowClear value={component?.targets || []} options={(parsed.manifest.targets || []).map((target) => ({ value: target, label: target }))} placeholder="全部平台" onChange={(targets: string[]) => patchComponent({ targets })} />
              </Form.Item>
            </div>
            {component && <div key={`${component.id}:${kind || ""}`}>
              {kind === "oci-image" ? <OCIImageSourceEditor {...editorProps} /> :
                kind === "gitlab-package" ? <GitLabPackageSourceEditor {...editorProps} /> :
                  kind === "gitlab-job-artifact" ? <GitLabJobArtifactSourceEditor {...editorProps} /> :
                    kind === "gitlab-container-image" ? <GitLabContainerImageSourceEditor {...editorProps} /> :
                      kind ? <SourceJSONEditor key={JSON.stringify(source)} source={source} disabled={disabled} onChange={editorProps.onChange} /> :
                        <Alert type="info" message="此组件尚未配置来源，请选择来源类型。" />}
            </div>}
          </main>
        </div>
      </Form>}
  </section>;
}
