import { useEffect, useMemo, useState } from "react";
import {
  Button,
  Drawer,
  Form,
  Input,
  Modal,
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
import { InlineNotice } from "./InlineNotice";
import { PrimaryCell, StatusDot, SubtleChip, TableCard } from "./TablePrimitives";
import {
  DeleteOutlined,
  EditOutlined,
  KeyOutlined,
  PlusOutlined,
  ReloadOutlined,
} from "@ant-design/icons";
import {
  createLocalUser,
  deleteLocalUser,
  listLocalUsers,
  resetLocalUserPassword,
  updateLocalUser,
} from "../lib/api";
import { translateError, type ErrorLike } from "../lib/i18n";
import { ROLE_OPTIONS } from "../lib/statusLabels";
import type { LocalUser } from "../types/vela";

const { Text, Title } = Typography;

const roleOptions = [...ROLE_OPTIONS];

const roleLabelMap: Record<string, { label: string; color: string }> = {
  admin: { label: "管理员", color: "blue" },
  operator: { label: "交付运维", color: "cyan" },
  qa: { label: "测试验收", color: "purple" },
  product: { label: "产品经理", color: "geekblue" },
  viewer: { label: "只读成员", color: "default" },
};

function toErrorMessage(cause: unknown): string {
  if (cause && typeof cause === "object") {
    return translateError(cause as ErrorLike);
  }
  return String(cause);
}

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

export interface UserManagementPageProps {
  canManage?: boolean;
  currentUsername?: string;
}

export function UserManagementPage({ canManage = false, currentUsername }: UserManagementPageProps) {
  const [notice, holder] = message.useMessage();
  const [users, setUsers] = useState<LocalUser[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [search, setSearch] = useState("");
  const [roleFilter, setRoleFilter] = useState<string>("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [editing, setEditing] = useState<LocalUser | null>(null);
  const [resetTarget, setResetTarget] = useState<LocalUser | null>(null);
  const [userForm] = Form.useForm<{
    username: string;
    displayName: string;
    role: string;
    password?: string;
    enabled: boolean;
    mustChangePassword: boolean;
  }>();
  const [resetForm] = Form.useForm<{ newPassword: string; mustChangePassword: boolean }>();

  async function load() {
    setLoading(true);
    setError("");
    try {
      const items = await listLocalUsers();
      setUsers(items);
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void load();
  }, []);

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return users.filter((user) => {
      if (roleFilter && user.role !== roleFilter) return false;
      if (!keyword) return true;
      return `${user.username} ${user.displayName} ${user.role}`.toLowerCase().includes(keyword);
    });
  }, [users, search, roleFilter]);

  useEffect(() => {
    if (!drawerOpen) return;
    if (editing) {
      userForm.setFieldsValue({
        username: editing.username,
        displayName: editing.displayName,
        role: editing.role,
        enabled: editing.enabled,
        mustChangePassword: Boolean(editing.mustChangePassword),
      });
    } else {
      userForm.setFieldsValue({
        username: "",
        displayName: "",
        role: "operator",
        password: "",
        enabled: true,
        mustChangePassword: false,
      });
    }
  }, [drawerOpen, editing, userForm]);

  useEffect(() => {
    if (!resetTarget) return;
    resetForm.setFieldsValue({ newPassword: "", mustChangePassword: true });
  }, [resetTarget, resetForm]);

  function openCreate() {
    setEditing(null);
    setDrawerOpen(true);
  }

  function openEdit(user: LocalUser) {
    setEditing(user);
    setDrawerOpen(true);
  }

  async function submitUser() {
    try {
      const values = await userForm.validateFields();
      setSaving(true);
      setError("");
      if (editing) {
        await updateLocalUser(editing.id, {
          displayName: values.displayName.trim(),
          role: values.role,
          enabled: values.enabled,
          mustChangePassword: values.mustChangePassword,
        });
        notice.success(`已更新账号 ${editing.username}`);
      } else {
        await createLocalUser({
          username: values.username.trim(),
          displayName: values.displayName.trim() || undefined,
          role: values.role,
          password: values.password || "",
          enabled: values.enabled,
          mustChangePassword: values.mustChangePassword,
        });
        notice.success(`已创建账号 ${values.username.trim()}`);
      }
      setDrawerOpen(false);
      await load();
    } catch (cause) {
      if (cause && typeof cause === "object" && "errorFields" in cause) return;
      setError(toErrorMessage(cause));
    } finally {
      setSaving(false);
    }
  }

  async function submitResetPassword() {
    if (!resetTarget) return;
    try {
      const values = await resetForm.validateFields();
      setSaving(true);
      setError("");
      await resetLocalUserPassword(resetTarget.id, values.newPassword, values.mustChangePassword);
      notice.success(`已重置 ${resetTarget.username} 的密码并吊销旧会话`);
      setResetTarget(null);
      resetForm.resetFields();
      await load();
    } catch (cause) {
      if (cause && typeof cause === "object" && "errorFields" in cause) return;
      setError(toErrorMessage(cause));
    } finally {
      setSaving(false);
    }
  }

  async function removeUser(user: LocalUser) {
    setSaving(true);
    setError("");
    try {
      await deleteLocalUser(user.id);
      notice.success(`已删除账号 ${user.username}`);
      await load();
    } catch (cause) {
      setError(toErrorMessage(cause));
    } finally {
      setSaving(false);
    }
  }

  const columns: TableColumnsType<LocalUser> = [
    {
      title: "账号",
      key: "username",
      render: (_value, row) => (
        <PrimaryCell
          title={row.displayName || row.username}
          badge={currentUsername && row.username === currentUsername ? <SubtleChip tone="info">当前登录</SubtleChip> : undefined}
          subtitle={row.username}
          monoSubtitle
        />
      ),
    },
    {
      title: "角色",
      dataIndex: "role",
      width: 140,
      render: (role: string) => {
        const meta = roleLabelMap[role] || { label: role, color: "default" };
        return <SubtleChip tone={role === "admin" ? "accent" : "default"}>{meta.label}</SubtleChip>;
      },
    },
    {
      title: "状态",
      dataIndex: "enabled",
      width: 140,
      render: (enabled: boolean, row) => (
        <Space size={8}>
          <StatusDot label={enabled ? "启用" : "停用"} tone={enabled ? "success" : "default"} />
          {row.mustChangePassword && <SubtleChip tone="accent">需改密</SubtleChip>}
        </Space>
      ),
    },
    {
      title: "最近登录",
      dataIndex: "lastLoginAt",
      align: "right",
      width: 164,
      render: (value?: string) => <span className="vela-num-cell">{formatTime(value)}</span>,
    },
    {
      title: "更新时间",
      dataIndex: "updatedAt",
      align: "right",
      width: 164,
      render: (value?: string) => <span className="vela-num-cell">{formatTime(value)}</span>,
    },
    {
      title: "操作",
      key: "actions",
      align: "right",
      width: 230,
      render: (_value, row) => (
        <span className="vela-table-actions">
          <Button type="text" size="small" icon={<EditOutlined />} disabled={!canManage} onClick={() => openEdit(row)}>
            编辑
          </Button>
          <Button
            type="text"
            size="small"
            icon={<KeyOutlined />}
            disabled={!canManage}
            onClick={() => {
              setResetTarget(row);
            }}
          >
            重置密码
          </Button>
          <Popconfirm
            title={`删除内置账号 ${row.username}？`}
            okText="删除"
            cancelText="取消"
            onConfirm={() => void removeUser(row)}
          >
            <Button
              type="text"
              size="small"
              danger
              icon={<DeleteOutlined />}
              disabled={!canManage || (Boolean(currentUsername) && row.username === currentUsername)}
            >
              删除
            </Button>
          </Popconfirm>
        </span>
      ),
    },
  ];

  return (
    <div className="storage-page user-management-page">
      {holder}
      {error && (
        <InlineNotice title="用户管理操作失败" detail={error} onClose={() => setError("")} />
      )}

      <TableCard
        toolbar={
          <>
            <div className="vela-table-card-toolbar-meta">
              <Text strong>内置账号</Text>
              <SubtleChip>{users.length} 个内置账号</SubtleChip>
              {!canManage && <SubtleChip>只读</SubtleChip>}
            </div>
            <Space wrap>
              <Input.Search
                aria-label="筛选内置账号"
                placeholder="搜索用户名或显示名"
                allowClear
                style={{ width: 220 }}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
              <Select
                aria-label="按角色筛选"
                allowClear
                placeholder="全部角色"
                style={{ width: 150 }}
                value={roleFilter || undefined}
                options={roleOptions}
                onChange={(value?: string) => setRoleFilter(value || "")}
              />
              <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>
                刷新
              </Button>
              {canManage && (
                <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
                  新建用户
                </Button>
              )}
            </Space>
          </>
        }
      >
        <Table<LocalUser>
          rowKey="id"
          size="small"
          loading={loading}
          dataSource={filtered}
          columns={columns}
          pagination={{ pageSize: 12 }}
          scroll={{ x: 860 }}
          locale={{ emptyText: "暂无内置账号" }}
        />
      </TableCard>

      <Drawer
        title={editing ? `编辑用户 · ${editing.username}` : "新建内置用户"}
        open={drawerOpen}
        width={480}
        destroyOnHidden
        onClose={() => setDrawerOpen(false)}
        extra={
          <Space>
            <Button onClick={() => setDrawerOpen(false)}>取消</Button>
            <Button type="primary" loading={saving} disabled={!canManage} onClick={() => void submitUser()}>
              {editing ? "保存修改" : "创建用户"}
            </Button>
          </Space>
        }
      >
        <Form form={userForm} layout="vertical" disabled={!canManage}>
          <Form.Item
            name="username"
            label="用户名"
            rules={[
              { required: true, message: "请输入用户名" },
              {
                pattern: /^[a-z0-9][a-z0-9._-]{2,63}$/,
                message: "3-64 位小写字母、数字、点、下划线或连字符，需以字母或数字开头",
              },
            ]}
          >
            <Input disabled={Boolean(editing)} placeholder="alice.ops" autoComplete="off" />
          </Form.Item>
          <Form.Item
            name="displayName"
            label="显示名称"
            rules={[{ max: 120, message: "最多 120 个字符" }]}
          >
            <Input placeholder="Alice（构建运维）" />
          </Form.Item>
          <Form.Item name="role" label="角色" rules={[{ required: true }]}>
            <Select options={roleOptions} />
          </Form.Item>
          {!editing && (
            <Form.Item
              name="password"
              label="初始密码"
              rules={[
                { required: true, message: "请输入初始密码" },
                { min: 8, message: "密码长度至少 8 位" },
                { max: 72, message: "密码长度不超过 72 位" },
              ]}
            >
              <Input.Password placeholder="至少 8 位字符" autoComplete="new-password" />
            </Form.Item>
          )}
          <Form.Item name="enabled" label="账号状态" valuePropName="checked">
            <Switch checkedChildren="启用" unCheckedChildren="停用" />
          </Form.Item>
          <Form.Item name="mustChangePassword" label="下次登录提示修改密码" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Drawer>

      <Modal
        title={resetTarget ? `重置密码 · ${resetTarget.username}` : "重置密码"}
        open={Boolean(resetTarget)}
        destroyOnHidden
        onCancel={() => {
          setResetTarget(null);
        }}
        okText="确认重置"
        cancelText="取消"
        confirmLoading={saving}
        onOk={() => void submitResetPassword()}
      >
        <Form form={resetForm} layout="vertical">
          <Form.Item
            name="newPassword"
            label="新密码"
            rules={[
              { required: true, message: "请输入新密码" },
              { min: 8, message: "密码长度至少 8 位" },
              { max: 72, message: "密码长度不超过 72 位" },
            ]}
          >
            <Input.Password placeholder="至少 8 位字符" autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="mustChangePassword" label="下次登录提示修改密码" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}
