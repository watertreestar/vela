import { createContext, useContext, useEffect, useId, type ReactNode } from "react";
import { Button } from "antd";
import type { NotificationInstance } from "antd/es/notification/interface";
import { CloseOutlined, ExclamationCircleOutlined, InfoCircleOutlined } from "@ant-design/icons";
import "./inline-notice.css";

const StudioNotificationContext = createContext<NotificationInstance | null>(null);

export function StudioNotificationProvider({
  api,
  children,
}: {
  api: NotificationInstance | null;
  children: ReactNode;
}) {
  return <StudioNotificationContext.Provider value={api}>{children}</StudioNotificationContext.Provider>;
}

export interface InlineNoticeProps {
  tone?: "error" | "warning" | "info";
  title: ReactNode;
  detail?: ReactNode;
  code?: string | null;
  action?: ReactNode;
  onClose?: () => void;
  className?: string;
  /** Keep notice rendered inline (e.g. inside login or modal forms) instead of routing to top-right notification toast. */
  inline?: boolean;
}

function isAuthNoise(title: ReactNode, detail: ReactNode, code?: string | null): boolean {
  if (code === "AUTH_REQUIRED") return true;
  const text = `${typeof title === "string" ? title : ""} ${typeof detail === "string" ? detail : ""}`;
  return /AUTH_REQUIRED|请先登录后再继续|请登录后重试|请登录后访问工作台/.test(text);
}

/**
 * Unified error/status presentation:
 * - Suppresses bare AUTH_REQUIRED strips (handled globally by redirecting to /login).
 * - Routes workspace/operation notices to AntD top-right `notification` popups when inside `<App />`
 *   so errors have a clean dismissal & action flow without pushing page layouts down.
 * - Keeps compact inline rendering when `inline={true}` (login/modal forms) or in standalone component tests.
 */
export function InlineNotice({
  tone = "error",
  title,
  detail,
  code,
  action,
  onClose,
  className = "",
  inline = false,
}: InlineNoticeProps) {
  const notifyApi = useContext(StudioNotificationContext);
  const key = useId();
  const suppressAuth = !inline && isAuthNoise(title, detail, code);
  const useToast = Boolean(notifyApi && !inline && !suppressAuth);

  useEffect(() => {
    if (!useToast || !notifyApi) return;
    const method = tone === "info" ? "info" : tone === "warning" ? "warning" : "error";
    notifyApi[method]({
      key,
      message: title,
      description: detail || undefined,
      actions: action || undefined,
      placement: "topRight",
      duration: tone === "error" ? 6 : 4.5,
      onClose,
    });
  }, [useToast, notifyApi, key, tone, title, detail, action, onClose]);

  useEffect(() => {
    if (!useToast || !notifyApi) return;
    return () => {
      notifyApi.destroy(key);
    };
  }, [useToast, notifyApi, key]);

  if (suppressAuth || useToast) {
    return null;
  }

  return (
    <div
      role="alert"
      className={`vela-inline-notice is-${tone} ${className}`.trim()}
    >
      <span className="vela-inline-notice-icon" aria-hidden="true">
        {tone === "info" ? <InfoCircleOutlined /> : <ExclamationCircleOutlined />}
      </span>
      <div className="vela-inline-notice-body">
        <span className="vela-inline-notice-title">{title}</span>
        {detail && <span className="vela-inline-notice-detail">{detail}</span>}
        {code && <code className="vela-inline-notice-code">{code}</code>}
      </div>
      {(action || onClose) && (
        <div className="vela-inline-notice-actions">
          {action}
          {onClose && (
            <Button
              type="text"
              size="small"
              aria-label="关闭提示"
              icon={<CloseOutlined />}
              onClick={onClose}
            />
          )}
        </div>
      )}
    </div>
  );
}
