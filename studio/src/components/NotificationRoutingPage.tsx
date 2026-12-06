import { useEffect, useMemo, useState } from "react";
import {
  Alert,
  Badge,
  Button,
  Card,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
  message,
  type TableColumnsType,
} from "antd";
import { DeleteOutlined, PlusOutlined, ReloadOutlined, SaveOutlined } from "@ant-design/icons";
import {
  getNotificationRoutingSettings,
  listNotificationDeliveries,
  listSecretReferences,
  retryNotificationDelivery,
  testNotificationRoute,
  updateNotificationRoutingSettings,
} from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import type {
  NotificationDelivery,
  NotificationRoute,
  NotificationRoutingSettings,
  SecretReference,
} from "../types/vela";

const { Text, Title } = Typography;
const empty: NotificationRoutingSettings = { enabled: false, routes: [] };
const eventOptions = [
  "build.failed",
  "build.scheduler_failed",
  "build.preview_ready",
  "build.qa_qualify",
  "build.qa_reject",
  "product_release.published",
  "product_release.pending_final_approval",
  "storage.unavailable",
].map((value) => ({ value, label: value }));
const severityOptions = ["critical", "error", "warning", "info", "success"].map((value) => ({ value, label: value }));
const newRoute = (): NotificationRoute => ({
  id: `route-${Date.now().toString(36)}`,
  name: "新通知路由",
  kind: "webhook",
  enabled: true,
  endpointSecretRef: "",
  signingSecretRef: "",
  eventTypes: [],
  severities: ["critical", "error"],
});

function toErrorMessage(cause: unknown): string {
  if (cause && typeof cause === "object") {
    return translateError(cause as ErrorLike);
  }
  return String(cause);
}

export interface NotificationRoutingPageProps {
  canManage?: boolean;
}

