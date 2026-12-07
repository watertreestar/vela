import { useEffect, useMemo, useState } from "react";
import { Alert, Badge, Button, Form, Input, Select, Space, Spin, Switch, Tag, Typography, message } from "antd";
import { CheckCircleOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import {
  getGitLabProviderSettings,
  listSecretReferences,
  testGitLabProviderSettings,
  updateGitLabProviderSettings,
} from "../lib/api";
import type { GitLabProviderSettings, JSONObject, SecretReference } from "../types/vela";
import { InlineNotice } from "./InlineNotice";
import "./gitlab-provider-settings-panel.css";

const { Text, Title } = Typography;

export interface GitLabProviderSettingsPanelProps {
  canManage?: boolean;
  onApplied?: () => void;
}

interface ProviderTestReadiness {
  status: string;
  message?: string;
  latencyMillis?: number;
}

const initial: GitLabProviderSettings = {
  enabled: false,
  id: "default",
  name: "GitLab",
  baseUrl: "",
  credentialType: "service-account-pat",
  username: "",
  secretRef: "",
  allowedProjects: [],
  readinessProject: "",
  registryUsername: "",
  registryScheme: "",
  webhookUrl: "",
  webhookSecretRef: "",
  webhookManagementSecretRef: "",
};

const credentialOptions = [
  { value: "service-account-pat", label: "服务账号访问令牌（跨群组推荐）" },
  { value: "group-access-token", label: "群组访问令牌（单群组推荐）" },
  { value: "project-access-token", label: "项目访问令牌（仅单项目）" },
  { value: "deploy-token", label: "部署令牌（Deploy Token，下载场景）" },
  { value: "ci-job-token", label: "CI 任务令牌（仅 CI 生命周期）" },
  { value: "private-token", label: "私人访问令牌（兼容模式）" },
];

function readinessType(status: string): "success" | "warning" | "error" {
  if (status === "ready") return "success";
  if (status === "degraded") return "warning";
  return "error";
}

function toProviderTestReadiness(result: JSONObject): ProviderTestReadiness {
  return {
    status: typeof result.status === "string" ? result.status : "",
    message: typeof result.message === "string" ? result.message : undefined,
    latencyMillis: typeof result.latencyMillis === "number" ? result.latencyMillis : undefined,
  };
}

function errorTitle(error: unknown): string {
  if (error instanceof Error && error.message) return error.message;
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string" && error.message) {
    return error.message;
  }
  return String(error);
}

function errorCode(error: unknown): string | null {
  if (error && typeof error === "object" && "code" in error && typeof error.code === "string" && error.code) {
    return error.code;
  }
  return null;
}

