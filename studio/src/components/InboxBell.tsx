import { useEffect, useRef, useState } from "react";
import { Badge, Button, Card, Dropdown, List, Select, Space, Typography, notification } from "antd";
import { BellOutlined } from "@ant-design/icons";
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
  const inbox = useInbox(auth, enabled, (items) => {
    batchCount.current += items.length;
    api.open({
      key: "vela-inbox-new",
      message: `收到 ${batchCount.current} 条新通知`,
      description: batchCount.current === 1 ? items[0]?.title : "通知已合并，可在通知中心逐条查看。",
      placement: "bottomRight",
      duration: 6,
      className: "vela-inbox-toast",
      onClose: () => { batchCount.current = 0; },
      actions: <Button size="small" onClick={() => { api.destroy("vela-inbox-new"); setOpen(true); }}>打开通知中心</Button>,
    });
  });
  useEffect(() => {
    setOpen(false);
    setRead(""); setSeverity(""); setType("");
    batchCount.current = 0;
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
            <Button key="view" size="small" onClick={async () => { await onNavigate(item, inbox.isCurrent); if (inbox.isCurrent()) setOpen(false); }}>查看</Button>,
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
