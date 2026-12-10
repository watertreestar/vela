import { useState } from "react";
import { Button, Collapse, Form, Input, InputNumber, Select, Space, Switch, Tag, Typography } from "antd";
import { DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import type { JSONObject, Product, TargetConfig } from "../types/vela";
import { formatTargetLabel } from "../lib/statusLabels";

const { Text } = Typography;

export interface ManifestTargetAndDefaultsEditorProps {
  targets: string[];
  parsedManifest: Product;
  disabled?: boolean;
  onPatchManifest: (updater: (current: Product) => Product) => void;
  onPatchTarget: (target: string, patch: Partial<TargetConfig>) => void;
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
}: ManifestTargetAndDefaultsEditorProps) {
  const [templateDrafts, setTemplateDrafts] = useState<Record<string, TemplateDraft>>({});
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
                <Input
                  aria-label={`${target} ${modeLabel}`}
                  value={modeValue}
                  onChange={(event) =>
                    onPatchTarget(target, {
                      config: { ...(cfg.config || {}), [modeKey]: event.target.value },
                    })
                  }
                />
              </Form.Item>
              <div className="vela-target-templates">
                <Text type="secondary">打包模板映射（输出文件 → 模板相对路径）</Text>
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
