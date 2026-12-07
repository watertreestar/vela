import { useState } from "react";
import { Button, Form, Input, Select } from "antd";
import { KeyOutlined, LockOutlined, LoginOutlined, UserOutlined } from "@ant-design/icons";
import { InlineNotice } from "./InlineNotice";
import { oidcLoginConfigured, startOIDCLogin } from "../lib/api";
import type { OIDCConfig } from "../types/vela";
import "./login-page.css";

export interface LoginPageProps {
  oidcConfig: OIDCConfig;
  submitting: boolean;
  error: string;
  onClearError: () => void;
  onLocalLogin: (values: { username?: string; password?: string }) => Promise<void>;
  onTokenLogin: (values: { token?: string; role: string }) => void;
  onError: (message: string) => void;
}

export function LoginPage({
  oidcConfig,
  submitting,
  error,
  onClearError,
  onLocalLogin,
  onTokenLogin,
  onError,
}: LoginPageProps) {
  const [mode, setMode] = useState<"local" | "token">("local");
  const showOidc = oidcLoginConfigured(oidcConfig);

  const handleOidc = () => {
    onClearError();
    void startOIDCLogin(oidcConfig).catch((cause) => {
      onError(cause instanceof Error ? cause.message : String(cause));
    });
  };

  return (
    <div className="vela-login-shell">
      <main className="vela-login-stage">
        <div className="vela-login-brand">
          <span className="vela-login-mark" aria-hidden="true">V</span>
          <span className="vela-login-wordmark">Vela</span>
        </div>

        <section className="vela-login-card" aria-label="登录工作台">
          <div className="vela-login-header">
            <h1 className="vela-login-title">
              {mode === "local" ? "登录工作台" : "使用访问令牌登录"}
            </h1>
            <p className="vela-login-subtitle">
              {mode === "local"
                ? "输入 Vela 账号和密码继续访问交付平台"
                : "填入服务端签发的访问令牌并指定界面角色"}
            </p>
          </div>

          {error && (
            <div className="vela-login-notice">
              <InlineNotice inline title={error} onClose={onClearError} />
            </div>
          )}

          {mode === "local" ? (
            <Form
              layout="vertical"
              requiredMark={false}
              onFinish={(values) => void onLocalLogin(values)}
              className="vela-login-form"
            >
              <Form.Item
                name="username"
                label="用户名"
                rules={[{ required: true, message: "请输入用户名" }]}
              >
                <Input
                  autoFocus
                  autoComplete="username"
                  prefix={<UserOutlined />}
                  placeholder="admin"
                />
              </Form.Item>
              <Form.Item
                name="password"
                label="密码"
                rules={[{ required: true, message: "请输入密码" }]}
              >
                <Input.Password
                  autoComplete="current-password"
                  prefix={<LockOutlined />}
                  placeholder="请输入密码"
                />
              </Form.Item>
              <div className="vela-login-actions">
                <Button type="primary" htmlType="submit" block loading={submitting}>
                  登录
                </Button>
                {showOidc && (
                  <Button block icon={<LoginOutlined />} disabled={submitting} onClick={handleOidc}>
                    使用 OIDC 单点登录
                  </Button>
                )}
              </div>
            </Form>
          ) : (
            <Form
              layout="vertical"
              requiredMark={false}
              initialValues={{ role: "operator" }}
              onFinish={onTokenLogin}
              className="vela-login-form"
            >
              <Form.Item
                name="token"
                label="访问令牌"
                rules={[{ required: true, message: "请输入访问令牌" }]}
              >
                <Input.Password
                  autoFocus
                  autoComplete="off"
                  prefix={<KeyOutlined />}
                  placeholder="Bearer Token"
                />
              </Form.Item>
              <Form.Item name="role" label="界面角色">
                <Select
                  options={[
                    { value: "admin", label: "管理员 (admin)" },
                    { value: "operator", label: "交付运维 (operator)" },
                    { value: "qa", label: "测试验收 (qa)" },
                    { value: "product", label: "产品经理 (product)" },
                    { value: "viewer", label: "只读成员 (viewer)" },
                  ]}
                />
              </Form.Item>
              <div className="vela-login-actions">
                <Button type="primary" htmlType="submit" block>
                  进入工作台
                </Button>
              </div>
            </Form>
          )}

          <div className="vela-login-switch">
            <Button
              type="link"
              size="small"
              style={{ paddingInline: 0, height: "auto" }}
              onClick={() => {
                onClearError();
                setMode((prev) => (prev === "local" ? "token" : "local"));
              }}
            >
              {mode === "local" ? "改用访问令牌登录" : "返回账号密码登录"}
            </Button>
          </div>
        </section>

        <p className="vela-login-footer">Vela · 软件交付与安装包构建平台</p>
      </main>
    </div>
  );
}
