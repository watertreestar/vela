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
  { value: "service-account-pat", label: "服务账号 Personal Access Token（跨 Group 推荐）" },
  { value: "group-access-token", label: "Group Access Token（单 Group 推荐）" },
  { value: "project-access-token", label: "Project Access Token（仅单项目）" },
  { value: "deploy-token", label: "Deploy Token（下载场景）" },
  { value: "ci-job-token", label: "CI_JOB_TOKEN（仅 CI 生命周期）" },
  { value: "private-token", label: "兼容 PRIVATE-TOKEN" },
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
      else notice.warning(result.message || "GitLab Provider 尚未就绪");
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
      notice.success("GitLab Provider 已热切换，项目下拉将使用新身份");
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
        <Text type="secondary">加载 GitLab Provider 配置</Text>
      </div>
    );
  }

  return (
    <section className="gitlab-provider-settings" aria-labelledby="gitlab-provider-settings-title">
      {holder}
      <header className="gitlab-provider-settings-heading">
        <div>
          <Title id="gitlab-provider-settings-title" level={2}>Provider 接入</Title>
          <Text type="secondary">登记一次组织级身份，Workload 再从有权访问的项目中选择。</Text>
        </div>
        <Space>
          <Button aria-label="刷新 Provider 配置" icon={<ReloadOutlined />} onClick={load}>刷新</Button>
          <Button aria-label="测试目录访问" disabled={!canManage || !valid()} loading={testing} icon={<CheckCircleOutlined />} onClick={testConnection}>测试目录访问</Button>
          <Button aria-label="保存并应用" type="primary" disabled={!canManage || !valid()} loading={saving} icon={<SaveOutlined />} onClick={save}>保存并应用</Button>
        </Space>
      </header>
      <div className="gitlab-provider-summary">
        <div>
          <Badge status={applied.enabled ? "success" : "default"} />
          <span>运行状态</span>
          <strong>{applied.enabled ? "已启用" : "未启用"}</strong>
        </div>
        <div>
          <span>Provider</span>
          <strong>{applied.name || applied.id}</strong>
        </div>
        <div>
          <span>项目边界</span>
          <strong>{applied.allowedProjects?.length ? `${applied.allowedProjects.length} 条 allowlist` : "凭证可见项目"}</strong>
        </div>
        <div>
          <span>Webhook 托管</span>
          <strong>{applied.webhookUrl ? "已配置" : "未配置"}</strong>
        </div>
        <Tag color={applied.origin === "managed" ? "success" : "warning"}>
          {applied.origin === "managed" ? "控制面托管" : "启动配置兜底"}
        </Tag>
      </div>
      {!canManage && (
        <Alert
          type="info"
          showIcon
          message="当前为只读视图"
          description="只有管理员可以测试或修改 Provider；项目选择仍可正常使用。"
        />
      )}
      {Boolean(error) && (
        <Alert
          closable
          onClose={() => setError("")}
          type="error"
          showIcon
          message={errorTitle(error)}
          description={errorCode(error)}
        />
      )}
      <Form layout="vertical" disabled={!canManage} className="gitlab-provider-form">
        <div className="gitlab-provider-switch">
          <span>
            <strong>启用 GitLab Provider</strong>
            <small>关闭后不再出现在 Workload 来源选择中</small>
          </span>
          <Switch
            aria-label="启用 GitLab Provider"
            checked={settings.enabled}
            onChange={(value) => patch("enabled", value)}
          />
        </div>
        {settings.enabled && (
          <>
            <div className="gitlab-provider-grid">
              <Form.Item required label="Provider ID">
                <Input aria-label="Provider ID" value={settings.id} onChange={(event) => patch("id", event.target.value)} placeholder="corp-gitlab" />
              </Form.Item>
              <Form.Item required label="显示名称">
                <Input aria-label="Provider 显示名称" value={settings.name} onChange={(event) => patch("name", event.target.value)} placeholder="公司 GitLab" />
              </Form.Item>
              <Form.Item required label="GitLab Base URL">
                <Input aria-label="GitLab Base URL" value={settings.baseUrl} onChange={(event) => patch("baseUrl", event.target.value)} placeholder="https://gitlab.example.com" />
              </Form.Item>
              <Form.Item required label="凭证类型">
                <Select<string> aria-label="GitLab 凭证类型" value={settings.credentialType} onChange={(value) => patch("credentialType", value)} options={credentialOptions} />
              </Form.Item>
              {settings.credentialType === "deploy-token" && (
                <Form.Item required label="Deploy Token 用户名">
                  <Input aria-label="Deploy Token 用户名" value={settings.username} onChange={(event) => patch("username", event.target.value)} />
                </Form.Item>
              )}
              <Form.Item required label="Token 密钥引用">
                <Select<string> aria-label="GitLab Token 密钥引用" showSearch optionFilterProp="label" value={settings.secretRef || undefined} onChange={(value) => patch("secretRef", value)} options={secretOptions} placeholder="选择已启用的密钥引用" />
              </Form.Item>
              <Form.Item label="Registry 用户名" extra="拉取容器镜像时使用；服务账号通常填写其 GitLab 用户名。">
                <Input aria-label="GitLab Registry 用户名" value={settings.registryUsername} onChange={(event) => patch("registryUsername", event.target.value)} placeholder="可选" />
              </Form.Item>
              <Form.Item label="Readiness 项目" extra="可选。留空时通过项目目录 API 验证 Token，不再要求固定测试项目。">
                <Input aria-label="GitLab Readiness 项目" value={settings.readinessProject} onChange={(event) => patch("readinessProject", event.target.value)} placeholder="可选：group/project 或数字 ID" />
              </Form.Item>
            </div>
            <Form.Item label="项目 allowlist" extra="每行一个数字 ID、group/project 或 group/*。留空表示允许选择该 Token 本身可见的全部项目。">
              <Input.TextArea
                aria-label="GitLab 项目 allowlist"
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
                  <Text type="secondary">配置后可在项目列表中由 Vela 创建、修复或删除 Pipeline Webhook。</Text>
                </div>
                <Button type="link" onClick={useCurrentWebhookUrl}>使用当前控制台地址</Button>
              </div>
              <div className="gitlab-provider-grid">
                <Form.Item className="is-wide" label="Vela Webhook URL" extra="必须是外部 GitLab Server 可访问的 HTTPS 地址，路径中的 Provider ID 必须与上方一致。">
                  <Input
                    aria-label="Vela Webhook URL"
                    value={settings.webhookUrl}
                    onChange={(event) => patch("webhookUrl", event.target.value)}
                    placeholder={`https://vela.example.com/api/integrations/gitlab/events/${settings.id || "corp-gitlab"}`}
                  />
                </Form.Item>
                <Form.Item label="回调校验密钥引用" extra="独立随机 secret，GitLab 回调时用于 X-Gitlab-Token；不得复用任何 API token。">
                  <Select<string>
                    aria-label="GitLab Webhook 校验密钥引用"
                    allowClear
                    showSearch
                    optionFilterProp="label"
                    value={settings.webhookSecretRef || undefined}
                    onChange={(value?: string) => patch("webhookSecretRef", value || "")}
                    options={secretOptions}
                    placeholder="选择 Webhook secret 引用"
                  />
                </Form.Item>
                <Form.Item label="Webhook 管理凭据引用" extra="用于调用 GitLab Project Hooks API，需要 api scope 和目标项目 Maintainer 权限；建议与只读 Provider token 分离。">
                  <Select<string>
                    aria-label="GitLab Webhook 管理凭据引用"
                    allowClear
                    showSearch
                    optionFilterProp="label"
                    value={settings.webhookManagementSecretRef || undefined}
                    onChange={(value?: string) => patch("webhookManagementSecretRef", value || "")}
                    options={secretOptions}
                    placeholder="选择具备 api 权限的 token 引用"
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
              ? "Provider 可用"
              : readiness.status === "degraded"
                ? "Provider 可用但需要迁移"
                : "Provider 尚未就绪"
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
