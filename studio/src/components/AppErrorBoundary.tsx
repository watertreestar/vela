import { Component, type ErrorInfo, type ReactNode } from "react";
import { Button, Result, Space, Typography } from "antd";

export interface AppErrorBoundaryProps {
  children: ReactNode;
  onError?: (error: Error, errorInfo: ErrorInfo) => void;
  onReset?: () => void;
  onNavigateOverview?: () => void;
  onReload?: () => void;
}

interface AppErrorBoundaryState {
  hasError: boolean;
  error: Error | null;
  showDetails: boolean;
}

function formatErrorSummary(error: Error | null): string {
  if (!error) return "未知渲染异常";
  const message = error.message?.trim();
  const name = error.name?.trim();
  if (name && name !== "Error" && message) {
    return `${name}: ${message}`;
  }
  return message || name || "未知渲染异常";
}

export class AppErrorBoundary extends Component<AppErrorBoundaryProps, AppErrorBoundaryState> {
  override state: AppErrorBoundaryState = {
    hasError: false,
    error: null,
    showDetails: false,
  };

  static getDerivedStateFromError(error: Error): Partial<AppErrorBoundaryState> {
    return {
      hasError: true,
      error,
      showDetails: false,
    };
  }

  override componentDidCatch(error: Error, errorInfo: ErrorInfo): void {
    console.error("[AppErrorBoundary]", error, errorInfo.componentStack);
    this.props.onError?.(error, errorInfo);
  }

  private handleReset = (): void => {
    this.setState({ hasError: false, error: null, showDetails: false });
    this.props.onReset?.();
  };

  private handleGoOverview = (): void => {
    if (this.props.onNavigateOverview) {
      this.props.onNavigateOverview();
    } else if (typeof window !== "undefined") {
      window.history.pushState({}, "", "/overview");
    }
    this.setState({ hasError: false, error: null, showDetails: false });
  };

  private handleReload = (): void => {
    if (this.props.onReload) {
      this.props.onReload();
    } else if (typeof window !== "undefined") {
      window.location.reload();
    }
  };

  private handleToggleDetails = (): void => {
    this.setState((prev) => ({ showDetails: !prev.showDetails }));
  };

  override render(): ReactNode {
    if (!this.state.hasError) {
      return this.props.children;
    }

    const summary = formatErrorSummary(this.state.error);
    return (
      <Result
        status="error"
        title="页面渲染遇到异常"
        subTitle="当前视图出现未预期错误，你可以重试当前视图、返回总览或刷新页面。"
        extra={
          <Space wrap>
            <Button type="primary" onClick={this.handleReset}>
              重试当前视图
            </Button>
            <Button onClick={this.handleGoOverview}>
              返回总览
            </Button>
            <Button onClick={this.handleReload}>
              刷新页面
            </Button>
            <Button type="link" onClick={this.handleToggleDetails}>
              {this.state.showDetails ? "收起错误详情" : "查看错误详情"}
            </Button>
          </Space>
        }
      >
        {this.state.showDetails ? (
          <Typography.Paragraph>
            <Typography.Text type="secondary">错误摘要：</Typography.Text>
            <Typography.Text code>{summary}</Typography.Text>
          </Typography.Paragraph>
        ) : null}
      </Result>
    );
  }
}
