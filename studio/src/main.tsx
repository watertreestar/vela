import React from "react";
import ReactDOM from "react-dom/client";
import { ConfigProvider } from "antd";
import "@fontsource-variable/inter";
import "@fontsource-variable/noto-sans-sc";
import "@fontsource-variable/jetbrains-mono";
import "antd/dist/reset.css";
import "./theme/tokens.css";
import "./styles.css";
import App from "./App";
import { velaAntdTheme } from "./theme/tokens";

const rootEl = document.getElementById("root");
if (rootEl) {
  ReactDOM.createRoot(rootEl).render(
    <React.StrictMode>
      <ConfigProvider theme={velaAntdTheme} button={{ autoInsertSpace: false }}>
        <App />
      </ConfigProvider>
    </React.StrictMode>,
  );
}
