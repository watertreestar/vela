import { useEffect, useMemo, useState } from "react";
import { Badge, Button, Form, Input, InputNumber, Select, Space, Spin, Switch, Tag, Typography, message } from "antd";
import { InlineNotice } from "./InlineNotice";
import { CheckCircleOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import {
  discoverAuthSettings,
  getAuthSettings,
  getSecretBackendSettings,
  listSecretReferences,
  testAuthSettings,
  testSecretBackendSettings,
  updateAuthSettings,
  updateSecretBackendSettings,
} from "../lib/api";
import type { AuthSettings, SecretBackendSettings, SecretReference } from "../types/vela";
import "./artifact-storage-page.css";

const { Title, Text } = Typography;

interface SecretBackendFormState {
  backend: string;
  secretFile: string;
  envPrefix: string;
  sopsFile: string;
  sopsCommand: string;
  sopsSecretField: string;
  vaultAddr: string;
  vaultNamespace: string;
  vaultKVMount: string;
  vaultSecretField: string;
  vaultAuthMode: string;
  nomadAddr: string;
  nomadNamespace: string;
  nomadRegion: string;
  nomadVariablePathPrefix: string;
  nomadVariableItemKey: string;
  nomadAuthMode: string;
  origin?: string;
  updatedAt?: string;
}

interface SecretBackendSettingsPayload extends Partial<SecretBackendSettings> {
  testSecretRef?: string;
}

interface AuthSettingsFormState {
  enabled: boolean;
  authorizationUrl: string;
  issuer: string;
  audience: string;
  jwksUrl: string;
  tokenUrl: string;
  clientId: string;
  clientSecretRef: string;
  scope: string;
  responseType: string;
  roleClaim: string;
  subjectClaim: string;
  adminRole: string;
  operatorRole: string;
  qaRole: string;
  productRole: string;
  viewerRole: string;
  sessionHmacSecretRef: string;
  sessionTtlSeconds: number;
  sessionStore: boolean;
  bootstrapRecovery: boolean;
  origin?: string;
  updatedAt?: string;
}

const initial: SecretBackendFormState = {
  backend: "env",
  secretFile: "",
  envPrefix: "PACKAGING_SECRET_",
  sopsFile: "",
  sopsCommand: "sops",
  sopsSecretField: "value",
  vaultAddr: "",
  vaultNamespace: "",
  vaultKVMount: "secret",
  vaultSecretField: "value",
  vaultAuthMode: "bootstrap-token",
  nomadAddr: "",
  nomadNamespace: "",
  nomadRegion: "",
  nomadVariablePathPrefix: "packaging/secrets",
  nomadVariableItemKey: "value",
  nomadAuthMode: "bootstrap-token",
};

const backendLabels: Record<string, string> = {
  env: "环境变量",
  file: "受控 JSON 文件",
  sops: "SOPS 加密文件",
  vault: "HashiCorp Vault KV v2",
  nomad: "Nomad Variables",
  disabled: "禁用",
};

function getErrorMessage(error: unknown): string {
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string" && error.message) {
    return error.message;
  }
  return String(error);
}

function getErrorCode(error: unknown): string | null {
  if (error && typeof error === "object" && "code" in error && typeof error.code === "string" && error.code) {
    return error.code;
  }
  return null;
}

export interface SecuritySettingsPageProps {
  canManage?: boolean;
}

