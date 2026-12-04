import { useEffect, useMemo, useState } from "react";
import { Alert, Badge, Button, Form, Input, InputNumber, Select, Space, Spin, Switch, Tag, Typography, message } from "antd";
import { CheckCircleOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import {
  getArtifactStorageSettings,
  listSecretReferences,
  testArtifactStorageSettings,
  updateArtifactStorageSettings,
  getComponentStorageSettings,
  testComponentStorageSettings,
  updateComponentStorageSettings,
} from "../lib/api";
import type { ArtifactStorageSettings, JSONObject, SecretReference } from "../types/vela";
import "./artifact-storage-page.css";

const { Title, Text } = Typography;

interface ArtifactStorageFormState {
  backend: string;
  endpoint: string;
  bucket: string;
  repository: string;
  authMode: string;
  username: string;
  secretRef: string;
  allowedPrefix: string;
  publicUrl: string;
  region: string;
  useSSL: boolean;
  forcePathStyle: boolean;
  autoCreateBucket: boolean;
  credentialMode: string;
  accessKeySecretRef: string;
  secretKeySecretRef: string;
  sessionTokenSecretRef: string;
  archiveRetentionMode: string;
  archiveRetentionDays: number;
  archiveLegalHold: boolean;
  origin?: string;
  updatedAt?: string;
}

interface StorageTestState extends JSONObject {
  status?: string;
}

const initial: ArtifactStorageFormState = {
  backend: "local",
  endpoint: "",
  bucket: "",
  repository: "",
  authMode: "basic",
  username: "",
  secretRef: "",
  allowedPrefix: "",
  publicUrl: "",
  region: "",
  useSSL: true,
  forcePathStyle: false,
  autoCreateBucket: false,
  credentialMode: "secret-refs",
  accessKeySecretRef: "",
  secretKeySecretRef: "",
  sessionTokenSecretRef: "",
  archiveRetentionMode: "",
  archiveRetentionDays: 0,
  archiveLegalHold: false,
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

export interface ArtifactStoragePageProps {
  canManage?: boolean;
  input?: boolean;
}

export function ArtifactStoragePage({ canManage = false, input = false }: ArtifactStoragePageProps) {
  const [notice, holder] = message.useMessage();
  const [settings, setSettings] = useState<ArtifactStorageFormState>(initial);
  const [applied, setApplied] = useState<ArtifactStorageFormState>(initial);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const [loading, setLoading] = useState(true);
  const [testing, setTesting] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<unknown>("");
  const [testState, setTestState] = useState<StorageTestState | null>(null);
  const isS3 = settings.backend === "s3";
  const isAstrum = settings.backend === "astrum";
  const options = useMemo(() => references.filter((item) => item.status === "enabled").map((item) => ({ value: item.secretRef, label: `${item.name} · ${item.secretRef}` })), [references]);

  async function load() {
    setLoading(true);
    setError("");
    try {
      const [current, refs] = await Promise.all([input ? getComponentStorageSettings() : getArtifactStorageSettings(), listSecretReferences()]);
      const effective: ArtifactStorageFormState = { ...initial, ...(input ? { backend: "" } : {}), ...current };
      setSettings(effective);
      setApplied(effective);
      setReferences(refs || []);
      setTestState(null);
    } catch (cause) {
      setError(cause);
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    void load();
  }, []);

  function patch<K extends keyof ArtifactStorageFormState>(key: K, value: ArtifactStorageFormState[K]) {
    setSettings((current) => ({ ...current, [key]: value }));
    setTestState(null);
  }

  function payload(): Partial<ArtifactStorageSettings> {
    const { origin: _origin, updatedAt: _updatedAt, ...settingsPayload } = settings;
    const next = settings.backend === "astrum"
      ? { ...settingsPayload, bucket: "", publicUrl: "", region: "", credentialMode: "", accessKeySecretRef: "", secretKeySecretRef: "", sessionTokenSecretRef: "", autoCreateBucket: false }
      : { ...settingsPayload, repository: "", authMode: "", username: "", secretRef: "" };
    return input ? { ...next, publicUrl: "", autoCreateBucket: false, archiveRetentionMode: "", archiveRetentionDays: 0, archiveLegalHold: false } : next;
  }

  function valid(): boolean {
    if (isAstrum) return Boolean(settings.endpoint.trim() && settings.repository.trim() && settings.secretRef && (settings.authMode === "bearer" || (settings.authMode === "basic" && settings.username.trim())) && !settings.archiveRetentionMode && !settings.archiveRetentionDays && !settings.archiveLegalHold);
    if (!isS3) return true;
    if (!settings.endpoint.trim() || !settings.bucket.trim()) return false;
    if (Boolean(settings.archiveRetentionMode) !== (Number(settings.archiveRetentionDays) > 0)) return false;
    if (settings.credentialMode === "secret-refs") {
      return Boolean(settings.accessKeySecretRef && settings.secretKeySecretRef);
    }
    return ["iam", "bootstrap"].includes(settings.credentialMode);
  }

  async function testConnection() {
    setTesting(true);
    setError("");
    setTestState(null);
    try {
      const result = (await (input ? testComponentStorageSettings(payload()) : testArtifactStorageSettings(payload()))) as StorageTestState;
      setTestState(result);
      if (result.status === "bucket_missing") notice.warning("连接可用；保存配置时将创建 bucket");
      else notice.success(input ? "输入仓库访问验证通过，未执行写入" : isAstrum ? "Astrum 仓库访问验证通过" : "存储连接与 bucket 访问验证通过");
    } catch (cause) {
      setError(cause);
      setTestState({ status: "failed" });
    } finally {
      setTesting(false);
    }
  }

  async function save() {
    setSaving(true);
    setError("");
    try {
      const result = await (input ? updateComponentStorageSettings(payload()) : updateArtifactStorageSettings(payload()));
      const effective: ArtifactStorageFormState = { ...initial, ...result };
      setSettings(effective);
      setApplied(effective);
      setTestState({ status: "ready" });
      notice.success("制品存储已热切换，无需重启");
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
        <Text type="secondary">加载制品存储配置</Text>
      </div>
    );
  }

  return (
    <div className="storage-page">
      {holder}
      {Boolean(error) && (
        <Alert
          closable
          onClose={() => setError("")}
          type="error"
          showIcon
          message={getErrorMessage(error)}
          description={getErrorCode(error)}
        />
      )}
      <section className="storage-status" aria-label="当前制品存储状态">
        <div>
          <Badge status={testState?.status === "failed" ? "error" : "default"} />
          <span>运行后端</span>
          <strong>{applied.backend === "astrum" ? "Astrum raw" : applied.backend === "s3" ? "S3-compatible" : input ? "未启用" : "本地文件"}</strong>
        </div>
        <div>
          <span>配置来源</span>
          <strong>{applied.origin === "managed" ? "管理后台" : "启动配置"}</strong>
        </div>
        <div>
          <span>凭据方式</span>
          <strong>
            {applied.backend === "astrum"
              ? `${applied.authMode === "bearer" ? "Bearer" : "Basic"} 密钥引用`
              : !applied.backend || applied.backend === "local"
                ? "不需要"
                : applied.credentialMode === "iam" ? "工作负载身份" : applied.credentialMode === "secret-refs" ? "密钥引用" : "启动环境"}
          </strong>
        </div>
        <div>
          <span>归档保护</span>
          <strong>
            {applied.archiveRetentionMode
              ? `${applied.archiveRetentionMode} · ${applied.archiveRetentionDays} 天`
              : applied.archiveLegalHold
                ? "Legal Hold"
                : "未启用 WORM"}
          </strong>
        </div>
        <Button aria-label="刷新" icon={<ReloadOutlined />} onClick={() => void load()}>
          刷新
        </Button>
      </section>
      <div className="storage-layout">
        <aside className="storage-guidance">
          <Title level={2}>{input ? "组件输入存储" : "制品输出存储"}</Title>
          <Text>{input ? "输入连接与凭据独立配置，不复用输出存储。" : "保存后立即生效，Product Manifest 继续只引用逻辑来源。"}</Text>
          <div className="storage-boundary">
            <strong>配置边界</strong>
            <ul>
              <li>页面只保存连接、策略和密钥引用。</li>
              <li>Basic 密码、Bearer Token 与 S3 密钥均不在页面输入。</li>
              <li>Runner 不接收对象存储凭据。</li>
            </ul>
          </div>
          <Tag color={applied.origin === "managed" ? "success" : "warning"}>
            {applied.origin === "managed" ? "已由控制面托管" : "仍使用启动兜底"}
          </Tag>
        </aside>
        <main className="storage-editor">
          <div className="storage-editor-heading">
            <div>
              <Title level={2}>连接配置</Title>
              <Text type="secondary">S3-compatible 或 Astrum raw；Astrum 不支持 WORM。</Text>
            </div>
            <Space>
              <Button
                aria-label="测试连接"
                disabled={!canManage || !valid()}
                loading={testing}
                icon={<CheckCircleOutlined />}
                onClick={() => void testConnection()}
              >
                测试连接
              </Button>
              <Button
                aria-label="保存并应用"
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
          {!canManage && (
            <Alert type="info" showIcon message="当前为只读视图" description="只有管理员可以测试、保存和热切换制品存储。" />
          )}
          <Form layout="vertical" disabled={!canManage}>
            <Form.Item label="存储后端">
              <Select
                aria-label="存储后端"
                value={settings.backend}
                onChange={(value: string) => patch("backend", value)}
                options={[
                  { value: "s3", label: "S3-compatible 对象存储" },
                  { value: "astrum", label: "Astrum raw" },
                  input ? { value: "", label: "未启用" } : { value: "local", label: "本地文件（仅开发）" },
                ]}
              />
            </Form.Item>
            {isAstrum && <>
              <Alert type="warning" message="Astrum raw 不支持 WORM / Object Lock" description="已有保留策略不会自动清除；请先在 S3 中关闭保留期和 Legal Hold。" />
              <Form.Item required label="Astrum Endpoint"><Input aria-label="Astrum Endpoint" value={settings.endpoint} onChange={(event) => patch("endpoint", event.target.value)} /></Form.Item>
              <Form.Item required label="Raw repository"><Input aria-label="Raw repository" value={settings.repository} onChange={(event) => patch("repository", event.target.value)} /></Form.Item>
              <Form.Item label="允许路径前缀"><Input aria-label="允许路径前缀" value={settings.allowedPrefix} onChange={(event) => patch("allowedPrefix", event.target.value)} /></Form.Item>
              <Form.Item label="认证方式"><Select aria-label="Astrum 认证方式" value={settings.authMode} options={[{ value: "basic", label: "Basic" }, { value: "bearer", label: "Bearer" }]} onChange={(value: string) => patch("authMode", value)} /></Form.Item>
              {settings.authMode === "basic" && <Form.Item required label="用户名"><Input aria-label="Astrum 用户名" value={settings.username} onChange={(event) => patch("username", event.target.value)} /></Form.Item>}
              <Form.Item required label="认证密钥引用"><Select aria-label="认证密钥引用" value={settings.secretRef || undefined} options={options} onChange={(value: string) => patch("secretRef", value)} /></Form.Item>
            </>}
            {isS3 && (
              <>
                <div className="storage-form-grid">
                  <Form.Item required label="S3 Endpoint">
                    <Input
                      aria-label="S3 Endpoint"
                      value={settings.endpoint}
                      onChange={(event) => patch("endpoint", event.target.value)}
                      placeholder="https://objects.example.com"
                    />
                  </Form.Item>
                  <Form.Item required label="Bucket">
                    <Input
                      aria-label="Bucket"
                      value={settings.bucket}
                      onChange={(event) => patch("bucket", event.target.value)}
                      placeholder="packaging-artifacts"
                    />
                  </Form.Item>
                  <Form.Item label="Region">
                    <Input
                      aria-label="Region"
                      value={settings.region}
                      onChange={(event) => patch("region", event.target.value)}
                      placeholder="留空时由 Provider 推断"
                    />
                  </Form.Item>
                  {!input && <Form.Item label="公开/CDN 地址">
                    <Input
                      aria-label="公开/CDN 地址"
                      value={settings.publicUrl}
                      onChange={(event) => patch("publicUrl", event.target.value)}
                      placeholder="可选；私有对象由 Conductor 代理"
                    />
                  </Form.Item>}
                  {input && <Form.Item label="允许路径前缀"><Input aria-label="允许路径前缀" value={settings.allowedPrefix} onChange={(event) => patch("allowedPrefix", event.target.value)} /></Form.Item>}
                </div>
                <Form.Item label="凭据方式">
                  <Select
                    aria-label="凭据方式"
                    value={settings.credentialMode}
                    onChange={(value: string) => patch("credentialMode", value)}
                    options={[
                      { value: "secret-refs", label: "密钥引用（推荐）" },
                      { value: "iam", label: "IAM / 工作负载身份" },
                      ...(!input && (settings.origin === "bootstrap" || settings.credentialMode === "bootstrap")
                        ? [{ value: "bootstrap", label: "启动环境（迁移兼容）" }]
                        : []),
                    ]}
                  />
                </Form.Item>
                {settings.credentialMode === "secret-refs" && (
                  <div className="storage-form-grid">
                    <Form.Item required label="Access Key 引用">
                      <Select
                        aria-label="Access Key 引用"
                        showSearch
                        optionFilterProp="label"
                        value={settings.accessKeySecretRef || undefined}
                        onChange={(value: string) => patch("accessKeySecretRef", value)}
                        options={options}
                        placeholder="选择已启用的密钥引用"
                      />
                    </Form.Item>
                    <Form.Item required label="Secret Key 引用">
                      <Select
                        aria-label="Secret Key 引用"
                        showSearch
                        optionFilterProp="label"
                        value={settings.secretKeySecretRef || undefined}
                        onChange={(value: string) => patch("secretKeySecretRef", value)}
                        options={options}
                        placeholder="选择已启用的密钥引用"
                      />
                    </Form.Item>
                    <Form.Item label="Session Token 引用">
                      <Select
                        aria-label="Session Token 引用"
                        allowClear
                        showSearch
                        optionFilterProp="label"
                        value={settings.sessionTokenSecretRef || undefined}
                        onChange={(value?: string) => patch("sessionTokenSecretRef", value || "")}
                        options={options}
                        placeholder="临时凭据时选择"
                      />
                    </Form.Item>
                  </div>
                )}
                <div className="storage-switches">
                  <label>
                    <span>
                      <strong>TLS</strong>
                      <small>使用 HTTPS 连接 Provider</small>
                    </span>
                    <Switch checked={settings.useSSL} onChange={(value) => patch("useSSL", value)} />
                  </label>
                  <label>
                    <span>
                      <strong>Path-style</strong>
                      <small>Ceph、RustFS 等兼容实现常用</small>
                    </span>
                    <Switch checked={settings.forcePathStyle} onChange={(value) => patch("forcePathStyle", value)} />
                  </label>
                  {!input && <label>
                    <span>
                      <strong>自动创建 Bucket</strong>
                      <small>关闭后测试和应用只接受已有 bucket</small>
                    </span>
                    <Switch
                      checked={settings.autoCreateBucket}
                      onChange={(value) => patch("autoCreateBucket", value)}
                    />
                  </label>}
                </div>
                {!input && <div className="storage-policy">
                  <Title level={3}>不可变归档策略</Title>
                  <Text type="secondary">用于审计归档与 Release Evidence。启用后，Bucket 必须在创建时开启 S3 Object Lock。</Text>
                  <div className="storage-form-grid">
                    <Form.Item label="保留模式">
                      <Select
                        aria-label="归档保留模式"
                        value={settings.archiveRetentionMode}
                        onChange={(value: string) => patch("archiveRetentionMode", value)}
                        options={[
                          { value: "", label: "不启用保留期" },
                          { value: "GOVERNANCE", label: "GOVERNANCE" },
                          { value: "COMPLIANCE", label: "COMPLIANCE" },
                        ]}
                      />
                    </Form.Item>
                    <Form.Item required={Boolean(settings.archiveRetentionMode)} label="保留天数">
                      <InputNumber
                        aria-label="归档保留天数"
                        min={0}
                        max={36500}
                        disabled={!canManage || !settings.archiveRetentionMode}
                        value={settings.archiveRetentionDays}
                        onChange={(value) => patch("archiveRetentionDays", Number(value) || 0)}
                      />
                    </Form.Item>
                  </div>
                  <div className="storage-switches">
                    <label>
                      <span>
                        <strong>Legal Hold</strong>
                        <small>每个新归档对象同时设置法务保留</small>
                      </span>
                      <Switch
                        aria-label="归档 Legal Hold"
                        checked={settings.archiveLegalHold}
                        onChange={(value) => patch("archiveLegalHold", value)}
                      />
                    </label>
                  </div>
                </div>}
              </>
            )}
          </Form>
          {testState?.status === "ready" && (
            <Alert
              type="success"
              showIcon
              message="连接可用"
              description={
                settings.archiveRetentionMode || settings.archiveLegalHold
                  ? "Endpoint、凭据、bucket 访问和 Object Lock 能力已验证；测试不会写入对象。"
                  : "Endpoint、凭据和 bucket 访问已验证；测试不会自动创建 bucket。"
              }
            />
          )}
          {testState?.status === "bucket_missing" && (
            <Alert
              type="warning"
              showIcon
              message="连接可用，Bucket 尚不存在"
              description="测试没有执行写操作；保存配置时将按当前“自动创建 Bucket”策略创建它。"
            />
          )}
        </main>
      </div>
    </div>
  );
}
