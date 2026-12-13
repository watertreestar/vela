import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Button, Drawer, Empty, Form, Input, Radio, Select, Space, Steps, Switch, Table, Tag, Typography, Upload } from "antd";
import { CheckCircleOutlined, DatabaseOutlined, HistoryOutlined, InboxOutlined, LinkOutlined, PlusOutlined } from "@ant-design/icons";
import { listProductConfigFiles } from "../lib/api";
import { can } from "../lib/appPermissions";
import type { BuildFormState, PageProps } from "../lib/appTypes";
import { formatProfileLabel, formatRuntimeLabel, formatTargetLabel } from "../lib/statusLabels";
import type { ComponentSource, ProductComponent, ResolvedConfigFile } from "../types/vela";
import { componentSourceLabel, ContextNote, FieldLabel, GuardedButton } from "./BuildCommon";
import { GitLabContainerImageSourceEditor } from "./GitLabContainerImageSourceEditor";
import { GitLabJobArtifactSourceEditor } from "./GitLabJobArtifactSourceEditor";
import { GitLabPackageSourceEditor } from "./GitLabPackageSourceEditor";
import { InlineNotice } from "./InlineNotice";
import { asJson, inspectJson, JsonEditor } from "./JsonEditor";
import { OCIImageSourceEditor } from "./OCIImageSourceEditor";
import { MonoText, PrimaryCell, StatusDot, TableCard } from "./TablePrimitives";

const { Title, Text } = Typography;

export { componentSourceLabel } from "./BuildCommon";

export function parseDraftObject<T = Record<string, unknown>>(text: string): T {
  try {
    const value: unknown = JSON.parse(text || "{}");
    return (value && !Array.isArray(value) && typeof value === "object" ? value : {}) as T;
  } catch {
    return {} as T;
  }
}

export function resolveWorkloadText(value: string | undefined, form: BuildFormState): string {
  return String(value || "")
    .replaceAll("{{installDir}}", form.installDir || "{installDir}")
    .replaceAll("{{version}}", form.version || "{version}")
    .replaceAll("{{profile}}", form.profile || "{profile}")
    .replaceAll("{{customer.name}}", form.customerName || form.customer || "{customer}")
    .replaceAll("{{ports.web}}", form.webPort || "{port}");
}

