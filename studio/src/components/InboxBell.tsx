import { useEffect, useRef, useState } from "react";
import { Badge, Button, Card, Dropdown, List, Select, Space, Typography, notification } from "antd";
import { BellOutlined, CheckCircleOutlined, CloseCircleOutlined, ExclamationCircleOutlined, InfoCircleOutlined } from "@ant-design/icons";
import { useInbox } from "../lib/useInbox";
import type { AuthState, NotificationItem } from "../types/vela";

export function InboxBell({ auth, enabled, onNavigate }: {
  auth: AuthState;
  enabled: boolean;
  onNavigate: (item: NotificationItem, isCurrent: () => boolean) => Promise<void>;
}) {
  const [api, holder] = notification.useNotification();
  const [open, setOpen] = useState(false);
  const [read, setRead] = useState("");
  const [severity, setSeverity] = useState("");
  const [type, setType] = useState("");
  const batchCount = useRef(0);
  const recent = useRef<NotificationItem | null>(null);
  const inbox = useInbox(auth, enabled, (items) => {
    const unread = items.filter((item) => !item.readAt);
    if (!unread.length) return;
    batchCount.current += unread.length;
    recent.current = unread[0];
    const single = batchCount.current === 1 ? recent.current : null;
    const success = single?.type === "build.preview_ready" || single?.type === "product_release.published";
    const failure = single?.type === "build.failed" || single?.type === "build.scheduler_failed" || single?.type === "runner.offline" || single?.type === "storage.unavailable";
    api.open({
      key: "vela-inbox-new",
      message: single?.title || `收到 ${batchCount.current} 条新通知`,
      description: single?.message || "通知已合并，可在通知中心逐条查看。",
      icon: success ? <CheckCircleOutlined style={{ color: "var(--vela-success)" }} /> : failure ? <CloseCircleOutlined style={{ color: "var(--vela-danger)" }} /> : single?.severity === "warning" ? <ExclamationCircleOutlined style={{ color: "var(--vela-warning)" }} /> : <InfoCircleOutlined style={{ color: "var(--vela-primary)" }} />,
      placement: "bottomRight",
      duration: 6,
      className: "vela-inbox-toast",
      onClose: () => { batchCount.current = 0; recent.current = null; },
      actions: <Button size="small" onClick={async () => {
        if (batchCount.current !== 1 || !recent.current) { api.destroy("vela-inbox-new"); setOpen(true); return; }
        await navigate(recent.current);
        api.destroy("vela-inbox-new");
      }}>{single ? "查看详情" : "打开通知中心"}</Button>,
    });
  });
  const navigate = async (item: NotificationItem) => {
    const scope = inbox.scope;
    await onNavigate(item, () => inbox.isCurrent() && inbox.scope === scope);
    if (inbox.isCurrent() && inbox.scope === scope) {
      if (!item.readAt) await inbox.markRead(item.id);
      if (inbox.isCurrent()) setOpen(false);
    }
  };
  useEffect(() => {
    setOpen(false);
    setRead(""); setSeverity(""); setType("");
    batchCount.current = 0;
    recent.current = null;
    api.destroy("vela-inbox-new");
    return () => api.destroy("vela-inbox-new");
  }, [inbox.scope, api]);
  const shown = inbox.items.filter((item) => (!read || (read === "read") === Boolean(item.readAt)) && (!severity || item.severity === severity) && (!type || item.type === type));
  return <>
    {holder}
    <Dropdown open={open} onOpenChange={setOpen} trigger={["click"]} popupRender={() => (
      <Card className="vela-notification-card" title="通知中心" size="small" style={{ width: "min(420px, calc(100vw - 24px))" }} extra={<Button type="link" disabled={!inbox.unreadCount} onClick={() => void inbox.markRead()}>全部已读</Button>}>
        <Typography.Text type="secondary">{inbox.unreadCount ? `${inbox.unreadCount} 条未读` : "没有未读通知"}</Typography.Text>
        <Space className="vela-inbox-filters" wrap size={4}>
          <Select aria-label="通知已读状态" value={read} onChange={setRead} options={[{ value: "", label: "全部状态" }, { value: "unread", label: "未读" }, { value: "read", label: "已读" }]} />
          <Select aria-label="通知严重级别" value={severity} onChange={setSeverity} options={[{ value: "", label: "全部级别" }, { value: "info", label: "信息" }, { value: "warning", label: "警告" }, { value: "error", label: "错误" }, { value: "critical", label: "严重" }]} />
          <Select aria-label="通知类型" value={type} onChange={setType} popupMatchSelectWidth={false} options={[{ value: "", label: "全部类型" }, ...[...new Set(inbox.items.map((item) => item.type))].sort().map((value) => ({ value, label: value }))]} />
        </Space>
        {inbox.error && <div role="status" className="vela-inbox-error">通知更新失败，已保留上次结果。<Button size="small" onClick={() => void inbox.refresh()}>重试</Button></div>}
        <List dataSource={shown} pagination={shown.length > 20 ? { pageSize: 20, size: "small", showSizeChanger: false } : false} locale={{ emptyText: "暂无符合条件的通知" }} renderItem={(item) => (
          <List.Item className={!item.readAt ? "is-unread" : ""} actions={[
            ...(!item.readAt ? [<Button key="read" size="small" onClick={() => void inbox.markRead(item.id)}>已读</Button>] : []),
            <Button key="view" size="small" onClick={() => void navigate(item)}>查看</Button>,
          ]}>
            <List.Item.Meta avatar={<Badge status={item.severity === "critical" || item.severity === "error" ? "error" : item.severity === "warning" ? "warning" : "default"} />} title={item.title || item.type || "平台通知"} description={<div className="vela-notification-copy"><span>{item.message || "没有详细说明"}</span><time>{new Date(item.createdAt).toLocaleString("zh-CN")}</time></div>} />
          </List.Item>
        )} />
      </Card>
    )}>
      <Badge count={inbox.unreadCount}><Button disabled={!enabled} aria-label={`通知，${inbox.unreadCount} 条未读`} icon={<BellOutlined />} /></Badge>
    </Dropdown>
  </>;
}
