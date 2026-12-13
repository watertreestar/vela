import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Checkbox, Collapse, Form, Input, InputNumber, Segmented, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { DeleteOutlined, PlusOutlined, UploadOutlined } from "@ant-design/icons";
import { SUPPORTED_TARGETS } from "../lib/productDraftValidation";
import { formatTargetLabel } from "../lib/statusLabels";
import type { JSONObject, Product, TargetConfig, WindowsInstallerMetadata } from "../types/vela";
import { InlineNotice } from "./InlineNotice";

const { Text } = Typography;

const LINUX_RUNTIME_OPTIONS = [
  { value: "docker-compose", label: "docker-compose（容器编排）" },
  { value: "docker", label: "docker（单机容器）" },
  { value: "systemd", label: "systemd（原生系统服务）" },
];

export interface ManifestRuntimeDefaultsEditorProps {
  parsedManifest: Product;
  disabled?: boolean;
  onPatchManifest: (updater: (current: Product) => Product) => void;
}

export function ManifestRuntimeDefaultsEditor({
  parsedManifest,
  disabled,
  onPatchManifest,
}: ManifestRuntimeDefaultsEditorProps) {
  const [newModuleKey, setNewModuleKey] = useState("");
  const rootConfig = (parsedManifest.config || {}) as JSONObject;
  const portsConfig = ((rootConfig.ports as JSONObject | undefined) || {}) as JSONObject;
  const customerConfig = ((rootConfig.customer as JSONObject | undefined) || {}) as JSONObject;
  const databaseConfig = ((rootConfig.database as JSONObject | undefined) || {}) as JSONObject;
  const modulesConfig = ((rootConfig.modules as Record<string, boolean> | undefined) || {}) as Record<string, boolean>;

  const patchRootConfig = (section: string, key: string, value: unknown) => {
    onPatchManifest((current) => {
      const nextConfig: JSONObject = { ...(current.config || {}) };
      const sectionObj: JSONObject = { ...((nextConfig[section] as JSONObject | undefined) || {}) };
      if (value === undefined || value === "") {
        delete sectionObj[key];
      } else {
        sectionObj[key] = value;
      }
      if (Object.keys(sectionObj).length === 0) {
        delete nextConfig[section];
      } else {
        nextConfig[section] = sectionObj;
      }
      return { ...current, config: nextConfig };
    });
  };

  const toggleModuleDefault = (name: string, enabled: boolean) => {
    onPatchManifest((current) => {
      const nextConfig: JSONObject = { ...(current.config || {}) };
      const nextModules: Record<string, boolean> = {
        ...((nextConfig.modules as Record<string, boolean> | undefined) || {}),
        [name]: enabled,
      };
      nextConfig.modules = nextModules;
      return { ...current, config: nextConfig };
    });
  };

  const removeModuleDefault = (name: string) => {
    onPatchManifest((current) => {
      const nextConfig: JSONObject = { ...(current.config || {}) };
      const nextModules: Record<string, boolean> = {
        ...((nextConfig.modules as Record<string, boolean> | undefined) || {}),
      };
      delete nextModules[name];
      if (Object.keys(nextModules).length === 0) delete nextConfig.modules;
      else nextConfig.modules = nextModules;
      return { ...current, config: nextConfig };
    });
  };

  const addModuleDefault = () => {
    const key = newModuleKey.trim();
    if (!key) return;
    toggleModuleDefault(key, true);
    setNewModuleKey("");
  };

  const moduleEntries = Object.entries(modulesConfig);

  return (
    <Collapse
      size="small"
      items={[
        {
          key: "defaults",
          label: "默认运行时配置（端口 / 客户 / 密码策略 / 功能模块）",
          children: (
            <Space direction="vertical" size={12} style={{ width: "100%" }}>
              <Text type="secondary">
                以下为所有构建的默认变量值；发起构建或按环境/客户做覆盖配置时可按需覆写。
              </Text>
              <div className="vela-form-grid">
                <Form.Item label="默认 Web 端口" extra="供模板变量 {{ports.web}} 使用，范围 1~65535。">
                  <InputNumber
                    aria-label="默认 Web 端口"
                    min={1}
                    max={65535}
                    placeholder="例如 8080"
                    style={{ width: "100%" }}
                    disabled={disabled}
                    value={typeof portsConfig.web === "number" ? portsConfig.web : undefined}
                    onChange={(value) => patchRootConfig("ports", "web", value ?? undefined)}
                  />
                </Form.Item>
                <Form.Item label="默认密码策略" extra="供 {{database.passwordPolicy}} 模板变量引用。">
                  <Select
                    aria-label="默认密码策略"
                    allowClear
                    disabled={disabled}
                    placeholder="未设置"
                    value={typeof databaseConfig.passwordPolicy === "string" ? databaseConfig.passwordPolicy : undefined}
                    onChange={(value: string | undefined) => patchRootConfig("database", "passwordPolicy", value)}
                    options={[
                      { value: "standard", label: "标准（Standard）" },
                      { value: "strong", label: "高强度（Strong）" },
                    ]}
                  />
                </Form.Item>
                <Form.Item label="默认客户名称（可选）">
                  <Input
                    aria-label="默认客户名称"
                    placeholder="例如 Default Customer"
                    disabled={disabled}
                    value={typeof customerConfig.name === "string" ? customerConfig.name : ""}
                    onChange={(event) => patchRootConfig("customer", "name", event.target.value)}
                  />
                </Form.Item>
                <Form.Item label="默认授权类型（可选）">
                  <Input
                    aria-label="默认授权类型"
                    disabled={disabled}
                    placeholder="例如 community / enterprise"
                    value={typeof customerConfig.license === "string" ? customerConfig.license : ""}
                    onChange={(event) => patchRootConfig("customer", "license", event.target.value)}
                  />
                </Form.Item>
              </div>
              <div>
                <Text type="secondary">默认功能模块开关（可与工作负载的「模块条件」联动）</Text>
                <Space wrap size={12} style={{ display: "flex", marginTop: 8 }}>
                  {moduleEntries.map(([name, enabled]) => (
                    <Space key={name} size={6}>
                      <Switch
                        size="small"
                        aria-label={`默认模块 ${name}`}
                        disabled={disabled}
                        checked={Boolean(enabled)}
                        onChange={(checked) => toggleModuleDefault(name, checked)}
                      />
                      <span>{name}</span>
                      {!disabled && (
                        <Button
                          size="small"
                          type="text"
                          danger
                          icon={<DeleteOutlined />}
                          aria-label={`移除默认模块 ${name}`}
                          onClick={() => removeModuleDefault(name)}
                        />
                      )}
                    </Space>
                  ))}
                  {!disabled && (
                    <Space size={6}>
                      <Input
                        size="small"
                        aria-label="新增默认模块名称"
                        placeholder="模块名，如 map"
                        value={newModuleKey}
                        onChange={(event) => setNewModuleKey(event.target.value)}
                        onPressEnter={addModuleDefault}
                        style={{ width: 140 }}
                      />
                      <Button size="small" icon={<PlusOutlined />} disabled={!newModuleKey.trim()} onClick={addModuleDefault}>
                        新增模块
                      </Button>
                    </Space>
                  )}
                </Space>
              </div>
            </Space>
          ),
        },
      ]}
    />
  );
}

