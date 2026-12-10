import { useEffect, useMemo, useState } from "react";
import {
  Badge,
  Button,
  Drawer,
  Form,
  Input,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
  type TableColumnsType,
} from "antd";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";
import { DeleteOutlined, EditOutlined, PlusOutlined, ReloadOutlined, SendOutlined } from "@ant-design/icons";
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

const defaultRoute = (): NotificationRoute => ({
  id: `route-${Date.now().toString(36)}`,
  name: "",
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
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editingIndex, setEditingIndex] = useState<number | null>(null);
  const [editingDraft, setEditingDraft] = useState<NotificationRoute>(defaultRoute);
  const [form] = Form.useForm<NotificationRoute>();
  const watchedKind = Form.useWatch("kind", form) || "webhook";
  const [notice, holder] = message.useMessage();

  useEffect(() => {
    if (!drawerOpen) return;
    form.setFieldsValue(editingDraft);
  }, [drawerOpen, editingDraft, form]);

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

  const persistSettings = async (next: NotificationRoutingSettings, successText: string) => {
    setSaving(true);
    setError("");
    try {
      const result = await updateNotificationRoutingSettings({
        enabled: next.enabled,
        routes: next.routes,
      });
      setSettings({ ...empty, ...result, routes: result.routes || [] });
      notice.success(successText);
      await load();
      return true;
    } catch (cause) {
      setError(toErrorMessage(cause));
      return false;
    } finally {
      setSaving(false);
    }
  };

  const openCreateDrawer = () => {
    setEditingIndex(null);
    setEditingDraft(defaultRoute());
    setDrawerOpen(true);
  };

  const openEditDrawer = (route: NotificationRoute, index: number) => {
    setEditingIndex(index);
    setEditingDraft({
      ...defaultRoute(),
      ...route,
      eventTypes: route.eventTypes || [],
      severities: route.severities || [],
    });
    setDrawerOpen(true);
  };

  const submitRoute = async () => {
    try {
      const values = await form.validateFields();
      const normalized: NotificationRoute = {
        ...values,
        id: values.id.trim(),
        name: values.name.trim(),
        endpointSecretRef: values.endpointSecretRef || "",
        signingSecretRef: values.kind === "dingtalk" ? values.signingSecretRef || "" : "",
        eventTypes: values.eventTypes || [],
        severities: values.severities || [],
      };
      const nextRoutes =
        editingIndex === null
          ? [...settings.routes, normalized]
          : settings.routes.map((item, idx) => (idx === editingIndex ? normalized : item));
      const ok = await persistSettings(
        { enabled: settings.enabled, routes: nextRoutes },
        editingIndex === null ? "通知路由已新增" : "通知路由已更新",
      );
      if (ok) setDrawerOpen(false);
    } catch {
      // Form validation error is displayed inline.
    }
  };

  const removeRoute = async (index: number) => {
    const nextRoutes = settings.routes.filter((_, idx) => idx !== index);
    await persistSettings({ enabled: settings.enabled, routes: nextRoutes }, "通知路由已删除");
  };

  const toggleMasterEnabled = async (enabled: boolean) => {
    await persistSettings(
      { enabled, routes: settings.routes },
      enabled ? "已启用外部通知投递" : "已停用外部通知投递",
    );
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

  const routeColumns: TableColumnsType<NotificationRoute> = [
    {
      title: "路由",
      key: "name",
      render: (_value, row) => (
        <PrimaryCell
          title={row.name || "未命名路由"}
          badge={<SubtleChip>{row.kind === "dingtalk" ? "钉钉机器人" : "通用 Webhook"}</SubtleChip>}
          subtitle={row.id}
          monoSubtitle
        />
      ),
    },
    {
      title: "回调地址密钥",
      dataIndex: "endpointSecretRef",
      render: (value?: string) => (value ? <MonoText>{value}</MonoText> : <Text type="secondary">未配置</Text>),
    },
    {
      title: "筛选规则",
      key: "filters",
      render: (_value, row) => (
        <Space size={4} wrap>
          <SubtleChip>{row.eventTypes?.length ? `${row.eventTypes.length} 类事件` : "全部事件"}</SubtleChip>
          <SubtleChip>{row.severities?.length ? row.severities.join(", ") : "全部级别"}</SubtleChip>
        </Space>
      ),
    },
    {
      title: "状态",
      dataIndex: "enabled",
      width: 100,
      render: (enabled?: boolean) => <StatusDot label={enabled ? "启用" : "停用"} tone={enabled ? "success" : "default"} />,
    },
    {
      title: "操作",
      key: "actions",
      align: "right",
      width: 210,
      render: (_value, row, index) => (
        <span className="vela-table-actions">
          <Button
            type="text"
            size="small"
            icon={<SendOutlined />}
            loading={testingId === row.id}
            disabled={!canManage || !settings.enabled || !row.enabled}
            onClick={() => void testRoute(row)}
          >
            测试
          </Button>
          <Button
            type="text"
            size="small"
            icon={<EditOutlined />}
            disabled={!canManage}
            onClick={() => openEditDrawer(row, index)}
          >
            编辑
          </Button>
          <Popconfirm
            title={`删除路由 ${row.name || row.id}？`}
            okText="删除"
            cancelText="取消"
            onConfirm={() => void removeRoute(index)}
          >
            <Button type="text" size="small" danger icon={<DeleteOutlined />} disabled={!canManage}>
              删除
            </Button>
          </Popconfirm>
        </span>
      ),
    },
  ];

  const deliveryColumns: TableColumnsType<NotificationDelivery> = [
    {
      title: "路由",
      render: (_value, row) => (
        <PrimaryCell
          title={row.routeName || row.routeId}
          badge={<SubtleChip>{row.kind}</SubtleChip>}
          subtitle={row.id}
          monoSubtitle
        />
      ),
    },
    {
      title: "状态",
      dataIndex: "status",
      width: 112,
      render: (v?: string) => (
        <StatusDot label={v || "queued"} tone={v === "sent" ? "success" : v === "failed" ? "error" : "processing"} />
      ),
    },
    {
      title: "结果",
      render: (_value, row) => row.error || (row.httpStatus ? <MonoText>HTTP {row.httpStatus}</MonoText> : "等待投递"),
    },
    {
      title: "时间",
      dataIndex: "updatedAt",
      align: "right",
      width: 164,
      render: (v?: string) => <span className="vela-num-cell">{v ? new Date(v).toLocaleString("zh-CN", { hour12: false }) : "—"}</span>,
    },
    {
      title: "操作",
      align: "right",
      width: 90,
      render: (_value, row) =>
        row.status === "failed" && !row.id.startsWith("release_ntd_") ? (
          <span className="vela-table-actions">
            <Button
              type="text"
              size="small"
              disabled={!canManage}
              loading={retryingId === row.id}
              onClick={() => void retryDelivery(row)}
            >
              重试
            </Button>
          </span>
        ) : (
          "—"
        ),
    },
  ];

  return (
    <div className="storage-page notification-routing-page">
      {holder}
      <div className="vela-panel-bar">
        <Space size={12} wrap>
          <Badge status={settings.enabled ? "success" : "default"} text={settings.enabled ? "外部投递已启用" : "外部投递未启用"} />
          {!canManage && <Tag>只读</Tag>}
        </Space>
        <Space wrap>
          <Switch
            aria-label="启用外部通知投递"
            checked={settings.enabled}
            loading={saving}
            disabled={!canManage}
            checkedChildren="已启用"
            unCheckedChildren="已停用"
            onChange={(checked) => void toggleMasterEnabled(checked)}
          />
          <Button icon={<ReloadOutlined />} onClick={() => void load()} loading={loading}>
            刷新
          </Button>
          {canManage && (
            <Button type="primary" icon={<PlusOutlined />} onClick={openCreateDrawer}>
              新建路由
            </Button>
          )}
        </Space>
      </div>

      {error && (
        <InlineNotice title="通知路由操作失败" detail={error} onClose={() => setError("")} />
      )}

      <Tabs
        items={[
          {
            key: "routes",
            label: `路由配置 (${settings.routes.length})`,
            children: (
              <div className="vela-table-surface">
                <Table<NotificationRoute>
                  rowKey={(item) => item.id}
                  size="small"
                  loading={loading}
                  dataSource={settings.routes}
                  columns={routeColumns}
                  pagination={false}
                  scroll={{ x: 860 }}
                  locale={{ emptyText: "尚未配置外部通知路由" }}
                />
              </div>
            ),
          },
          {
            key: "deliveries",
            label: `投递记录 (${deliveries.length})`,
            children: (
              <div className="vela-table-surface">
                <Table<NotificationDelivery>
                  rowKey="id"
                  size="small"
                  loading={loading}
                  dataSource={deliveries}
                  columns={deliveryColumns}
                  pagination={{ pageSize: 12 }}
                  scroll={{ x: 760 }}
                  locale={{ emptyText: "尚无外部投递记录" }}
                />
              </div>
            ),
          },
        ]}
      />

      <Drawer
        title={editingIndex === null ? "新建通知路由" : "编辑通知路由"}
        open={drawerOpen}
        width={520}
        destroyOnHidden
        onClose={() => setDrawerOpen(false)}
        extra={
          <Space>
            <Button onClick={() => setDrawerOpen(false)}>取消</Button>
            <Button type="primary" loading={saving} onClick={() => void submitRoute()}>
              保存路由
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical" disabled={!canManage}>
          <Form.Item name="id" label="路由 ID" rules={[{ required: true, message: "请输入路由 ID" }]}>
            <Input placeholder="route-webhook-ops" />
          </Form.Item>
          <Form.Item name="name" label="路由名称" rules={[{ required: true, message: "请输入路由名称" }]}>
            <Input placeholder="发布运维 Webhook" />
          </Form.Item>
          <Form.Item name="kind" label="通道类型" rules={[{ required: true }]}>
            <Select
              options={[
                { value: "webhook", label: "通用 Webhook" },
                { value: "dingtalk", label: "钉钉机器人" },
              ]}
            />
          </Form.Item>
          <Form.Item name="enabled" label="启用状态" valuePropName="checked">
            <Switch checkedChildren="启用" unCheckedChildren="停用" />
          </Form.Item>
          <Form.Item
            name="endpointSecretRef"
            label="回调地址密钥引用"
            rules={[{ required: true, message: "请选择回调地址密钥引用" }]}
          >
            <Select
              showSearch
              optionFilterProp="label"
              allowClear
              options={secretOptions}
              placeholder="选择已启用的密钥引用"
            />
          </Form.Item>
          {watchedKind === "dingtalk" && (
            <Form.Item name="signingSecretRef" label="钉钉加签密钥引用（可选）">
              <Select
                showSearch
                optionFilterProp="label"
                allowClear
                options={secretOptions}
                placeholder="选择钉钉加签密钥引用"
              />
            </Form.Item>
          )}
          <Form.Item name="eventTypes" label="事件类型（空表示全部）">
            <Select mode="multiple" options={eventOptions} placeholder="选择事件类型" />
          </Form.Item>
          <Form.Item name="severities" label="严重级别（空表示全部）">
            <Select mode="multiple" options={severityOptions} placeholder="选择严重级别" />
          </Form.Item>
        </Form>
      </Drawer>
    </div>
  );
}