export function SecuritySettingsPage({ canManage = false }: SecuritySettingsPageProps) {
  const [notice, holder] = message.useMessage();
  const [settings, setSettings] = useState<SecretBackendFormState>(initial);
  const [applied, setApplied] = useState<SecretBackendFormState>(initial);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const [testSecretRef, setTestSecretRef] = useState("");
  const [loading, setLoading] = useState(true);
  const [testing, setTesting] = useState(false);
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<unknown>("");
  const [tested, setTested] = useState(false);
  const options = useMemo(
    () =>
      references
        .filter((item) => item.status === "enabled")
        .map((item) => ({ value: item.secretRef, label: `${item.name} · ${item.secretRef}` })),
    [references],
  );

  async function load() {
    setLoading(true);
    setError("");
    try {
      const [current, refs] = await Promise.all([getSecretBackendSettings(), listSecretReferences()]);
      const effective: SecretBackendFormState = { ...initial, ...current };
      setSettings(effective);
      setApplied(effective);
      setEditing(false);
      setReferences(refs || []);
      setTested(false);
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);

  function patch<K extends keyof SecretBackendFormState>(key: K, value: SecretBackendFormState[K]) {
    setSettings((current) => ({ ...current, [key]: value }));
    setTested(false);
  }

  function payload(): SecretBackendSettingsPayload {
    const { origin: _origin, updatedAt: _updatedAt, ...rest } = settings;
    return { ...rest, testSecretRef };
  }

  function valid(): boolean {
    if (settings.backend === "file") return Boolean(settings.secretFile.trim());
    if (settings.backend === "sops") return Boolean(settings.sopsFile.trim() && settings.sopsCommand.trim());
    if (["vault", "vault-kv2"].includes(settings.backend)) {
      return Boolean(settings.vaultAddr.trim() && settings.vaultKVMount.trim());
    }
    if (["nomad", "nomad-var", "nomad-variables"].includes(settings.backend)) {
      return Boolean(settings.nomadAddr.trim());
    }
    return true;
  }

  async function testConnection() {
    setTesting(true);
    setError("");
    setTested(false);
    try {
      const result = await testSecretBackendSettings(payload());
      setTested(true);
      notice.success(result.referenceVerified ? "后端连接和密钥引用验证通过" : "后端配置初始化通过");
    } catch (cause) {
      setError(cause);
    } finally {
      setTesting(false);
    }
  }

  async function save() {
    setSaving(true);
    setError("");
    try {
      const result = await updateSecretBackendSettings(payload());
      const effective: SecretBackendFormState = { ...initial, ...result };
      setSettings(effective);
      setApplied(effective);
      setEditing(false);
      setTested(true);
      notice.success("Secret Backend 已热切换，无需重启");
    } catch (cause) {
      setError(cause);
    } finally {
      setSaving(false);
    }
  }

  if (loading) {
    return (
      <div className="storage-loading">
        <Spin />
        <Text type="secondary">加载安全设置</Text>
      </div>
    );
  }
  const vault = ["vault", "vault-kv2"].includes(settings.backend);
  const nomad = ["nomad", "nomad-var", "nomad-variables"].includes(settings.backend);
  const appliedExternal = ["vault", "vault-kv2", "nomad", "nomad-var", "nomad-variables"].includes(applied.backend);

  return (
    <div className="storage-page">
      {holder}
      {Boolean(error) && (
        <InlineNotice
          title={getErrorMessage(error)}
          code={getErrorCode(error)}
          onClose={() => setError("")}
        />
      )}
      <section className="storage-status" aria-label="当前 Secret Backend 状态">
        <div>
          <Badge status={applied.backend === "disabled" ? "default" : "success"} />
          <span>运行后端</span>
          <strong>{backendLabels[applied.backend] || applied.backend}</strong>
        </div>
        <div>
          <span>配置来源</span>
          <strong>{applied.origin === "managed" ? "管理后台" : "启动配置"}</strong>
        </div>
        <div>
          <span>凭据边界</span>
          <strong>{appliedExternal ? "启动信任根" : "后端托管"}</strong>
        </div>
        <Button aria-label="刷新安全设置" icon={<ReloadOutlined />} onClick={() => void load()}>
          刷新
        </Button>
      </section>
      <div className="storage-layout">
        <main className="storage-editor">
          {!editing ? <>
            <div className="storage-editor-heading">
              <strong>密钥后端</strong>
              {canManage ? <Button onClick={() => setEditing(true)}>编辑密钥后端</Button> : <Tag>当前为只读视图</Tag>}
            </div>
            <Text type="secondary">{backendLabels[applied.backend] || applied.backend}</Text>
          </> : <>
            <Button disabled={saving} onClick={() => {
              setSettings(applied); setTested(false);
              setEditing(false);
            }}>取消编辑</Button>
          <div className="storage-editor-heading">
            <Space size={10} wrap>
              <Title level={2}>密钥后端</Title>
              <Tag color={applied.origin === "managed" ? "success" : "warning"}>
                {applied.origin === "managed" ? "已由控制面托管" : "启动兜底"}
              </Tag>
              {!canManage && <Tag>当前为只读视图</Tag>}
            </Space>
            <Space>
              <Button
                aria-label="测试 Secret Backend"
                disabled={!canManage || !valid()}
                loading={testing}
                icon={<CheckCircleOutlined />}
                onClick={() => void testConnection()}
              >
                测试
              </Button>
              <Button
                aria-label="保存并应用 Secret Backend"
                type="primary"
                disabled={!canManage || !valid()}
                loading={saving}
                icon={<SaveOutlined />}
                onClick={() => void save()}
              >
                保存并应用
              </Button>
            </Space>
          </div>
          <Form layout="vertical" disabled={!canManage}>
            <Form.Item label="密钥后端">
              <Select
                aria-label="密钥后端"
                value={settings.backend}
                onChange={(value: string) => patch("backend", value)}
                options={[
                  { value: "env", label: "环境变量" },
                  { value: "file", label: "受控 JSON 文件" },
                  { value: "sops", label: "SOPS 加密文件" },
                  { value: "vault", label: "HashiCorp Vault KV v2" },
                  { value: "nomad", label: "Nomad Variables" },
                  { value: "disabled", label: "禁用解析" },
                ]}
              />
            </Form.Item>
            {settings.backend === "env" && (
              <Form.Item label="环境变量前缀">
                <Input
                  aria-label="环境变量前缀"
                  value={settings.envPrefix}
                  onChange={(event) => patch("envPrefix", event.target.value)}
                />
              </Form.Item>
            )}
            {settings.backend === "file" && (
              <Form.Item required label="JSON 文件路径" extra="须位于 Conductor 启动配置允许目录内。">
                <Input
                  aria-label="JSON 文件路径"
                  value={settings.secretFile}
                  onChange={(event) => patch("secretFile", event.target.value)}
                  placeholder="/run/secrets/vela.json"
                />
              </Form.Item>
            )}
            {settings.backend === "sops" && (
              <div className="storage-form-grid">
                <Form.Item required label="SOPS 文件路径" extra="须位于 Conductor 启动配置允许目录内。">
                  <Input
                    aria-label="SOPS 文件路径"
                    value={settings.sopsFile}
                    onChange={(event) => patch("sopsFile", event.target.value)}
                  />
                </Form.Item>
                <Form.Item required label="SOPS 命令" extra="由 Conductor 启动配置托管，仅只读展示。">
                  <Input
                    aria-label="SOPS 命令"
                    value={settings.sopsCommand}
                    readOnly
                  />
                </Form.Item>
                <Form.Item label="值字段">
                  <Input
                    aria-label="SOPS 值字段"
                    value={settings.sopsSecretField}
                    onChange={(event) => patch("sopsSecretField", event.target.value)}
                  />
                </Form.Item>
              </div>
            )}
            {vault && (
              <div className="storage-form-grid">
                <Form.Item required label="Vault 地址" extra="由 Conductor 启动环境变量（VAULT_ADDR）托管，仅允许调整命名空间、挂载路径与值字段。">
                  <Input
                    aria-label="Vault 地址"
                    value={settings.vaultAddr}
                    readOnly
                    placeholder="https://vault.example.com"
                  />
                </Form.Item>
                <Form.Item label="命名空间（Namespace）">
                  <Input
                    aria-label="Vault Namespace"
                    value={settings.vaultNamespace}
                    onChange={(event) => patch("vaultNamespace", event.target.value)}
                  />
                </Form.Item>
                <Form.Item required label="KV 挂载路径（Mount）">
                  <Input
                    aria-label="Vault KV Mount"
                    value={settings.vaultKVMount}
                    onChange={(event) => patch("vaultKVMount", event.target.value)}
                  />
                </Form.Item>
                <Form.Item label="值字段">
                  <Input
                    aria-label="Vault 值字段"
                    value={settings.vaultSecretField}
                    onChange={(event) => patch("vaultSecretField", event.target.value)}
                  />
                </Form.Item>
              </div>
            )}
            {nomad && (
              <div className="storage-form-grid">
                <Form.Item required label="Nomad 地址" extra="由 Conductor 启动环境变量（NOMAD_ADDR）托管，仅允许调整命名空间、区域与变量路径。">
                  <Input
                    aria-label="Nomad 地址"
                    value={settings.nomadAddr}
                    readOnly
                    placeholder="https://nomad.example.com"
                  />
                </Form.Item>
                <Form.Item label="命名空间（Namespace）">
                  <Input
                    aria-label="Nomad Namespace"
                    value={settings.nomadNamespace}
                    onChange={(event) => patch("nomadNamespace", event.target.value)}
                  />
                </Form.Item>
                <Form.Item label="区域（Region）">
                  <Input
                    aria-label="Nomad Region"
                    value={settings.nomadRegion}
                    onChange={(event) => patch("nomadRegion", event.target.value)}
                  />
                </Form.Item>
                <Form.Item label="变量路径前缀">
                  <Input
                    aria-label="Nomad 变量路径前缀"
                    value={settings.nomadVariablePathPrefix}
                    onChange={(event) => patch("nomadVariablePathPrefix", event.target.value)}
                  />
                </Form.Item>
                <Form.Item label="值字段">
                  <Input
                    aria-label="Nomad 值字段"
                    value={settings.nomadVariableItemKey}
                    onChange={(event) => patch("nomadVariableItemKey", event.target.value)}
                  />
                </Form.Item>
              </div>
            )}
            {settings.backend !== "disabled" && (
              <Form.Item label="测试密钥引用" extra="可选；测试只确认能解析为非空值，绝不会返回值。">
                <Select
                  aria-label="测试密钥引用"
                  allowClear
                  showSearch
                  optionFilterProp="label"
                  value={testSecretRef || undefined}
                  onChange={(value?: string) => {
                    setTestSecretRef(value || "");
                    setTested(false);
                  }}
                  options={options}
                  placeholder="选择一个已启用的密钥引用"
                />
              </Form.Item>
            )}
          </Form>
          {tested && <Text type="secondary">草稿已验证；保存时服务端仍会验证全部已启用的密钥引用。</Text>}
        </>}
        </main>
      </div>
      <AuthenticationSettings canManage={canManage} references={references} />
    </div>
  );
}

const initialAuth: AuthSettingsFormState = {
  enabled: false,
  authorizationUrl: "",
  issuer: "",
  audience: "",
  jwksUrl: "",
  tokenUrl: "",
  clientId: "",
  clientSecretRef: "",
  scope: "openid profile email",
  responseType: "code",
  roleClaim: "roles",
  subjectClaim: "sub",
  adminRole: "admin",
  operatorRole: "operator",
  qaRole: "qa",
  productRole: "product",
  viewerRole: "viewer",
  sessionHmacSecretRef: "",
  sessionTtlSeconds: 3600,
  sessionStore: false,
  bootstrapRecovery: false,
};

interface AuthenticationSettingsProps {
  canManage: boolean;
  references: SecretReference[];
}

function AuthenticationSettings({ canManage, references }: AuthenticationSettingsProps) {
  const [notice, holder] = message.useMessage();
  const [settings, setSettings] = useState<AuthSettingsFormState>(initialAuth);
  const [applied, setApplied] = useState<AuthSettingsFormState>(initialAuth);
  const [loading, setLoading] = useState(true);
  const [testing, setTesting] = useState(false);
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [discovering, setDiscovering] = useState(false);
  const [error, setError] = useState<unknown>("");
  const [tested, setTested] = useState(false);
  const options = useMemo(
    () =>
      references
        .filter((item) => item.status === "enabled")
        .map((item) => ({ value: item.secretRef, label: `${item.name} · ${item.secretRef}` })),
    [references],
  );

  async function load() {
    setLoading(true);
    setError("");
    try {
      const current = await getAuthSettings();
      const effective: AuthSettingsFormState = { ...initialAuth, ...current };
      setSettings(effective);
      setApplied(effective);
      setEditing(false);
      setTested(false);
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);

  function patch<K extends keyof AuthSettingsFormState>(key: K, value: AuthSettingsFormState[K]) {
    setSettings((current) => ({ ...current, [key]: value }));
    setTested(false);
  }

  function payload(): Partial<AuthSettings> {
    const {
      origin: _origin,
      updatedAt: _updatedAt,
      bootstrapRecovery: _bootstrapRecovery,
      ...next
    } = settings;
    return next;
  }

  function valid(): boolean {
    if (!settings.enabled) return true;
    const oidcFields = [settings.issuer, settings.audience, settings.jwksUrl];
    return settings.bootstrapRecovery || oidcFields.every((value) => String(value || "").trim());
  }

  async function testProvider() {
    setTesting(true);
    setError("");
    setTested(false);
    try {
      await testAuthSettings(payload());
      setTested(true);
      notice.success("认证配置和 JWKS 验证通过");
    } catch (cause) {
      setError(cause);
    } finally {
      setTesting(false);
    }
  }

  async function discoverProvider() {
    setDiscovering(true);
    setError("");
    setTested(false);
    try {
      const discovered = await discoverAuthSettings(settings.issuer);
      setSettings((current) => ({
        ...current,
        ...(typeof discovered.issuer === "string" ? { issuer: discovered.issuer } : {}),
        ...(typeof discovered.authorizationUrl === "string" ? { authorizationUrl: discovered.authorizationUrl } : {}),
        ...(typeof discovered.tokenUrl === "string" ? { tokenUrl: discovered.tokenUrl } : {}),
        ...(typeof discovered.jwksUrl === "string" ? { jwksUrl: discovered.jwksUrl } : {}),
      }));
      notice.success("已从 Issuer 读取 OIDC 端点，请继续测试后再保存");
    } catch (cause) {
      setError(cause);
    } finally {
      setDiscovering(false);
    }
  }

  async function save() {
    setSaving(true);
    setError("");
    try {
      const result = await updateAuthSettings(payload());
      const effective: AuthSettingsFormState = { ...initialAuth, ...result };
      setSettings(effective);
      setApplied(effective);
      setEditing(false);
      setTested(true);
      notice.success("认证与会话策略已热切换");
    } catch (cause) {
      setError(cause);
    } finally {
      setSaving(false);
    }
  }

  if (loading) {
    return (
      <div className="storage-loading">
        <Spin />
        <Text type="secondary">加载认证设置</Text>
      </div>
    );
  }

  return (
    <div className="storage-layout" aria-label="认证与会话设置">
      {holder}
      <main className="storage-editor">
        {Boolean(error) && (
          <InlineNotice
            title={getErrorMessage(error)}
            code={getErrorCode(error)}
            onClose={() => setError("")}
          />
        )}
        {!editing ? <>
            <div className="storage-editor-heading">
              <strong>单点登录（OIDC）</strong>
              {canManage ? <Button onClick={() => setEditing(true)}>编辑认证配置</Button> : <Tag>当前为只读视图</Tag>}
            </div>
            <Text type="secondary">{applied.enabled ? "已启用" : "未启用"} · {applied.issuer || "未设置发行方"}</Text>
          </> : <>
            <Button disabled={saving} onClick={() => {
              setSettings(applied); setTested(false);
              setEditing(false);
            }}>取消编辑</Button>
          <div className="storage-editor-heading">
          <Space direction="vertical" size={2}>
            <Space size={8} wrap>
              <Title level={2}>单点登录（OIDC）</Title>
              <Tag color={applied.bootstrapRecovery ? "warning" : "success"}>
                {applied.bootstrapRecovery ? "启动恢复通道可用" : "托管认证"}
              </Tag>
              {!canManage && <Tag>当前为只读视图</Tag>}
            </Space>
            <Text type="secondary">
              标准 OpenID Connect（可选，兼容 Keycloak / Authentik / Dex / Okta / Entra ID / GitLab）；内置账号始终可独立登录。
            </Text>
          </Space>
          <Space wrap>
            <Button
              aria-label="发现 OIDC 配置"
              disabled={!canManage || !String(settings.issuer || "").trim()}
              loading={discovering}
              onClick={() => void discoverProvider()}
            >
              从 Issuer 发现
            </Button>
            <Button
              aria-label="测试认证配置"
              disabled={!canManage || !valid()}
              loading={testing}
              icon={<CheckCircleOutlined />}
              onClick={() => void testProvider()}
            >
              测试
            </Button>
            <Button
              aria-label="保存并应用认证配置"
              type="primary"
              disabled={!canManage || !valid()}
              loading={saving}
              icon={<SaveOutlined />}
              onClick={() => void save()}
            >
              保存并应用
            </Button>
          </Space>
        </div>
        <Form layout="vertical" disabled={!canManage}>
          <div className="storage-switches">
            <label>
              <span>
                <strong>启用 API 认证</strong>
                <small>关闭时所有请求视为管理员，仅适合本地开发</small>
              </span>
              <Switch aria-label="启用 API 认证" checked={settings.enabled} onChange={(value) => patch("enabled", value)} />
            </label>
            <label>
              <span>
                <strong>持久会话撤销</strong>
                <small>在数据库记录和撤销平台会话</small>
              </span>
              <Switch
                aria-label="持久会话撤销"
                checked={settings.sessionStore}
                onChange={(value) => patch("sessionStore", value)}
              />
            </label>
          </div>
          <div className="storage-form-grid">
            <Form.Item label="授权地址（Authorization URL）">
              <Input
                aria-label="OIDC Authorization URL"
                value={settings.authorizationUrl}
                onChange={(event) => patch("authorizationUrl", event.target.value)}
                placeholder="https://idp.example.com/oauth2/authorize"
              />
            </Form.Item>
            <Form.Item label="签发方（Issuer）">
              <Input
                aria-label="OIDC Issuer"
                value={settings.issuer}
                onChange={(event) => patch("issuer", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="受众（Audience）">
              <Input
                aria-label="OIDC Audience"
                value={settings.audience}
                onChange={(event) => patch("audience", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="公钥地址（JWKS URL）">
              <Input
                aria-label="OIDC JWKS URL"
                value={settings.jwksUrl}
                onChange={(event) => patch("jwksUrl", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="令牌地址（Token URL）">
              <Input
                aria-label="OIDC Token URL"
                value={settings.tokenUrl}
                onChange={(event) => patch("tokenUrl", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="客户端 ID（Client ID）">
              <Input
                aria-label="OIDC Client ID"
                value={settings.clientId}
                onChange={(event) => patch("clientId", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="客户端密钥引用">
              <Select
                aria-label="OIDC Client Secret 引用"
                allowClear
                showSearch
                optionFilterProp="label"
                value={settings.clientSecretRef || undefined}
                onChange={(value?: string) => patch("clientSecretRef", value || "")}
                options={options}
              />
            </Form.Item>
            <Form.Item label="会话签名密钥引用">
              <Select
                aria-label="Session HMAC 引用"
                allowClear
                showSearch
                optionFilterProp="label"
                value={settings.sessionHmacSecretRef || undefined}
                onChange={(value?: string) => patch("sessionHmacSecretRef", value || "")}
                options={options}
              />
            </Form.Item>
            <Form.Item label="授权范围（Scope）">
              <Input
                aria-label="OIDC Scope"
                value={settings.scope}
                onChange={(event) => patch("scope", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="登录响应模式">
              <Select
                aria-label="OIDC 响应模式"
                value={settings.responseType}
                onChange={(value: string) => patch("responseType", value)}
                options={[
                  { value: "code", label: "Authorization Code + PKCE" },
                  { value: "token", label: "Bearer Token（兼容）" },
                ]}
              />
            </Form.Item>
            <Form.Item label="会话有效期（秒）">
              <InputNumber
                aria-label="会话有效期（秒）"
                min={300}
                max={86400}
                value={settings.sessionTtlSeconds}
                onChange={(value) => patch("sessionTtlSeconds", Number(value) || 3600)}
              />
            </Form.Item>
          </div>
          <div className="storage-form-grid">
            <Form.Item label="角色 Claim">
              <Input
                aria-label="OIDC 角色 Claim"
                value={settings.roleClaim}
                onChange={(event) => patch("roleClaim", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="Subject Claim">
              <Input
                aria-label="OIDC Subject Claim"
                value={settings.subjectClaim}
                onChange={(event) => patch("subjectClaim", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="管理员角色值">
              <Input
                aria-label="OIDC 管理员角色值"
                value={settings.adminRole}
                onChange={(event) => patch("adminRole", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="操作员角色值">
              <Input
                aria-label="OIDC 操作员角色值"
                value={settings.operatorRole}
                onChange={(event) => patch("operatorRole", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="测试角色值">
              <Input aria-label="OIDC 测试角色值" value={settings.qaRole} onChange={(event) => patch("qaRole", event.target.value)} />
            </Form.Item>
            <Form.Item label="产品角色值">
              <Input aria-label="OIDC 产品角色值" value={settings.productRole} onChange={(event) => patch("productRole", event.target.value)} />
            </Form.Item>
            <Form.Item label="只读角色值">
              <Input
                aria-label="OIDC 只读角色值"
                value={settings.viewerRole}
                onChange={(event) => patch("viewerRole", event.target.value)}
              />
            </Form.Item>
          </div>
        </Form>
        {tested && <Text type="secondary">认证草稿已验证；保存后新请求立即使用新策略。</Text>}
      </>}
        </main>
    </div>
  );
}
