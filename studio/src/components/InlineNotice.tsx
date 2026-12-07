import type { ReactNode } from "react";
import { Button } from "antd";
import { CloseOutlined, ExclamationCircleOutlined, InfoCircleOutlined } from "@ant-design/icons";
import "./inline-notice.css";

export interface InlineNoticeProps {
  tone?: "error" | "warning" | "info";
  title: ReactNode;
  detail?: ReactNode;
  code?: string | null;
  action?: ReactNode;
  onClose?: () => void;
  className?: string;
}

/**
 * Low-weight inline status strip replacing loud full-width AntD error Alerts.
 * Keeps screen real estate calm (single compact row) while preserving accessibility (`role="alert"`).
 */
export function InlineNotice({
  tone = "error",
  title,
  detail,
  code,
  action,
  onClose,
  className = "",
}: InlineNoticeProps) {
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
