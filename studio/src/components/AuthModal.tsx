import { Button, Form, Input, Modal, Select, Space, Tabs, Typography } from "antd";
import { oidcLoginConfigured, startOIDCLogin } from "../lib/api";
import { errorText, toErrorValue } from "../lib/appPermissions";
import type { ErrorLike } from "../lib/i18n";
import { ROLE_OPTIONS } from "../lib/statusLabels";
import type { AuthState, OIDCConfig } from "../types/vela";
import { FieldLabel } from "./BuildCommon";
import { InlineNotice } from "./InlineNotice";

const { Text } = Typography;

export interface AuthModalProps {
  open: boolean;
  forcePasswordChange: boolean;
  auth: AuthState;
  oidcConfig: OIDCConfig;
  authSubmitting: boolean;
  authModalError: string;
  onClearError: () => void;
  onError: (msg: string) => void;
  onClose: () => void;
  onLocalLogin: (values: { username?: string; password?: string }) => Promise<void>;
  onChangePassword: (values: { currentPassword?: string; newPassword?: string; confirmPassword?: string }) => Promise<void>;
  onSaveToken: (values: { token?: string; role: string }) => void;
  onLogout: () => Promise<void>;
}

export function AuthModal({
  open,
  forcePasswordChange,
  auth,
  oidcConfig,
  authSubmitting,
  authModalError,
  onClearError,
  onError,
  onClose,
  onLocalLogin,
  onChangePassword,
  onSaveToken,
  onLogout,
}: AuthModalProps) {
  return (
    <Modal
      title={forcePasswordChange ? "强制修改密码" : "登录与认证"}
      open={open || forcePasswordChange}
      closable={!forcePasswordChange}
      maskClosable={!forcePasswordChange}
      keyboard={!forcePasswordChange}
      onCancel={forcePasswordChange ? undefined : onClose}
      footer={null}
      destroyOnHidden
    >
      {authModalError && (
        <div style={{ marginBottom: 12 }}>
          <InlineNotice inline title={authModalError} onClose={onClearError} />
        </div>
      )}
      {forcePasswordChange ? (
        <Form layout="vertical" onFinish={(values) => void onChangePassword(values)}>
          <div style={{ marginBottom: 12 }}>
            <Text type="secondary">请先修改初始或重置密码后再继续操作。</Text>
          </div>
          <Form.Item name="currentPassword" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
            <Input.Password autoComplete="current-password" />
          </Form.Item>
          <Form.Item
            name="newPassword"
            label="新密码"
            rules={[
              { required: true, message: "请输入新密码" },
              { min: 8, message: "密码长度至少 8 位" },
              { max: 72, message: "密码长度不超过 72 位" },
            ]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Space wrap>
            <Button type="primary" htmlType="submit" loading={authSubmitting}>
              确认修改密码
            </Button>
            <Button danger disabled={authSubmitting} onClick={() => void onLogout()}>
              退出登录
            </Button>
          </Space>
        </Form>
      ) : (
        <Tabs
          defaultActiveKey="local"
          items={[
            {
              key: "local",
              label: "内置账号登录",
              children: (
                <Form layout="vertical" onFinish={(values) => void onLocalLogin(values)}>
                  <Form.Item name="username" label="用户名" rules={[{ required: true, message: "请输入用户名" }]}>
                    <Input autoComplete="username" placeholder="admin" />
                  </Form.Item>
                  <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                    <Input.Password autoComplete="current-password" placeholder="请输入密码" />
                  </Form.Item>
                  <Space wrap>
                    <Button type="primary" htmlType="submit" loading={authSubmitting}>
                      登录
                    </Button>
                    {oidcLoginConfigured(oidcConfig) && (
                      <Button onClick={() => void startOIDCLogin(oidcConfig).catch((e) => onError(errorText(toErrorValue(e) as ErrorLike)))}>
                        使用 OIDC 单点登录
                      </Button>
                    )}
                    {auth.token && (
                      <Button danger onClick={() => void onLogout()}>
                        退出登录
                      </Button>
                    )}
                  </Space>
                </Form>
              ),
            },
            {
              key: "token",
              label: "访问令牌",
              children: (
                <Form layout="vertical" initialValues={{ role: auth.role || "operator" }} onFinish={onSaveToken}>
                  <Form.Item
                    name="role"
                    label={<FieldLabel tip="界面角色仅预判按钮，服务端执行最终授权。">界面角色</FieldLabel>}
                    rules={[{ required: true }]}
                  >
                    <Select options={[...ROLE_OPTIONS]} />
                  </Form.Item>
                  <Form.Item name="token" label="访问令牌（Bearer Token）" rules={[{ required: true, message: "请输入访问令牌" }]}>
                    <Input.Password autoComplete="off" aria-label="访问令牌（Bearer Token）" placeholder="请输入 API 访问令牌" />
                  </Form.Item>
                  <Space wrap>
                    <Button type="primary" htmlType="submit">
                      保存令牌
                    </Button>
                    <Button danger disabled={!auth.token} onClick={() => void onLogout()}>
                      清除认证
                    </Button>
                    {oidcLoginConfigured(oidcConfig) && (
                      <Button onClick={() => void startOIDCLogin(oidcConfig).catch((e) => onError(errorText(toErrorValue(e) as ErrorLike)))}>
                        使用 OIDC 登录
                      </Button>
                    )}
                  </Space>
                </Form>
              ),
            },
            ...(auth.token && (auth.source === "local" || auth.authType === "local")
              ? [
                  {
                    key: "password",
                    label: "修改密码",
                    children: (
                      <Form layout="vertical" onFinish={(values) => void onChangePassword(values)}>
                        <Form.Item name="currentPassword" label="当前密码" rules={[{ required: true, message: "请输入当前密码" }]}>
                          <Input.Password autoComplete="current-password" />
                        </Form.Item>
                        <Form.Item
                          name="newPassword"
                          label="新密码"
                          rules={[
                            { required: true, message: "请输入新密码" },
                            { min: 8, message: "密码长度至少 8 位" },
                            { max: 72, message: "密码长度不超过 72 位" },
                          ]}
                        >
                          <Input.Password autoComplete="new-password" />
                        </Form.Item>
                        <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
                          <Input.Password autoComplete="new-password" />
                        </Form.Item>
                        <Button type="primary" htmlType="submit" loading={authSubmitting}>
                          更新密码
                        </Button>
                      </Form>
                    ),
                  },
                ]
              : []),
          ]}
        />
      )}
    </Modal>
  );
}