export function NotificationRoutingPage({ canManage }: NotificationRoutingPageProps) {
  const [settings, setSettings] = useState<NotificationRoutingSettings>(empty);
  const [deliveries, setDeliveries] = useState<NotificationDelivery[]>([]);
  const [references, setReferences] = useState<SecretReference[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [retryingId, setRetryingId] = useState("");
  const [testingId, setTestingId] = useState("");
  const [error, setError] = useState("");
  const [notice, holder] = message.useMessage();
  const secretOptions = useMemo(
    () =>
      references
        .filter((item) => item.status === "enabled")
        .map((item) => ({ value: item.secretRef, label: `${item.name} · ${item.secretRef}` })),
    [references],
  );
  const load = async () => {
    setLoading(true);
    setError("");
    try {
      const [current, recent, refs] = await Promise.all([
        getNotificationRoutingSettings(),
        listNotificationDeliveries({ limit: 30 }),
        listSecretReferences(),
      ]);
      setSettings({ ...empty, ...current, routes: current.routes || [] });
      setDeliveries(recent || []);
      setReferences(refs || []);
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setLoading(false);
    }
  };
  useEffect(() => {
    void load();
  }, []);
  const updateRoute = <K extends keyof NotificationRoute>(
    index: number,
    key: K,
    value: NotificationRoute[K],
  ) =>
    setSettings((current) => ({
      ...current,
      routes: current.routes.map((route, routeIndex) => (routeIndex === index ? { ...route, [key]: value } : route)),
    }));
  const save = async () => {
    setSaving(true);
    setError("");
    try {
      const result = await updateNotificationRoutingSettings({
        enabled: settings.enabled,
        routes: settings.routes,
      });
      setSettings(result);
      notice.success("通知路由已保存");
      await load();
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setSaving(false);
    }
  };
  const testRoute = async (route: NotificationRoute) => {
    setTestingId(route.id);
    setError("");
    try {
      const delivery = await testNotificationRoute(route.id);
      notice.success(`测试投递已进入队列：${delivery.id}`);
      await load();
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setTestingId("");
    }
  };
  const retryDelivery = async (delivery: NotificationDelivery) => {
    setRetryingId(delivery.id);
    setError("");
    try {
      await retryNotificationDelivery(delivery.id);
      notice.success("投递已进入重试队列");
      await load();
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setRetryingId("");
    }
  };
  const columns: TableColumnsType<NotificationDelivery> = [
    {
      title: "时间",
      dataIndex: "updatedAt",
      render: (v?: string) => (v ? new Date(v).toLocaleString("zh-CN", { hour12: false }) : "—"),
    },
    {
      title: "路由",
      render: (_value, row) => (
        <div>
          <Text strong>{row.routeName || row.routeId}</Text>
          <Text type="secondary">{row.kind}</Text>
        </div>
      ),
    },
    {
      title: "状态",
      dataIndex: "status",
      render: (v?: string) => (
        <Tag color={v === "sent" ? "success" : v === "failed" ? "error" : "processing"}>{v || "queued"}</Tag>
      ),
    },
    {
      title: "结果",
      render: (_value, row) => row.error || (row.httpStatus ? `HTTP ${row.httpStatus}` : "等待投递"),
    },
    {
      title: "操作",
      render: (_value, row) =>
        row.status === "failed" && !row.id.startsWith("release_ntd_") ? (
          <Button
            size="small"
            disabled={!canManage}
            loading={retryingId === row.id}
            onClick={() => void retryDelivery(row)}
          >
            重试
          </Button>
        ) : (
          "—"
        ),
    },
  ];
  return (
    <div className="storage-page notification-routing-page">
      {holder}
      {error && (
        <Alert type="error" showIcon closable onClose={() => setError("")} message="通知路由操作失败" description={error} />
      )}
      <section className="storage-status">
        <div>
          <Badge status={settings.enabled ? "success" : "default"} />
          <span>外部投递</span>
          <strong>{settings.enabled ? "已启用" : "未启用"}</strong>
        </div>
        <div>
          <span>路由数量</span>
          <strong>{settings.routes?.length || 0}</strong>
        </div>
        <div>
          <span>最近 Delivery</span>
          <strong>{deliveries.length}</strong>
        </div>
        <Button icon={<ReloadOutlined />} onClick={() => void load()} loading={loading}>
          刷新
        </Button>
      </section>
      <div className="storage-layout">
        <aside className="storage-guidance">
          <Title level={2}>通知路由</Title>
          <Text>构建事件先进入 Vela 站内通知，再由启用的路由异步投递至 Webhook 或钉钉。</Text>
          <div className="storage-boundary">
            <strong>安全边界</strong>
            <ul>
              <li>endpoint 必须使用 Secret Reference。</li>
              <li>钉钉签名 secret 也只能引用密钥。</li>
              <li>投递失败不会阻塞构建和发布。</li>
            </ul>
          </div>
        </aside>
        <main className="storage-editor">
          <div className="storage-editor-heading">
            <div>
              <Title level={2}>路由配置</Title>
              <Text type="secondary">路由按事件类型和严重级别筛选。空筛选表示接收全部事件。</Text>
            </div>
            <Space>
              <Switch
                aria-label="启用外部通知投递"
                checked={settings.enabled}
                disabled={!canManage}
                onChange={(enabled) => setSettings((value) => ({ ...value, enabled }))}
              />
              <Button
                type="primary"
                icon={<SaveOutlined />}
                loading={saving}
                disabled={!canManage}
                onClick={() => void save()}
              >
                保存路由
              </Button>
            </Space>
          </div>
          {!canManage && <Alert type="info" showIcon message="当前为只读视图" description="只有管理员可以修改通知路由。" />}
          <Space style={{ marginBottom: 12 }}>
            <Button
              icon={<PlusOutlined />}
              disabled={!canManage}
              onClick={() => setSettings((value) => ({ ...value, routes: [...value.routes, newRoute()] }))}
            >
              添加路由
            </Button>
            <Text type="secondary">Webhook endpoint 与钉钉签名均从已启用的 Secret Reference 中选择。</Text>
          </Space>
          <div className="notification-route-list">
            {settings.routes.map((route, index) => (
              <Card
                size="small"
                key={`${route.id}-${index}`}
                title={
                  <Space>
                    <Tag>{route.kind}</Tag>
                    <Text strong>{route.name || "未命名路由"}</Text>
                  </Space>
                }
                extra={
                  <Space>
                    <Button
                      size="small"
                      loading={testingId === route.id}
                      disabled={!canManage || !settings.enabled || !route.enabled}
                      onClick={() => void testRoute(route)}
                    >
                      测试投递
                    </Button>
                    <Popconfirm
                      title={`删除路由 ${route.name || route.id}？`}
                      okText="删除"
                      cancelText="取消"
                      onConfirm={() =>
                        setSettings((value) => ({
                          ...value,
                          routes: value.routes.filter((_, routeIndex) => routeIndex !== index),
                        }))
                      }
                    >
                      <Button size="small" danger icon={<DeleteOutlined />} disabled={!canManage}>
                        删除
                      </Button>
                    </Popconfirm>
                  </Space>
                }
              >
                <div className="storage-form-grid">
                  <div>
                    <Text type="secondary">路由 ID</Text>
                    <Input
                      value={route.id}
                      disabled={!canManage}
                      onChange={(event) => updateRoute(index, "id", event.target.value)}
                    />
                  </div>
                  <div>
                    <Text type="secondary">名称</Text>
                    <Input
                      value={route.name}
                      disabled={!canManage}
                      onChange={(event) => updateRoute(index, "name", event.target.value)}
                    />
                  </div>
                  <div>
                    <Text type="secondary">类型</Text>
                    <Select
                      value={route.kind}
                      disabled={!canManage}
                      onChange={(value: string) => updateRoute(index, "kind", value)}
                      options={[
                        { value: "webhook", label: "通用 Webhook" },
                        { value: "dingtalk", label: "钉钉机器人" },
                      ]}
                    />
                  </div>
                  <div>
                    <Text type="secondary">状态</Text>
                    <Switch
                      checked={route.enabled}
                      disabled={!canManage}
                      checkedChildren="启用"
                      unCheckedChildren="停用"
                      onChange={(value) => updateRoute(index, "enabled", value)}
                    />
                  </div>
                  <div>
                    <Text type="secondary">Endpoint Secret Reference</Text>
                    <Select
                      value={route.endpointSecretRef || undefined}
                      disabled={!canManage}
                      showSearch
                      optionFilterProp="label"
                      allowClear
                      onChange={(value?: string) => updateRoute(index, "endpointSecretRef", value || "")}
                      options={secretOptions}
                      placeholder="选择 endpoint 密钥引用"
                    />
                  </div>
                  {route.kind === "dingtalk" && (
                    <div>
                      <Text type="secondary">钉钉签名 Secret Reference</Text>
                      <Select
                        value={route.signingSecretRef || undefined}
                        disabled={!canManage}
                        showSearch
                        optionFilterProp="label"
                        allowClear
                        onChange={(value?: string) => updateRoute(index, "signingSecretRef", value || "")}
                        options={secretOptions}
                        placeholder="可选：选择钉钉签名密钥引用"
                      />
                    </div>
                  )}
                  <div>
                    <Text type="secondary">事件类型</Text>
                    <Select
                      mode="multiple"
                      value={route.eventTypes || []}
                      disabled={!canManage}
                      onChange={(value: string[]) => updateRoute(index, "eventTypes", value)}
                      options={eventOptions}
                      placeholder="空表示全部事件"
                    />
                  </div>
                  <div>
                    <Text type="secondary">严重级别</Text>
                    <Select
                      mode="multiple"
                      value={route.severities || []}
                      disabled={!canManage}
                      onChange={(value: string[]) => updateRoute(index, "severities", value)}
                      options={severityOptions}
                      placeholder="空表示全部严重级别"
                    />
                  </div>
                </div>
              </Card>
            ))}
          </div>
          <Card size="small" title="最近投递" style={{ marginTop: 16 }}>
            <div className="vela-table-surface">
              <Table<NotificationDelivery>
                rowKey="id"
                size="small"
                dataSource={deliveries}
                columns={columns}
                pagination={false}
                locale={{ emptyText: "尚无外部投递记录" }}
              />
            </div>
          </Card>
        </main>
      </div>
    </div>
  );
}