export function CreateForm({
  uploads,
  form,
  setForm,
  products,
  product,
  selectProduct,
  upload,
  create,
  auth,
  busy,
  windowsSigningConfigured,
}: Pick<
  PageProps,
  "uploads" | "form" | "setForm" | "products" | "product" | "selectProduct" | "upload" | "create" | "auth" | "busy" | "windowsSigningConfigured"
>) {
  const [step, setStep] = useState(0);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [stepError, setStepError] = useState("");
  const [resolvedConfigFiles, setResolvedConfigFiles] = useState<ResolvedConfigFile[]>([]);
  const [configOverrideDrawer, setConfigOverrideDrawer] = useState<{ open: boolean; isNew: boolean; path: string; content: string }>({
    open: false,
    isNew: false,
    path: "",
    content: "",
  });

  useEffect(() => {
    if (step !== 1 || !form.productId) return;
    let active = true;
    void listProductConfigFiles(form.productId, {
      resolve: true,
      target: form.target,
      profile: form.profile,
      customer: form.customer || undefined,
    })
      .then((resp) => {
        if (active) setResolvedConfigFiles(resp.resolved || []);
      })
      .catch(() => {
        if (active) setResolvedConfigFiles([]);
      });
    return () => {
      active = false;
    };
  }, [step, form.productId, form.target, form.profile, form.customer]);
  const patch = <K extends keyof BuildFormState>(key: K, value: BuildFormState[K]) =>
    setForm((current) => ({ ...current, [key]: value }));
  const components = (product?.components || []).filter((item) => !item.targets?.length || item.targets.includes(form.target));
  const workloads = (product?.workloads || []).filter(
    (item) =>
      !(form.target === "windows" && item.runtime === "systemd") &&
      (!item.component || !product?.components?.some((c) => c.id === item.component) || components.some((c) => c.id === item.component)),
  );
  const [expanded, setExpanded] = useState<string[]>([]);
  const [runtimeOpen, setRuntimeOpen] = useState(false);
  const [servicesOpen, setServicesOpen] = useState(false);
  useEffect(() => {
    setExpanded([]);
    setStepError("");
  }, [form.productId, form.target]);
  const overrides = useMemo(() => parseDraftObject<Record<string, ComponentSource>>(form.componentOverridesText), [form.componentOverridesText]);
  const componentVersions = useMemo(() => parseDraftObject<Record<string, string>>(form.componentVersionsText), [form.componentVersionsText]);
  const variablesInspection = useMemo(() => inspectJson(form.variablesText), [form.variablesText]);
  const overridesInspection = useMemo(() => inspectJson(form.componentOverridesText), [form.componentOverridesText]);
  const componentVersionsInspection = useMemo(() => inspectJson(form.componentVersionsText), [form.componentVersionsText]);
  const advancedReady = variablesInspection.valid && overridesInspection.valid && componentVersionsInspection.valid;
  const enabledWorkloads = workloads.filter(
    (workload) => workload.enabled !== false && (!workload.module || form.modules?.[workload.module] !== false),
  );
  const overrideCount = Object.keys(overrides).length;
  const targetReady = Boolean(form.productId && form.target && form.profile && form.version);
  const sourceReady = (component: ProductComponent) => {
    const source: ComponentSource = overrides[component.id] || component.source || {};
    if (!component.required) return true;
    if (source.kind === "manual-upload") return Boolean(source.uploadId || source.uri);
    if (source.kind === "fixed-url") return Boolean(source.url || source.uri);
    if (source.kind === "previous-build") return Boolean(source.uri);
    if (source.kind === "managed") return Boolean(source.sourceRef);
    if (source.kind === "component-version") return Boolean(source.sourceRef && (componentVersions[component.id] || component.version));
    if (source.kind === "artifact-repository") return Boolean(source.path || source.uri);
    if (source.kind === "gitlab-package") {
      return Boolean(source.providerId && source.project && source.packageName && source.packageVersion && source.file);
    }
    if (source.kind === "gitlab-job-artifact") {
      return Boolean(source.providerId && source.project && source.commitSha && source.pipelineId && source.jobId && source.artifactPath);
    }
    if (source.kind === "oci-image") return Boolean(source.providerId && source.imageRepository && (source.tag || source.digest) && source.platform && source.deliveryMode);
    if (source.kind === "gitlab-container-image") {
      return Boolean(
        source.providerId &&
          source.project &&
          source.registryRepositoryId &&
          source.imageRepository &&
          (source.tag || source.digest) &&
          source.platform &&
          source.deliveryMode,
      );
    }
    return false;
  };
  const componentsReady = components.every(sourceReady);
  const workloadsReady = workloads.length === 0 || enabledWorkloads.length > 0;
  const port = Number(form.webPort);
  const runtimeReady = Boolean(form.installDir && Number.isInteger(port) && port > 0 && port <= 65535);
  const stepReady = [targetReady, componentsReady && workloadsReady && runtimeReady, targetReady && componentsReady && workloadsReady && runtimeReady && advancedReady][step];
  const sourceModes = [
    { label: "组件目录版本", value: "component-version" },
    { label: "产品默认", value: "manifest" },
    { label: "上传文件", value: "manual-upload" },
    { label: "固定链接", value: "fixed-url" },
    { label: "GitLab Package", value: "gitlab-package" },
    { label: "GitLab Job Artifact", value: "gitlab-job-artifact" },
    { label: "OCI 镜像", value: "oci-image" },
    { label: "GitLab Image", value: "gitlab-container-image" },
    { label: "仓库路径", value: "artifact-repository" },
    { label: "历史构建", value: "previous-build" },
  ];
  const updateOverride = (id: string, next: ComponentSource | null) => {
    const value = { ...overrides };
    if (!next) delete value[id];
    else value[id] = next;
    patch("componentOverridesText", asJson(value));
  };
  const updateComponentVersion = (id: string, version: string) => {
    const value = { ...componentVersions };
    if (!version) delete value[id];
    else value[id] = version;
    patch("componentVersionsText", asJson(value));
  };
  const changeSourceMode = (component: ProductComponent, kind: string) => {
    if (kind === "manifest") {
      updateOverride(component.id, null);
      return;
    }
    const previous = overrides[component.id];
    if (previous?.kind === kind) return;
    const base = component.source?.kind === kind ? component.source : {};
    updateOverride(component.id, { ...base, kind });
  };
  const changeTarget = (target: string) => {
    const targetConfig = product?.targetConfig?.[target] || {};
    setForm((current) => ({ ...current, target, installDir: targetConfig.installDir || current.installDir }));
  };
  const toggleModule = (module: string, enabled: boolean) => patch("modules", { ...form.modules, [module]: enabled });
  const nextStep = () => {
    if (!stepReady) {
      if (!runtimeReady) setRuntimeOpen(true);
      if (!workloadsReady) setServicesOpen(true);
      setStepError(
        !targetReady
          ? "请选择完整的产品、目标平台、目标环境和版本。"
          : !componentsReady
            ? "必需组件还没有可解析的来源。"
            : !workloadsReady
              ? "至少需要启用一个可执行工作负载。"
              : "请填写安装目录，并使用 1–65535 范围内的 Web 端口。",
      );
      return;
    }
    setStepError("");
    setStep((current) => Math.min(current + 1, 2));
  };
  const sourceEditor = (component: ProductComponent) => {
    const override = overrides[component.id];
    const source: ComponentSource = override || component.source || {};
    const mode = override ? override.kind : "manifest";
    const setSource = (next: ComponentSource) => updateOverride(component.id, { ...source, ...next });
    let editor: ReactNode = (
      <div className="vela-source-default">
        <CheckCircleOutlined />
        <div>
          <Text strong>{componentSourceLabel(component.source)}</Text>
          <Text type="secondary">
            {component.source?.sourceRef ||
              component.source?.path ||
              component.source?.url ||
              component.source?.uri ||
              "由产品配置在服务端解析"}
          </Text>
        </div>
      </div>
    );
    if (mode === "manual-upload" || (mode === "manifest" && source.kind === "manual-upload" && !source.uploadId && !source.uri)) {
      const available = uploads.filter(
        (record) =>
          record.id &&
          record.uri &&
          !record.buildId &&
          !["final", "checksum"].includes(record.kind || "") &&
          record.retentionStatus !== "expired" &&
          (!record.expiresAt || Date.parse(record.expiresAt) > Date.now()) &&
          (!record.metadata?.productId || record.metadata.productId === form.productId) &&
          can(auth, record.downloadPolicy === "restricted" ? "download.restricted" : "download.platform"),
      );
      editor = (
        <>
          <Form.Item label="已上传制品" htmlFor={`existing-upload-${component.id}`}>
            <Select
              id={`existing-upload-${component.id}`}
              showSearch
              allowClear
              optionFilterProp="label"
              placeholder="按文件名或上传 ID 搜索"
              notFoundContent="暂无可用制品"
              value={source.uploadId || undefined}
              options={available.map((record) => ({ value: record.id, label: `${record.fileName || record.name || "文件"} · ${record.id}` }))}
              onChange={(id) => {
                const record = available.find((item) => item.id === id);
                updateOverride(
                  component.id,
                  record ? { kind: "manual-upload", uploadId: record.id, uri: record.uri } : { kind: "manual-upload" },
                );
              }}
            />
          </Form.Item>
          <Upload.Dragger
            className="vela-component-upload"
            accept={(source.accept || component.source?.accept || []).join(",")}
            showUploadList={false}
            beforeUpload={async (file) => {
              await upload(file, component.id);
              return false;
            }}
          >
            <InboxOutlined />
            <p>拖入文件或点击上传</p>
            <Text type="secondary">{source.uploadId ? `已关联 ${source.uploadId}` : "上传后自动选为当前组件的构建输入"}</Text>
          </Upload.Dragger>
        </>
      );
    }
    if (mode === "fixed-url") {
      editor = (
        <Form.Item label={<FieldLabel tip="后端会下载该链接、计算 SHA-256 并写入构建快照。不要把带凭据的临时签名放入长期配置。">下载链接</FieldLabel>}>
          <Input
            prefix={<LinkOutlined />}
            placeholder="https://downloads.example.com/component.tar.gz"
            value={source.url || ""}
            onChange={(event) => setSource({ kind: "fixed-url", url: event.target.value })}
          />
        </Form.Item>
      );
    }
    if (mode === "artifact-repository") {
      editor = (
        <div className="vela-source-grid">
          <Form.Item label="仓库">
            <Input
              prefix={<DatabaseOutlined />}
              placeholder="s3、具体 bucket 或兼容的 gitlab 路径"
              value={source.repository || ""}
              onChange={(event) => setSource({ kind: "artifact-repository", repository: event.target.value })}
            />
          </Form.Item>
          <Form.Item label="精确包路径">
            <Input
              placeholder="artifact/Publish/app/main/{{version}}/app.tar.gz"
              value={source.path || ""}
              onChange={(event) => setSource({ kind: "artifact-repository", path: event.target.value })}
            />
          </Form.Item>
        </div>
      );
    }
    if (mode === "component-version") {
      editor = (
        <Form.Item required label="组件目录版本 ID">
          <Input
            aria-label={`${component.id} 目录版本 ID`}
            value={source.sourceRef || ""}
            placeholder="组件目录中已验证版本的 ID"
            onChange={(event) => setSource({ kind: "component-version", sourceRef: event.target.value })}
          />
        </Form.Item>
      );
    }
    if (mode === "gitlab-package") {
      editor = (
        <GitLabPackageSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "gitlab-job-artifact") {
      editor = (
        <GitLabJobArtifactSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "gitlab-container-image") {
      editor = (
        <GitLabContainerImageSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={setSource}
        />
      );
    }
    if (mode === "oci-image") {
      editor = (
        <OCIImageSourceEditor
          value={source}
          version={componentVersions[component.id] || component.version || form.version}
          onChange={(next) => updateOverride(component.id, next)}
        />
      );
    }
    if (mode === "previous-build") {
      editor = (
        <Form.Item label={<FieldLabel tip="填写已批准的历史构建制品地址；服务端仍会重新解析和校验。">历史制品地址</FieldLabel>}>
          <Input
            prefix={<HistoryOutlined />}
            placeholder="artifact://builds/build-123/output"
            value={source.uri || ""}
            onChange={(event) => setSource({ kind: "previous-build", uri: event.target.value })}
          />
        </Form.Item>
      );
    }
    return (
      <>
        <div className="component-source-header">
          <Form.Item label="来源" htmlFor={`source-${component.id}`}>
            <Select
              id={`source-${component.id}`}
              aria-label={`${component.id} 来源`}
              value={mode}
              onChange={(value) => changeSourceMode(component, value)}
              options={sourceModes}
            />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="组件版本独立于产品版本；留空时按产品配置默认值和产品版本回退。">组件版本</FieldLabel>}>
            <Input
              aria-label={`${component.id} 组件版本`}
              placeholder={component.version || form.version || "例如 1.8.0"}
              value={componentVersions[component.id] || ""}
              onChange={(event) => updateComponentVersion(component.id, event.target.value)}
            />
          </Form.Item>
        </div>
        {editor}
      </>
    );
  };

  const targetPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>选择交付目标</Title>
          <Text type="secondary">产品定义决定目标平台、目标环境、组件目录与打包模板。</Text>
        </div>
        <Tag className="candidate-label">候选构建</Tag>
      </div>
      <Form.Item htmlFor="vela-product-select" label={<FieldLabel tip="切换产品会重新加载产品配置默认值，并清理不兼容的组件覆盖。">产品</FieldLabel>}>
        <Select
          id="vela-product-select"
          size="large"
          value={form.productId || undefined}
          placeholder="选择产品定义"
          options={products.map((item) => ({ value: item.id, label: item.name || item.id, title: item.description }))}
          onChange={(id) => void selectProduct(products.find((item) => item.id === id))}
        />
      </Form.Item>
      <div className="vela-form-grid">
        <Form.Item className="is-wide" label={<FieldLabel tip="目标平台会改变安装目录、模板和 Runner 调度约束。">目标平台</FieldLabel>}>
          <Radio.Group
            className="vela-target-choice"
            optionType="button"
            buttonStyle="solid"
            value={form.target}
            onChange={(event) => changeTarget(String(event.target.value))}
            options={(product?.targets || []).map((value) => ({
              value,
              label: value === "windows" ? "Windows 安装包" : value === "linux" ? "Linux 安装包" : formatTargetLabel(value),
            }))}
          />
        </Form.Item>
        <Form.Item htmlFor="vela-profile-select" label={<FieldLabel tip="环境配置在目标平台之后合并，本次请求参数仍拥有更高优先级。">目标环境</FieldLabel>}>
          <Select
            id="vela-profile-select"
            value={form.profile}
            options={(product?.profiles || []).map((value) => ({ value, label: formatProfileLabel(value, true) }))}
            onChange={(value) => patch("profile", value)}
          />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="填写后会合并同名客户覆盖配置；留空表示不应用客户覆盖。">客户标识</FieldLabel>}>
          <Input placeholder="可选，例如 city-bank" value={form.customer} onChange={(event) => patch("customer", event.target.value)} />
        </Form.Item>
        <Form.Item className="is-wide" label={<FieldLabel tip="latest 仅可用于临时调试构建；绑定产品发布单要求固定版本。">构建版本</FieldLabel>}>
          <Input
            list="vela-version-options"
            value={form.version}
            onChange={(event) => patch("version", event.target.value)}
            placeholder="例如 1.4.2 或 latest"
          />
          <datalist id="vela-version-options">
            {(product?.versions || []).map((value) => (
              <option key={value} value={value} />
            ))}
          </datalist>
        </Form.Item>
        {form.target === "windows" && (
          <Form.Item
            className="is-wide"
            label={<FieldLabel tip="可选开关：开启后将调用服务端 WINDOWS_SIGNING_CMD 执行代码签名；未配置签名命令时开启会被服务端拦截，跳过签名仍可正常构建。">Windows 代码签名</FieldLabel>}
          >
            <Space wrap align="center">
              <Switch
                aria-label="Windows 代码签名"
                checked={form.windowsSigning ?? windowsSigningConfigured}
                onChange={(checked) => patch("windowsSigning", checked)}
              />
              <Text type="secondary">
                {(form.windowsSigning ?? windowsSigningConfigured)
                  ? windowsSigningConfigured
                    ? "本次构建将执行代码签名（服务端已配置签名命令）"
                    : "当前服务端尚未配置签名命令（WINDOWS_SIGNING_CMD），提交时将被拦截"
                  : "本次构建将跳过代码签名，并在制品证据中标记为未签名"}
              </Text>
            </Space>
          </Form.Item>
        )}
      </div>
    </section>
  );

  const componentsPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>组件与配置</Title>
          <Text type="secondary">沿用产品配置。更换来源、版本或文件仅影响本次构建。</Text>
        </div>
        <Tag>{overrideCount} 个覆盖</Tag>
      </div>
      {components.length ? (
        <div className="vela-component-studio">
          {components.map((component) => {
            const source = overrides[component.id] || component.source || {};
            const mode = overrides[component.id] ? source.kind || "manifest" : "manifest";
            const requiredInput = !sourceReady(component);
            const open = expanded.includes(component.id) || requiredInput;
            return (
              <article
                className={`vela-component-editor ${sourceReady(component) ? "is-ready" : "has-error"} ${mode === "manifest" ? "is-default-source" : "has-override"}`}
                key={component.id}
              >
                <div className="vela-component-heading">
                  <div className="vela-component-identity">
                    <div>
                      <div className="vela-component-title">
                        <Text strong>{component.id}</Text>
                        <span className={component.required ? "is-required" : "is-optional"}>{component.required ? "必需" : "可选"}</span>
                      </div>
                      <Text type="secondary">{component.type || "artifact"}</Text>
                    </div>
                  </div>
                  <span className="component-version">{componentVersions[component.id] || component.version || form.version}</span>
                  <span>{componentSourceLabel(source)}</span>
                  <span className={requiredInput ? "source-missing" : ""}>{requiredInput ? "缺少输入" : mode !== "manifest" ? "已更换" : "沿用默认"}</span>
                  <Button
                    size="small"
                    type="link"
                    aria-expanded={open}
                    disabled={requiredInput}
                    onClick={() => setExpanded((list) => (open ? list.filter((id) => id !== component.id) : [...list, component.id]))}
                  >
                    {requiredInput ? "待补充" : open ? "收起" : "更换"}
                  </Button>
                </div>
                {open && (
                  <div className="component-edit-fields">
                    <div className="vela-component-source">{sourceEditor(component)}</div>
                  </div>
                )}
              </article>
            );
          })}
        </div>
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="该产品没有外部组件；可直接进入工作负载配置" />
      )}
    </section>
  );

  const workloadsPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>编排工作负载</Title>
          <Text type="secondary">工作负载结构来自产品配置；模块开关决定哪些服务进入最终构建快照。</Text>
        </div>
        <Tag color={workloadsReady ? "success" : "warning"}>
          {enabledWorkloads.length} / {workloads.length} 启用
        </Tag>
      </div>
      <ContextNote title="这里配置的是解析结果">
        页面通过模块、变量和运行配置预览服务端将解析出的 Docker / systemd 工作负载。
      </ContextNote>
      {workloads.length ? (
        <div className="vela-workload-map">
          {workloads.map((workload) => {
            const moduleName = workload.module || "";
            const enabled = workload.enabled !== false && (!moduleName || form.modules?.[moduleName] !== false);
            const isSystemd = workload.runtime === "systemd";
            const primary = isSystemd
              ? resolveWorkloadText(workload.systemd?.execStart, form)
              : resolveWorkloadText(workload.docker?.image, form);
            const secondary = isSystemd
              ? workload.systemd?.unitName
              : (workload.docker?.ports || []).map((value) => resolveWorkloadText(value, form)).join(", ");
            return (
              <article className={`vela-workload-node ${enabled ? "is-enabled" : "is-disabled"}`} key={workload.id}>
                <div className="vela-workload-copy">
                  <div>
                    <Space size={7}>
                      <Text strong>{workload.id}</Text>
                      <Tag>{formatRuntimeLabel(workload.runtime)}</Tag>
                    </Space>
                    <Text type="secondary">
                      组件 {workload.component} / 模块 {workload.module}
                    </Text>
                  </div>
                  <code>{primary || "运行入口由服务端模板生成"}</code>
                  {secondary && <Text type="secondary">{secondary}</Text>}
                </div>
                <div className="vela-workload-switch">
                  <Switch
                    checked={enabled}
                    onChange={(checked) => moduleName && toggleModule(moduleName, checked)}
                    aria-label={`${enabled ? "停用" : "启用"} ${workload.id}`}
                  />
                  <Text type="secondary">{enabled ? "纳入构建快照" : "本次不部署"}</Text>
                </div>
              </article>
            );
          })}
        </div>
      ) : (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="产品配置没有工作负载；构建只生成安装制品" />
      )}
    </section>
  );

  const runtimePanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>运行与安装参数</Title>
          <Text type="secondary">这些参数将作为本次构建覆盖配置，并参与工作负载模板渲染。</Text>
        </div>
      </div>
      <div className="vela-form-grid">
        <Form.Item label={<FieldLabel tip="随目标平台自动切换，可在本次构建覆盖。">安装目录</FieldLabel>}>
          <Input value={form.installDir} onChange={(event) => patch("installDir", event.target.value)} />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="进入 ports.web，并替换 Workload 中的 {{ports.web}}。">Web 端口</FieldLabel>}>
          <Input type="number" min={1} max={65535} value={form.webPort} onChange={(event) => patch("webPort", event.target.value)} />
        </Form.Item>
        <Form.Item label="服务版本">
          <Input value={form.serviceVersion} onChange={(event) => patch("serviceVersion", event.target.value)} />
        </Form.Item>
        <Form.Item label="客户显示名称">
          <Input value={form.customerName} onChange={(event) => patch("customerName", event.target.value)} />
        </Form.Item>
        <Form.Item label="许可类型">
          <Select
            value={form.license}
            onChange={(value) => patch("license", value)}
            options={[
              { value: "community", label: "社区版（Community）" },
              { value: "enterprise", label: "企业版（Enterprise）" },
              { value: "trial", label: "试用版（Trial）" },
            ]}
          />
        </Form.Item>
        <Form.Item label={<FieldLabel tip="这里只提交策略名称，密码和密钥明文不得进入构建请求。">密码策略</FieldLabel>}>
          <Select
            value={form.passwordPolicy}
            onChange={(value) => patch("passwordPolicy", value)}
            options={[
              { value: "strong", label: "高强度（Strong）" },
              { value: "generated", label: "自动生成（Generated）" },
              { value: "external-secret", label: "外部密钥（External Secret）" },
            ]}
          />
        </Form.Item>
      </div>
      <div style={{ marginTop: 18 }}>
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Text strong>配置文件（本次构建可临时覆盖）</Text>
                <Text type="secondary">
                  {Object.keys(form.configFileOverrides || {}).length > 0
                    ? `已覆盖 ${Object.keys(form.configFileOverrides || {}).length} 份（仅对本次构建生效）`
                    : "默认继承产品/环境/客户配置"}
                </Text>
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Button
                  size="small"
                  icon={<PlusOutlined aria-hidden="true" />}
                  onClick={() => setConfigOverrideDrawer({ open: true, isNew: true, path: "", content: "" })}
                >
                  新增临时配置文件
                </Button>
              </div>
            </>
          }
        >
          <Table<{ path: string; base?: ResolvedConfigFile; overridden: boolean }>
            size="small"
            rowKey="path"
            pagination={false}
            locale={{ emptyText: "当前无继承配置文件；可点击右上角新增本次构建临时配置文件。" }}
            dataSource={Array.from(
              new Set([
                ...resolvedConfigFiles.map((item) => item.path),
                ...Object.keys(form.configFileOverrides || {}),
              ]),
            )
              .sort()
              .map((filePath) => ({
                path: filePath,
                base: resolvedConfigFiles.find((item) => item.path === filePath),
                overridden: Object.prototype.hasOwnProperty.call(form.configFileOverrides || {}, filePath),
              }))}
            columns={[
              {
                title: "文件路径",
                dataIndex: "path",
                render: (filePath: string, row) => (
                  <PrimaryCell
                    title={<MonoText>{filePath}</MonoText>}
                    subtitle={row.overridden ? "本次构建临时覆盖" : row.base ? `继承自 ${row.base.sourceScope}` : "默认"}
                  />
                ),
              },
              {
                title: "状态",
                width: 132,
                render: (_, row) =>
                  row.overridden ? (
                    <StatusDot label="本次构建覆盖" tone="info" />
                  ) : (
                    <StatusDot label="继承配置" tone="default" />
                  ),
              },
              {
                title: "操作",
                align: "right",
                width: 148,
                render: (_, row) => (
                  <span className="vela-table-actions">
                    <Button
                      type="text"
                      size="small"
                      onClick={() =>
                        setConfigOverrideDrawer({
                          open: true,
                          isNew: false,
                          path: row.path,
                          content: row.overridden ? form.configFileOverrides[row.path] : row.base?.content || "",
                        })
                      }
                    >
                      {row.overridden ? "编辑覆盖" : "临时覆盖"}
                    </Button>
                    {row.overridden && (
                      <Button
                        type="text"
                        size="small"
                        danger
                        onClick={() => {
                          const next = { ...(form.configFileOverrides || {}) };
                          delete next[row.path];
                          patch("configFileOverrides", next);
                        }}
                      >
                        撤销
                      </Button>
                    )}
                  </span>
                ),
              },
            ]}
          />
        </TableCard>
      </div>
      <Drawer
        title={configOverrideDrawer.isNew ? "新增本次构建临时配置文件" : `本次构建临时覆盖 · ${configOverrideDrawer.path}`}
        open={configOverrideDrawer.open}
        onClose={() => setConfigOverrideDrawer((prev) => ({ ...prev, open: false }))}
        width={620}
        destroyOnHidden
        extra={
          <Space>
            <Button onClick={() => setConfigOverrideDrawer((prev) => ({ ...prev, open: false }))}>取消</Button>
            <Button
              type="primary"
              disabled={!configOverrideDrawer.path.trim()}
              onClick={() => {
                const targetPath = configOverrideDrawer.path.trim();
                patch("configFileOverrides", {
                  ...(form.configFileOverrides || {}),
                  [targetPath]: configOverrideDrawer.content,
                });
                setConfigOverrideDrawer((prev) => ({ ...prev, open: false }));
              }}
            >
              应用到本次构建
            </Button>
          </Space>
        }
      >
        <Form component="div" layout="vertical">
          <Form.Item label="包内相对路径" required extra="例如 conf/app.yaml；仅影响本次构建快照，不会改写产品/客户持久配置。">
            <Input
              aria-label="临时配置文件路径"
              disabled={!configOverrideDrawer.isNew}
              placeholder="例如 conf/db.conf"
              value={configOverrideDrawer.path}
              onChange={(event) => setConfigOverrideDrawer((prev) => ({ ...prev, path: event.target.value }))}
            />
          </Form.Item>
          <Form.Item label="配置文件正文（支持 {{变量}} 与 secret:<name> 引用）">
            <Input.TextArea
              aria-label="临时配置文件正文"
              rows={14}
              style={{ fontFamily: "var(--vela-font-mono)" }}
              value={configOverrideDrawer.content}
              onChange={(event) => setConfigOverrideDrawer((prev) => ({ ...prev, content: event.target.value }))}
            />
          </Form.Item>
        </Form>
      </Drawer>
    </section>
  );

  const preflightChecks: ReadonlyArray<readonly [boolean, string]> = [
    [targetReady, "目标与版本完整"],
    [componentsReady, "必需组件来源可解析"],
    [workloadsReady, "工作负载编排有效"],
    [runtimeReady, "运行参数有效"],
    [advancedReady, "高级 JSON 语法有效"],
  ];

  const selectedUpload = (source?: ComponentSource) => {
    if (!source?.uploadId) return "";
    const file = uploads.find((item) => item.id === source.uploadId);
    return [file?.fileName || file?.name, source.uploadId].filter(Boolean).join(" · ");
  };
  const confirmPanel = (
    <section className="vela-create-panel">
      <div className="vela-panel-heading">
        <div>
          <Title level={2}>检查并发起构建</Title>
          <Text type="secondary">提交后将锁定组件和配置，生成用于 QA 验收的候选包。</Text>
        </div>
      </div>
      <div className="vela-review-grid">
        <div>
          <Text type="secondary">交付目标</Text>
          <strong>{product?.name || form.productId}</strong>
          <span>
            {formatTargetLabel(form.target)} / {formatProfileLabel(form.profile)} / {form.version}
          </span>
        </div>
        <div>
          <Text type="secondary">组件来源</Text>
          <strong>{components.length} 个组件</strong>
          <span>{overrideCount ? `${overrideCount} 个使用本次覆盖` : "全部使用产品配置默认来源"}</span>
        </div>
        <div>
          <Text type="secondary">工作负载</Text>
          <strong>{enabledWorkloads.length} 个启用</strong>
          <span>{enabledWorkloads.map((item) => item.id).join("、") || "无运行服务"}</span>
        </div>
        <div>
          <Text type="secondary">运行参数</Text>
          <strong>{form.installDir}</strong>
          <span>
            Web {form.webPort} / {form.license}
          </span>
        </div>
      </div>
      <div className="delivery-diff">
        <strong>本次调整</strong>
        {components
          .filter((c) => overrides[c.id] || componentVersions[c.id])
          .map((c) => (
            <div key={c.id}>
              {c.id} · {componentSourceLabel(overrides[c.id] || c.source)} · {componentVersions[c.id] || c.version || form.version}
              {overrides[c.id]?.uploadId && (
                <div>
                  <Text type="secondary">{selectedUpload(overrides[c.id])}</Text>
                </div>
              )}
            </div>
          ))}
        {Object.keys(form.configFileOverrides || {}).map((path) => (
          <div key={path}>配置文件 · {path}</div>
        ))}
        {!overrideCount && !Object.keys(componentVersions).length && !Object.keys(form.configFileOverrides || {}).length && (
          <span> 组件和配置文件沿用默认值</span>
        )}
      </div>
      {preflightChecks.every(([ok]) => ok) ? (
        <StatusDot tone="success" label="构建输入检查通过" />
      ) : (
        preflightChecks
          .filter(([ok]) => !ok)
          .map(([, label]) => (
            <div key={label}>
              <StatusDot tone="warning" label={`请检查：${label}`} />
            </div>
          ))
      )}
      <Space wrap style={{ marginTop: 12 }}>
        <Tag color={product?.candidateApprovalRequired ? "warning" : "processing"}>
          {product?.candidateApprovalRequired ? "提交后等待候选审批" : "提交后自动排队"}
        </Tag>
        <Text type="secondary">
          {product?.candidateApprovalRequired ? "构建快照生成后等待审批" : "构建快照生成后自动入队，正式发布在产品发布单完成"}
        </Text>
      </Space>
    </section>
  );

  const configuration = (
    <>
      {componentsPanel}
      {workloads.length > 0 && (
        <div className="delivery-disclosure">
          <Button type="text" aria-expanded={servicesOpen} onClick={() => setServicesOpen(!servicesOpen)}>
            {servicesOpen ? "收起" : "调整"}工作负载 · 已启用 {enabledWorkloads.length} / {workloads.length}
          </Button>
          {servicesOpen && workloadsPanel}
        </div>
      )}
      <div className="delivery-disclosure">
        <Button type="text" aria-expanded={runtimeOpen} onClick={() => setRuntimeOpen(!runtimeOpen)}>
          {runtimeOpen ? "收起" : "调整"}安装参数与配置文件 · {form.installDir || "请填写安装目录"}
        </Button>
        {runtimeOpen && runtimePanel}
      </div>
    </>
  );
  const panels = [targetPanel, configuration, confirmPanel];
  const stepItems = ["构建目标", "组件与配置", "确认构建"].map((title, index) => ({ title, disabled: index > step }));

  return (
    <div className="vela-create-workspace">
      <Form layout="vertical" className="vela-create-form">
        <Steps
          className="vela-create-steps"
          size="small"
          responsive={false}
          current={step}
          items={stepItems}
          onChange={(next) => {
            if (next < step) {
              setStepError("");
              setStep(next);
            }
          }}
        />
        <div key={step} className="vela-form-step flow-panel">
          {panels[step]}
        </div>
        {stepError && <InlineNotice inline tone="warning" title={stepError} />}
        <div className="vela-step-tools">
          <Space wrap>
            <Button
              disabled={step === 0}
              onClick={() => {
                setStepError("");
                setStep(step - 1);
              }}
            >
              上一步
            </Button>
            <Button onClick={() => setAdvancedOpen(true)}>查看高级 JSON</Button>
          </Space>
          <Space wrap>
            {step < 2 && (
              <Button type="primary" onClick={nextStep}>
                下一步
              </Button>
            )}
            {step === 2 && (
              <GuardedButton
                auth={auth}
                permission="build.create"
                title="发起候选构建"
                type="primary"
                loading={busy === "create"}
                disabled={!stepReady}
                onClick={() => void create()}
              >
                发起候选构建
              </GuardedButton>
            )}
          </Space>
        </div>
        <Drawer title="高级构建输入" open={advancedOpen} onClose={() => setAdvancedOpen(false)} width="min(680px, 100vw)">
          <InlineNotice inline tone="warning" title="高级输入会参与服务端合并，请勿填写凭据" />
          <Form.Item label={<FieldLabel tip="必须是 JSON 对象。">构建变量 JSON</FieldLabel>}>
            <JsonEditor label="构建变量 JSON" rows={9} value={form.variablesText} onChange={(value) => patch("variablesText", value)} />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="键为组件 ID，值须符合 ComponentSource。">组件覆盖 JSON</FieldLabel>}>
            <JsonEditor
              label="组件覆盖 JSON"
              rows={13}
              value={form.componentOverridesText}
              onChange={(value) => patch("componentOverridesText", value)}
            />
          </Form.Item>
          <Form.Item label={<FieldLabel tip="键为组件 ID，值为独立组件版本。">组件版本 JSON</FieldLabel>}>
            <JsonEditor
              label="组件版本 JSON"
              rows={8}
              value={form.componentVersionsText}
              onChange={(value) => patch("componentVersionsText", value)}
            />
          </Form.Item>
        </Drawer>
      </Form>
    </div>
  );
}
