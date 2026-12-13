import React from "react";
import ReactDOM from "react-dom/client";
import { ConfigProvider } from "antd";
import zhCN from "antd/es/locale/zh_CN";
import "@fontsource-variable/inter";
import "@fontsource-variable/noto-sans-sc";
import "@fontsource-variable/jetbrains-mono";
import "antd/dist/reset.css";
import "./theme/tokens.css";
import "./styles.css";
import App from "./App";
import { AppErrorBoundary } from "./components/AppErrorBoundary";
import { velaAntdTheme } from "./theme/tokens";

const rootEl = document.getElementById("root");
if (rootEl) {
  ReactDOM.createRoot(rootEl).render(
    <React.StrictMode>
      <ConfigProvider locale={zhCN} theme={velaAntdTheme} button={{ autoInsertSpace: false }}>
        <AppErrorBoundary>
          <App />
        </AppErrorBoundary>
      </ConfigProvider>
    </React.StrictMode>,
  );
}