export function GitLabProviderSettingsPanel({ canManage = false, onApplied }: GitLabProviderSettingsPanelProps) {
  const [notice, holder] = message.useMessage();
  const [settings, setSettings] = useState<GitLabProviderSettings>(initial);
  const [applied, setApplied] = useState<GitLabProviderSettings>(initial);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const [allowlist, setAllowlist] = useState<string>("");
  const [loading, setLoading] = useState<boolean>(true);
  const [testing, setTesting] = useState<boolean>(false);
  const [saving, setSaving] = useState<boolean>(false);
  const [readiness, setReadiness] = useState<ProviderTestReadiness | null>(null);
  const [error, setError] = useState<unknown>("");

  const secretOptions = useMemo(
    () =>
      references
        .filter((item) => item.status === "enabled")
        .map((item) => ({ value: item.secretRef, label: `${item.name} · ${item.secretRef}` })),
    [references],
  );

  async function load(): Promise<void> {
    setLoading(true);
    setError("");
    try {
      const [current, refs] = await Promise.all([getGitLabProviderSettings(), listSecretReferences()]);
      const effective: GitLabProviderSettings = { ...initial, ...current };
      setSettings(effective);
      setApplied(effective);
      setReferences(refs || []);
      setAllowlist((effective.allowedProjects || []).join("\n"));
      setReadiness(null);
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  function patch<K extends keyof GitLabProviderSettings>(key: K, value: GitLabProviderSettings[K]): void {
    setSettings((current) => ({ ...current, [key]: value }));
    setReadiness(null);
  }

  function payload(): Partial<GitLabProviderSettings> {
    const next: GitLabProviderSettings = {
      ...settings,
      allowedProjects: allowlist.split(/[\n,]/).map((item) => item.trim()).filter(Boolean),
    };
    delete next.origin;
    delete next.updatedAt;
    return next;
  }

  function valid(): boolean {
    if (!settings.enabled) return true;
    if (!settings.id.trim() || !settings.baseUrl.trim() || !settings.secretRef) return false;
    if (settings.credentialType === "deploy-token" && !(settings.username || "").trim()) return false;
    const webhookValues = [settings.webhookUrl, settings.webhookSecretRef, settings.webhookManagementSecretRef];
    return webhookValues.every(Boolean) || webhookValues.every((value) => !value);
  }

  function useCurrentWebhookUrl(): void {
    patch("webhookUrl", `${window.location.origin}/api/integrations/gitlab/events/${settings.id.trim() || "default"}`);
  }

  async function testConnection(): Promise<void> {
    setTesting(true);
    setError("");
    setReadiness(null);
    try {
      const result = toProviderTestReadiness(await testGitLabProviderSettings(payload()));
      setReadiness(result);
      if (["ready", "degraded"].includes(result.status)) notice.success("GitLab 身份和项目目录访问验证通过");
      else notice.warning(result.message || "GitLab 代码源尚未就绪");
    } catch (cause) {
      setError(cause);
    } finally {
      setTesting(false);
    }
  }

  async function save(): Promise<void> {
    setSaving(true);
    setError("");
    try {
      const result = await updateGitLabProviderSettings(payload());
      const effective: GitLabProviderSettings = { ...initial, ...result };
      setSettings(effective);
      setApplied(effective);
      setAllowlist((effective.allowedProjects || []).join("\n"));
      notice.success("GitLab 代码源已热切换，项目列表将使用新凭据");
      onApplied?.();
    } catch (cause) {
      setError(cause);
    } finally {
      setSaving(false);
    }
  }

  if (loading) {
    return (
      <div className="gitlab-provider-loading">
        <Spin />
        <Text type="secondary">加载 GitLab 代码源配置</Text>
      </div>
    );
  }

  return (
    <section className="gitlab-provider-settings" aria-labelledby="gitlab-provider-settings-title">
      {holder}
      <header className="gitlab-provider-settings-heading">
        <div>
          <Title id="gitlab-provider-settings-title" level={2}>代码源接入</Title>
          <Text type="secondary">配置一次组织级访问凭据，后续组件和项目中心可直接选用有权限的仓库。</Text>
        </div>
        <Space>
          <Button aria-label="刷新代码源配置" icon={<ReloadOutlined aria-hidden="true" />} onClick={load}>刷新</Button>
          <Button aria-label="测试目录访问" disabled={!canManage || !valid()} loading={testing} icon={<CheckCircleOutlined aria-hidden="true" />} onClick={testConnection}>测试目录访问</Button>
          <Button aria-label="保存并应用" type="primary" disabled={!canManage || !valid()} loading={saving} icon={<SaveOutlined aria-hidden="true" />} onClick={save}>保存并应用</Button>
        </Space>
      </header>
      <div className="gitlab-provider-summary">
        <div>
          <Badge status={applied.enabled ? "success" : "default"} />
          <span>运行状态</span>
          <strong>{applied.enabled ? "已启用" : "未启用"}</strong>
        </div>
        <div>
          <span>代码源</span>
          <strong>{applied.name || applied.id}</strong>
        </div>
        <div>
          <span>项目边界</span>
          <strong>{applied.allowedProjects?.length ? `${applied.allowedProjects.length} 条白名单规则` : "凭据可见的全部项目"}</strong>
        </div>
        <div>
          <span>Webhook 托管</span>
          <strong>{applied.webhookUrl ? "已配置" : "未配置"}</strong>
        </div>
        <Tag color={applied.origin === "managed" ? "success" : "warning"}>
          {applied.origin === "managed" ? "控制面托管" : "启动配置兜底"}
        </Tag>
        {!canManage && <Tag>当前为只读视图</Tag>}
      </div>
      {Boolean(error) && (
        <InlineNotice
          title={errorTitle(error)}
          code={errorCode(error)}
          onClose={() => setError("")}
        />
      )}
      <Form layout="vertical" disabled={!canManage} className="gitlab-provider-form">
        <div className="gitlab-provider-switch">
          <span>
            <strong>启用 GitLab 代码源</strong>
            <small>关闭后不再出现在组件来源和项目中心选项中</small>
          </span>
          <Switch
            aria-label="启用 GitLab 代码源"
            checked={settings.enabled}
            onChange={(value) => patch("enabled", value)}
          />
        </div>
        {settings.enabled && (
          <>
            <div className="gitlab-provider-grid">
              <Form.Item required label="代码源标识（ID）">
                <Input aria-label="代码源标识" value={settings.id} onChange={(event) => patch("id", event.target.value)} placeholder="corp-gitlab" />
              </Form.Item>
              <Form.Item required label="显示名称">
                <Input aria-label="代码源显示名称" value={settings.name} onChange={(event) => patch("name", event.target.value)} placeholder="公司 GitLab" />
              </Form.Item>
              <Form.Item required label="GitLab 服务地址">
                <Input aria-label="GitLab 服务地址" value={settings.baseUrl} onChange={(event) => patch("baseUrl", event.target.value)} placeholder="https://gitlab.example.com" />
              </Form.Item>
              <Form.Item required label="凭据类型">
                <Select<string> aria-label="GitLab 凭据类型" value={settings.credentialType} onChange={(value) => patch("credentialType", value)} options={credentialOptions} />
              </Form.Item>
              {settings.credentialType === "deploy-token" && (
                <Form.Item required label="部署令牌用户名">
                  <Input aria-label="部署令牌用户名" value={settings.username} onChange={(event) => patch("username", event.target.value)} />
                </Form.Item>
              )}
              <Form.Item required label="令牌密钥引用">
                <Select<string> aria-label="GitLab 令牌密钥引用" showSearch optionFilterProp="label" value={settings.secretRef || undefined} onChange={(value) => patch("secretRef", value)} options={secretOptions} placeholder="选择已启用的密钥引用" />
              </Form.Item>
              <Form.Item label="镜像仓库用户名" extra="拉取容器镜像时使用；服务账号通常填写其 GitLab 用户名。">
                <Input aria-label="镜像仓库用户名" value={settings.registryUsername} onChange={(event) => patch("registryUsername", event.target.value)} placeholder="可选" />
              </Form.Item>
              <Form.Item label="连通性测试项目（可选）" extra="留空时通过项目目录接口验证令牌，不强制要求指定测试项目。">
                <Input aria-label="连通性测试项目" value={settings.readinessProject} onChange={(event) => patch("readinessProject", event.target.value)} placeholder="可选：group/project 或数字 ID" />
              </Form.Item>
            </div>
            <Form.Item label="允许接入的项目白名单" extra="每行一个项目 ID、group/project 或 group/*。留空表示允许选择当前令牌可见的全部项目。">
              <Input.TextArea
                aria-label="允许接入的项目白名单"
                rows={3}
                value={allowlist}
                onChange={(event) => {
                  setAllowlist(event.target.value);
                  setReadiness(null);
                }}
                placeholder={"platform/*\nshared/components"}
              />
            </Form.Item>
            <div className="gitlab-provider-subsection">
              <div className="gitlab-provider-subsection-heading">
                <div>
                  <Title level={3}>Webhook 自动托管</Title>
                  <Text type="secondary">配置后可在项目列表中由 Vela 自动创建、修复或删除流水线 Webhook。</Text>
                </div>
                <Button type="link" onClick={useCurrentWebhookUrl}>使用当前控制台地址</Button>
              </div>
              <div className="gitlab-provider-grid">
                <Form.Item className="is-wide" label="Vela Webhook 回调地址" extra="必须是外部 GitLab 服务可访问的 HTTPS 地址，路径中的代码源标识必须与上方一致。">
                  <Input
                    aria-label="Vela Webhook 回调地址"
                    value={settings.webhookUrl}
                    onChange={(event) => patch("webhookUrl", event.target.value)}
                    placeholder={`https://vela.example.com/api/integrations/gitlab/events/${settings.id || "corp-gitlab"}`}
                  />
                </Form.Item>
                <Form.Item label="回调校验密钥引用" extra="独立随机密钥，GitLab 回调时用于校验签名头；不得复用任何 API 令牌。">
                  <Select<string>
                    aria-label="GitLab Webhook 校验密钥引用"
                    allowClear
                    showSearch
                    optionFilterProp="label"
                    value={settings.webhookSecretRef || undefined}
                    onChange={(value?: string) => patch("webhookSecretRef", value || "")}
                    options={secretOptions}
                    placeholder="选择回调校验密钥引用"
                  />
                </Form.Item>
                <Form.Item label="Webhook 管理凭据引用" extra="用于自动配置项目 Webhook，需具备 API 权限和目标项目维护者权限；建议与只读代码源令牌分离。">
                  <Select<string>
                    aria-label="GitLab Webhook 管理凭据引用"
                    allowClear
                    showSearch
                    optionFilterProp="label"
                    value={settings.webhookManagementSecretRef || undefined}
                    onChange={(value?: string) => patch("webhookManagementSecretRef", value || "")}
                    options={secretOptions}
                    placeholder="选择具备 API 权限的令牌引用"
                  />
                </Form.Item>
              </div>
            </div>
          </>
        )}
      </Form>
      {readiness && (
        <Alert
          type={readinessType(readiness.status)}
          showIcon
          message={
            readiness.status === "ready"
              ? "代码源可用"
              : readiness.status === "degraded"
                ? "代码源可用但需要迁移"
                : "代码源尚未就绪"
          }
          description={
            <Space wrap>
              <Text>{readiness.message || "身份认证和项目目录访问成功。"}</Text>
              {typeof readiness.latencyMillis === "number" && readiness.latencyMillis >= 0 && (
                <Tag>{readiness.latencyMillis} ms</Tag>
              )}
            </Space>
          }
        />
      )}
    </section>
  );
}
