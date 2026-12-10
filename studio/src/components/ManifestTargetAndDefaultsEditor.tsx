import { useRef, useState } from "react";
import { Button, Collapse, Form, Input, InputNumber, Select, Space, Switch, Tag, Typography } from "antd";
import { DeleteOutlined, PlusOutlined, UploadOutlined } from "@ant-design/icons";
import type { JSONObject, Product, TargetConfig, WindowsInstallerMetadata } from "../types/vela";
import { formatTargetLabel } from "../lib/statusLabels";

const { Text } = Typography;

export interface ManifestTargetAndDefaultsEditorProps {
  targets: string[];
  parsedManifest: Product;
  disabled?: boolean;
  onPatchManifest: (updater: (current: Product) => Product) => void;
  onPatchTarget: (target: string, patch: Partial<TargetConfig>) => void;
  onUploadIcon?: (file: File) => Promise<{ id: string; fileName?: string }>;
}

interface TemplateDraft {
  outFile: string;
  tplPath: string;
}

export function ManifestTargetAndDefaultsEditor({
  targets,
  parsedManifest,
  disabled,
  onPatchManifest,
  onPatchTarget,
  onUploadIcon,
}: ManifestTargetAndDefaultsEditorProps) {
  const [templateDrafts, setTemplateDrafts] = useState<Record<string, TemplateDraft>>({});
  const [newModuleKey, setNewModuleKey] = useState("");
  const [iconUploading, setIconUploading] = useState(false);
  const [iconUploadError, setIconUploadError] = useState("");
  const iconFileInputRef = useRef<HTMLInputElement | null>(null);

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

  const moduleEntries = Object.entries(modulesConfig);

  return (
    <Space direction="vertical" size={16} style={{ width: "100%" }}>
      <div className="vela-target-grid">
        {targets.map((target) => {
          const cfg = parsedManifest.targetConfig?.[target] || {};
          const modeKey = target === "windows" ? "installer" : "runtime";
          const modeLabel = target === "windows" ? "安装器类型" : "运行方式";
          const modeValue = String((cfg.config || {})[modeKey] || "");
          const templatesMap = cfg.templates || {};
          const templateEntries = Object.entries(templatesMap);
          const draft = templateDrafts[target] || { outFile: "", tplPath: "" };

          return (
            <section key={target} className="vela-target-pane" aria-label={`目标平台 ${target}`}>
              <div className="vela-target-pane-head">
                <Text strong>{target === "windows" ? "Windows 安装包" : target === "linux" ? "Linux 安装包" : formatTargetLabel(target)}</Text>
                <Tag>{formatTargetLabel(target)}</Tag>
              </div>
              <Form.Item label="默认安装目录">
                <Input
                  aria-label={`${target} 默认安装目录`}
                  value={cfg.installDir || ""}
                  onChange={(event) => onPatchTarget(target, { installDir: event.target.value })}
                />
              </Form.Item>
              <Form.Item label="安装包前缀">
                <Input
                  aria-label={`${target} 安装包前缀`}
                  value={cfg.packageName || ""}
                  onChange={(event) => onPatchTarget(target, { packageName: event.target.value })}
                />
              </Form.Item>
              <Form.Item label={modeLabel}>
                {target === "windows" ? (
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
                ) : (
                  <Input
                    aria-label={`${target} ${modeLabel}`}
                    value={modeValue}
                    onChange={(event) =>
                      onPatchTarget(target, {
                        config: { ...(cfg.config || {}), [modeKey]: event.target.value },
                      })
                    }
                  />
                )}
              </Form.Item>
              {target === "linux" && (
                <Form.Item
                  label="受保护目录（安装不覆盖、默认跳过备份）"
                  extra={<Text type="secondary">留空默认保护 data 与 logs；重装时保留已有目录内容</Text>}
                >
                  <Select
                    mode="tags"
                    aria-label="linux 受保护目录"
                    disabled={disabled}
                    tokenSeparators={[","]}
                    placeholder="默认：data, logs"
                    value={cfg.preservePaths || []}
                    onChange={(values) => {
                      const cleaned = values.map((v) => v.trim()).filter(Boolean);
                      onPatchTarget("linux", { preservePaths: cleaned.length > 0 ? cleaned : undefined });
                    }}
                  />
                </Form.Item>
              )}
              {target === "windows" && (
                <Collapse
                  ghost
                  size="small"
                  items={[
                    {
                      key: "win-meta",
                      label: <Text strong>安装包元数据与图标</Text>,
                      children: (
                        <Space direction="vertical" size={8} style={{ width: "100%" }}>
                          <Form.Item label="应用名称" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 应用名称"
                              disabled={disabled}
                              placeholder={parsedManifest.name || "默认使用产品名称"}
                              value={cfg.installerMetadata?.appName || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { appName: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="应用标识（App ID）" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 应用标识"
                              disabled={disabled}
                              placeholder={parsedManifest.id || "默认使用产品 ID"}
                              value={cfg.installerMetadata?.appId || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { appId: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="发布者" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 发布者"
                              disabled={disabled}
                              placeholder="如：示例科技有限公司"
                              value={cfg.installerMetadata?.publisher || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { publisher: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="官网地址" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 官网地址"
                              disabled={disabled}
                              placeholder="https://example.com"
                              value={cfg.installerMetadata?.publisherUrl || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { publisherUrl: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="版权声明" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 版权声明"
                              disabled={disabled}
                              placeholder="Copyright (c) 2026"
                              value={cfg.installerMetadata?.copyright || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { copyright: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="安装包描述" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 安装包描述"
                              disabled={disabled}
                              placeholder="文件属性中的产品描述"
                              value={cfg.installerMetadata?.description || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { description: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="许可协议文件（包内相对路径）" style={{ marginBottom: 4 }}>
                            <Input
                              size="small"
                              aria-label="windows 许可协议文件"
                              disabled={disabled}
                              placeholder="docs/LICENSE.txt"
                              value={cfg.installerMetadata?.licenseFile || ""}
                              onChange={(event) => patchWindowsMetadata(cfg.installerMetadata, { licenseFile: event.target.value })}
                            />
                          </Form.Item>
                          <Form.Item label="安装包图标（.ico）" style={{ marginBottom: 4 }}>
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
                        </Space>
                      ),
                    },
                  ]}
                />
              )}
              <div className="vela-target-templates">
                <Text type="secondary">
                  {target === "windows"
                    ? "打包模板映射（未配置 setup.iss / setup.nsi 时自动生成，亦可在「配置文件」页签在线定制）"
                    : "打包模板映射（输出文件 → 模板相对路径）"}
                </Text>
                <Space direction="vertical" size={6} style={{ width: "100%", marginTop: 6 }}>
                  {templateEntries.length ? (
                    templateEntries.map(([outFile, tplPath]) => (
                      <Space key={outFile} size={6} style={{ width: "100%", display: "flex" }}>
                        <Input
                          size="small"
                          aria-label={`${target} 模板输出 ${outFile}`}
                          value={outFile}
                          disabled
                          style={{ width: 150 }}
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
                    <Text type="secondary">尚未配置打包模板</Text>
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
                        style={{ width: 150 }}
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
            </section>
          );
        })}
      </div>

      <Collapse
        size="small"
        items={[
          {
            key: "defaults",
            label: "默认运行时配置（端口 / 客户 / 密码策略 / 功能模块）",
            children: (
              <Space direction="vertical" size={12} style={{ width: "100%" }}>
                <div className="vela-form-grid">
                  <Form.Item label="默认 Web 端口">
                    <InputNumber
                      aria-label="默认 Web 端口"
                      min={1}
                      max={65535}
                      style={{ width: "100%" }}
                      disabled={disabled}
                      value={typeof portsConfig.web === "number" ? portsConfig.web : undefined}
                      onChange={(value) => patchRootConfig("ports", "web", value ?? undefined)}
                    />
                  </Form.Item>
                  <Form.Item label="默认密码策略">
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
                  <Text type="secondary">默认功能模块开关</Text>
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
    </Space>
  );
}