export interface ManifestTargetAndDefaultsEditorProps {
  targets: string[];
  parsedManifest: Product;
  disabled?: boolean;
  activeTarget?: string;
  onActiveTargetChange?: (target: string) => void;
  onToggleTarget?: (target: string, enabled: boolean) => void;
  stashedTargets?: Record<string, TargetConfig>;
  showRuntimeDefaults?: boolean;
  onPatchManifest: (updater: (current: Product) => Product) => void;
  onPatchTarget: (target: string, patch: Partial<TargetConfig>) => void;
  onUploadIcon?: (file: File) => Promise<{ id: string; fileName?: string }>;
}

interface TemplateDraft {
  outFile: string;
  tplPath: string;
}

function targetTabLabel(target: string): string {
  if (target === "linux") return "Linux 安装包 (.tar.gz)";
  if (target === "windows") return "Windows 安装包 (.exe)";
  return formatTargetLabel(target);
}

function countWindowsMetaFields(meta?: WindowsInstallerMetadata): number {
  if (!meta) return 0;
  return Object.values(meta).filter((val) => typeof val === "string" && val.trim() !== "").length;
}

export function ManifestTargetAndDefaultsEditor({
  targets,
  parsedManifest,
  disabled,
  activeTarget,
  onActiveTargetChange,
  onToggleTarget,
  stashedTargets,
  showRuntimeDefaults = true,
  onPatchManifest,
  onPatchTarget,
  onUploadIcon,
}: ManifestTargetAndDefaultsEditorProps) {
  const [templateDrafts, setTemplateDrafts] = useState<Record<string, TemplateDraft>>({});
  const [internalActiveTarget, setInternalActiveTarget] = useState<string>(targets[0] || "linux");
  const [iconUploading, setIconUploading] = useState(false);
  const [iconUploadError, setIconUploadError] = useState("");
  const iconFileInputRef = useRef<HTMLInputElement | null>(null);

  const currentTarget = useMemo(() => {
    const preferred = activeTarget ?? internalActiveTarget;
    if (preferred && targets.includes(preferred)) return preferred;
    return targets[0] || "";
  }, [activeTarget, internalActiveTarget, targets]);

  useEffect(() => {
    if (targets.length > 0 && !targets.includes(internalActiveTarget)) {
      setInternalActiveTarget(targets[0]);
    }
  }, [targets, internalActiveTarget]);

  const selectTarget = (next: string) => {
    setInternalActiveTarget(next);
    onActiveTargetChange?.(next);
  };

  const patchWindowsMetadata = (existing: WindowsInstallerMetadata | undefined, patch: Partial<WindowsInstallerMetadata>) => {
    const next: WindowsInstallerMetadata = { ...(existing || {}), ...patch };
    for (const [k, v] of Object.entries(next) as Array<[keyof WindowsInstallerMetadata, string | undefined]>) {
      if (!v || !v.trim()) delete next[k];
    }
    onPatchTarget("windows", {
      installerMetadata: Object.keys(next).length > 0 ? next : undefined,
    });
  };

  const handleIconFileSelected = async (file: File | undefined, existing: WindowsInstallerMetadata | undefined) => {
    if (!file || !onUploadIcon) return;
    if (!file.name.toLowerCase().endsWith(".ico")) {
      setIconUploadError("仅支持上传 Windows .ico 图标文件");
      return;
    }
    setIconUploadError("");
    setIconUploading(true);
    try {
      const uploaded = await onUploadIcon(file);
      patchWindowsMetadata(existing, { iconUploadId: uploaded.id });
    } catch (err) {
      setIconUploadError(err instanceof Error ? err.message : "图标上传失败");
    } finally {
      setIconUploading(false);
    }
  };

  const updateTemplate = (target: string, existing: Record<string, string>, outFile: string, tplPath: string) => {
    const next = { ...existing, [outFile]: tplPath };
    onPatchTarget(target, { templates: next });
  };

  const removeTemplate = (target: string, existing: Record<string, string>, outFile: string) => {
    const next = { ...existing };
    delete next[outFile];
    onPatchTarget(target, { templates: next });
  };

  const addTemplate = (target: string, existing: Record<string, string>) => {
    const draft = templateDrafts[target] || { outFile: "", tplPath: "" };
    const outFile = draft.outFile.trim();
    const tplPath = draft.tplPath.trim();
    if (!outFile || !tplPath) return;
    onPatchTarget(target, { templates: { ...existing, [outFile]: tplPath } });
    setTemplateDrafts((prev) => ({ ...prev, [target]: { outFile: "", tplPath: "" } }));
  };

  const productIdHint = parsedManifest.id?.trim() || "app";
  const sampleVersion = parsedManifest.versions?.find((v) => v.trim()) || "1.0.0";
  const stashedNames = Object.keys(stashedTargets || {}).filter((t) => !targets.includes(t));

  const targetMissingRequired = (target: string): boolean => {
    const cfg = parsedManifest.targetConfig?.[target];
    return !cfg?.installDir?.trim() || !cfg?.packageName?.trim();
  };

  const renderActiveTargetPane = (target: string) => {
    const cfg = parsedManifest.targetConfig?.[target] || {};
    const modeKey = target === "windows" ? "installer" : "runtime";
    const modeValue = String((cfg.config || {})[modeKey] || "");
    const templatesMap = cfg.templates || {};
    const templateEntries = Object.entries(templatesMap);
    const draft = templateDrafts[target] || { outFile: "", tplPath: "" };
    const windowsMetaCount = target === "windows" ? countWindowsMetaFields(cfg.installerMetadata) : 0;

    const runtimeOptions =
      modeValue && !LINUX_RUNTIME_OPTIONS.some((item) => item.value === modeValue)
        ? [...LINUX_RUNTIME_OPTIONS, { value: modeValue, label: modeValue }]
        : LINUX_RUNTIME_OPTIONS;

    const packagePrefixPreview =
      cfg.packageName?.trim() ||
      (target === "windows" ? `${productIdHint}-windows-x64-setup` : `${productIdHint}-linux-x86_64`);

    return (
      <section key={target} className="vela-target-pane" aria-label={`目标平台 ${target}`}>
        <div className="vela-target-pane-head">
          <div>
            <Text strong>
              {target === "windows"
                ? "Windows 安装向导配置"
                : target === "linux"
                  ? "Linux 离线安装包配置"
                  : `${formatTargetLabel(target)} 打包配置`}
            </Text>
            <div className="vela-target-pane-sub">
              <Text type="secondary">
                {target === "windows"
                  ? "设置默认安装路径、产物命名与安装器引擎；品牌元数据、图标与历史模板均为选填。"
                  : "设置默认部署目录、产物命名与重装保留目录；常规配置文件请在保存后前往「配置文件」页签维护。"}
              </Text>
            </div>
          </div>
          <Tag>{formatTargetLabel(target)}</Tag>
        </div>

        <div className="vela-form-grid">
          <Form.Item
            label="默认安装目录"
            required
            validateStatus={!cfg.installDir?.trim() ? "warning" : undefined}
            extra={
              target === "windows"
                ? `Windows 安装向导默认目标目录，例如 C:\\Program Files\\${productIdHint}`
                : `目标 Linux 主机部署与解压根目录，例如 /opt/${productIdHint}`
            }
          >
            <Input
              aria-label={`${target} 默认安装目录`}
              disabled={disabled}
              placeholder={target === "windows" ? `C:\\Program Files\\${productIdHint}` : `/opt/${productIdHint}`}
              value={cfg.installDir || ""}
              onChange={(event) => onPatchTarget(target, { installDir: event.target.value })}
            />
          </Form.Item>

          <Form.Item
            label="安装包前缀"
            required
            validateStatus={!cfg.packageName?.trim() ? "warning" : undefined}
            extra={
              target === "windows"
                ? `最终产物文件名示例：${packagePrefixPreview}-${sampleVersion}.exe`
                : `最终产物文件名示例：${packagePrefixPreview}-${sampleVersion}.tar.gz`
            }
          >
            <Input
              aria-label={`${target} 安装包前缀`}
              disabled={disabled}
              placeholder={target === "windows" ? `${productIdHint}-windows-x64-setup` : `${productIdHint}-linux-x86_64`}
              value={cfg.packageName || ""}
              onChange={(event) => onPatchTarget(target, { packageName: event.target.value })}
            />
          </Form.Item>

          {target === "windows" && (
            <Form.Item
              className="is-wide"
              label="安装器类型"
              required
              extra="未在「配置文件」页签自定义 setup.iss / setup.nsi 时，将按此引擎自动生成标准安装脚本。"
            >
              <Select
                aria-label="windows 安装器类型"
                disabled={disabled}
                value={modeValue.toLowerCase() === "nsis" ? "nsis" : "inno"}
                options={[
                  { value: "inno", label: "Inno Setup（默认）" },
                  { value: "nsis", label: "NSIS（makensis）" },
                ]}
                onChange={(value) =>
                  onPatchTarget(target, {
                    config: { ...(cfg.config || {}), installer: value },
                  })
                }
              />
            </Form.Item>
          )}

          {target === "linux" && (
            <Form.Item
              className="is-wide"
              label="受保护目录（安装不覆盖、默认跳过备份）"
              extra={<Text type="secondary">留空默认保护 data 与 logs；重装时保留已有目录内容，默认安装前备份跳过这些运行数据目录。</Text>}
            >
              <Select
                mode="tags"
                aria-label="linux 受保护目录"
                disabled={disabled}
                tokenSeparators={[","]}
                placeholder="默认：data, logs（输入目录相对路径后回车）"
                value={cfg.preservePaths || []}
                onChange={(values) => {
                  const cleaned = values.map((v) => v.trim()).filter(Boolean);
                  onPatchTarget("linux", { preservePaths: cleaned.length > 0 ? cleaned : undefined });
                }}
              />
            </Form.Item>
          )}
        </div>

        <Space direction="vertical" size={8} style={{ width: "100%" }}>
          {target === "windows" && (
            <Collapse
              ghost
              size="small"
              items={[
                {
                  key: "win-meta",
                  label: (
                    <Space size={8}>
                      <Text strong>安装包元数据与图标</Text>
                      <Text type="secondary">{windowsMetaCount > 0 ? `已填 ${windowsMetaCount} 项` : "选填，留空使用产品默认信息"}</Text>
                    </Space>
                  ),
                  children: (
                    <div className="vela-form-grid">
                      <Form.Item label="应用名称">
                        <Input
                          size="small"
                          aria-label="windows 应用名称"
                          disabled={disabled}
                          placeholder={parsedManifest.name || "默认使用产品名称"}
                          value={cfg.installerMetadata?.appName || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { appName: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="应用标识（App ID）">
                        <Input
                          size="small"
                          aria-label="windows 应用标识"
                          disabled={disabled}
                          placeholder={parsedManifest.id || "默认使用产品 ID"}
                          value={cfg.installerMetadata?.appId || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { appId: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="发布者">
                        <Input
                          size="small"
                          aria-label="windows 发布者"
                          disabled={disabled}
                          placeholder="如：示例科技有限公司"
                          value={cfg.installerMetadata?.publisher || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { publisher: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="官网地址">
                        <Input
                          size="small"
                          aria-label="windows 官网地址"
                          disabled={disabled}
                          placeholder="https://example.com"
                          value={cfg.installerMetadata?.publisherUrl || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { publisherUrl: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="版权声明">
                        <Input
                          size="small"
                          aria-label="windows 版权声明"
                          disabled={disabled}
                          placeholder="Copyright (c) 2026"
                          value={cfg.installerMetadata?.copyright || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { copyright: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="安装包描述">
                        <Input
                          size="small"
                          aria-label="windows 安装包描述"
                          disabled={disabled}
                          placeholder="文件属性中的产品描述"
                          value={cfg.installerMetadata?.description || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { description: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="许可协议文件（包内相对路径）">
                        <Input
                          size="small"
                          aria-label="windows 许可协议文件"
                          disabled={disabled}
                          placeholder="docs/LICENSE.txt"
                          value={cfg.installerMetadata?.licenseFile || ""}
                          onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { licenseFile: event.target.value })}
                        />
                      </Form.Item>
                      <Form.Item label="安装包图标（.ico）">
                        <Space direction="vertical" size={6} style={{ width: "100%" }}>
                          <Space size={6} wrap>
                            {onUploadIcon && !disabled && (
                              <>
                                <input
                                  ref={iconFileInputRef}
                                  type="file"
                                  accept=".ico"
                                  aria-label="上传 windows 图标文件"
                                  style={{ display: "none" }}
                                  onChange={(event) => {
                                    const file = event.target.files?.[0];
                                    void handleIconFileSelected(file, cfg.installerMetadata);
                                    event.target.value = "";
                                  }}
                                />
                                <Button
                                  size="small"
                                  icon={<UploadOutlined />}
                                  loading={iconUploading}
                                  onClick={() => iconFileInputRef.current?.click()}
                                >
                                  上传 .ico 图标
                                </Button>
                              </>
                            )}
                            {cfg.installerMetadata?.iconUploadId && (
                              <Tag
                                closable={!disabled}
                                onClose={() => patchWindowsMetadata(cfg.installerMetadata, { iconUploadId: "" })}
                              >
                                已上传：{cfg.installerMetadata.iconUploadId}
                              </Tag>
                            )}
                          </Space>
                          {iconUploadError && <Text type="danger">{iconUploadError}</Text>}
                          <Input
                            size="small"
                            aria-label="windows 包内图标路径"
                            disabled={disabled}
                            placeholder="或填写包内相对路径，如 assets/app.ico"
                            value={cfg.installerMetadata?.iconPath || ""}
                            onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { iconPath: event.target.value })}
                          />
                        </Space>
                      </Form.Item>
                    </div>
                  ),
                },
              ]}
            />
          )}

          <Collapse
            ghost
            size="small"
            items={[
              {
                key: `${target}-advanced`,
                label: (
                  <Space size={8}>
                    <Text strong>高级与兼容设置</Text>
                    <Text type="secondary">
                      {target === "windows"
                        ? templateEntries.length
                          ? `已配 ${templateEntries.length} 项磁盘模板`
                          : "历史磁盘模板映射（通常留空即可）"
                        : templateEntries.length
                          ? `运行方式 · 已配 ${templateEntries.length} 项磁盘模板`
                          : "运行方式与历史磁盘模板映射（通常留空即可）"}
                    </Text>
                  </Space>
                ),
                children: (
                  <Space direction="vertical" size={12} style={{ width: "100%" }}>
                    <Text type="secondary">
                      {target === "windows"
                        ? "未配置 setup.iss / setup.nsi 时将自动生成标准安装脚本；如需定制，建议保存后在「配置文件」页签在线维护。以下仅保留历史服务端磁盘模板兜底。"
                        : "常规配置文件建议保存后在「配置文件」页签在线维护；以下仅用于补充元信息或兼容历史服务端磁盘模板兜底。"}
                    </Text>
                    {target !== "windows" && (
                      <Form.Item
                        label="运行方式（可选）"
                        extra="产品级运行方式说明；实际容器或 systemd 编排由「工作负载」步骤决定。"
                        style={{ marginBottom: 4 }}
                      >
                        <Select
                          aria-label={`${target} 运行方式`}
                          allowClear
                          disabled={disabled}
                          placeholder="可选，如 docker-compose"
                          value={modeValue || undefined}
                          options={runtimeOptions}
                          onChange={(value: string | undefined) => {
                            const nextConfig = { ...(cfg.config || {}) };
                            if (value) nextConfig[modeKey] = value;
                            else delete nextConfig[modeKey];
                            onPatchTarget(target, { config: nextConfig });
                          }}
                        />
                      </Form.Item>
                    )}
                    <div className="vela-target-templates">
                      <Text strong>磁盘打包模板映射（输出文件 → 服务端模板相对路径）</Text>
                      <Space direction="vertical" size={6} style={{ width: "100%", marginTop: 6 }}>
                        {templateEntries.length ? (
                          templateEntries.map(([outFile, tplPath]) => (
                            <Space key={outFile} size={6} style={{ width: "100%", display: "flex" }}>
                              <Input
                                size="small"
                                aria-label={`${target} 模板输出 ${outFile}`}
                                value={outFile}
                                disabled
                                style={{ width: 180 }}
                              />
                              <Input
                                size="small"
                                aria-label={`${target} 模板路径 ${outFile}`}
                                value={tplPath}
                                disabled={disabled}
                                onChange={(event) => updateTemplate(target, templatesMap, outFile, event.target.value)}
                                style={{ flex: 1 }}
                              />
                              <Button
                                size="small"
                                danger
                                icon={<DeleteOutlined />}
                                aria-label={`删除 ${target} 模板 ${outFile}`}
                                disabled={disabled}
                                onClick={() => removeTemplate(target, templatesMap, outFile)}
                              />
                            </Space>
                          ))
                        ) : (
                          <Text type="secondary">尚未配置历史磁盘模板映射（推荐直接使用「配置文件」页签在线管理）</Text>
                        )}
                        {!disabled && (
                          <Space size={6} style={{ width: "100%", display: "flex" }}>
                            <Input
                              size="small"
                              aria-label={`${target} 新增模板输出文件`}
                              placeholder={target === "windows" ? "setup.iss" : "docker-compose.yml"}
                              value={draft.outFile}
                              onChange={(event) =>
                                setTemplateDrafts((prev) => ({
                                  ...prev,
                                  [target]: { ...draft, outFile: event.target.value },
                                }))
                              }
                              style={{ width: 180 }}
                            />
                            <Input
                              size="small"
                              aria-label={`${target} 新增模板源路径`}
                              placeholder={target === "windows" ? "windows/setup.iss" : "linux/compose.template.yml"}
                              value={draft.tplPath}
                              onChange={(event) =>
                                setTemplateDrafts((prev) => ({
                                  ...prev,
                                  [target]: { ...draft, tplPath: event.target.value },
                                }))
                              }
                              style={{ flex: 1 }}
                            />
                            <Button
                              size="small"
                              icon={<PlusOutlined />}
                              aria-label={`添加 ${target} 打包模板`}
                              disabled={!draft.outFile.trim() || !draft.tplPath.trim()}
                              onClick={() => addTemplate(target, templatesMap)}
                            >
                              添加
                            </Button>
                          </Space>
                        )}
                      </Space>
                    </div>
                  </Space>
                ),
              },
            ]}
          />
        </Space>
      </section>
    );
  };

  return (
    <Space direction="vertical" size={14} style={{ width: "100%" }}>
      {onToggleTarget && (
        <div className="vela-target-selector-bar">
          <div className="vela-target-selector-head">
            <Text strong>启用的目标平台</Text>
            <Text type="secondary">
              至少保留 1 个平台；取消勾选将在保存前暂存配置，误点重新勾选可立即恢复。
            </Text>
          </div>
          <Space wrap size={16}>
            {SUPPORTED_TARGETS.map((target) => {
              const checked = targets.includes(target);
              const isLastEnabled = checked && targets.length <= 1;
              return (
                <Tooltip key={target} title={isLastEnabled ? "产品至少需保留一个目标平台" : undefined}>
                  <Checkbox
                    aria-label={`启用平台 ${formatTargetLabel(target)}`}
                    checked={checked}
                    disabled={disabled || isLastEnabled}
                    onChange={(event) => onToggleTarget(target, event.target.checked)}
                  >
                    {targetTabLabel(target)}
                  </Checkbox>
                </Tooltip>
              );
            })}
          </Space>
          {stashedNames.length > 0 && (
            <Text type="secondary">
              已暂存停用平台：{stashedNames.map((t) => formatTargetLabel(t)).join("、")}（保存后移除，保存前重新勾选即可恢复）
            </Text>
          )}
        </div>
      )}

      {targets.length > 1 && (
        <div className="vela-target-switcher">
          <Segmented
            aria-label="切换编辑目标平台"
            value={currentTarget}
            onChange={(value) => selectTarget(String(value))}
            options={targets.map((target) => ({
              value: target,
              label: (
                <Space size={6}>
                  <span>{targetTabLabel(target)}</span>
                  {targetMissingRequired(target) && <Tag color="warning">待补全</Tag>}
                </Space>
              ),
            }))}
          />
          <Text type="secondary">每次专注配置一个平台，切换时改动自动保留在草稿中。</Text>
        </div>
      )}

      {currentTarget ? (
        renderActiveTargetPane(currentTarget)
      ) : (
        <InlineNotice
          inline
          tone="warning"
          title="尚未启用任何目标平台"
          detail="请至少勾选 Linux 或 Windows 其中一个目标平台，再填写安装目录与安装包前缀。"
        />
      )}

      {showRuntimeDefaults && (
        <ManifestRuntimeDefaultsEditor
          parsedManifest={parsedManifest}
          disabled={disabled}
          onPatchManifest={onPatchManifest}
        />
      )}
    </Space>
  );
}
