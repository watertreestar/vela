import React from "react";
import ReactDOM from "react-dom/client";
import { ConfigProvider, type ThemeConfig } from "antd";
import "antd/dist/reset.css";
import App from "./App";
import "./styles.css";

const theme: ThemeConfig = {
  token: {
    motion: false,
    colorPrimary: "#245fa6",
    colorInfo: "#245fa6",
    colorSuccess: "#27835f",
    colorWarning: "#c56a1a",
    colorError: "#c2413b",
    colorText: "#24282d",
    colorTextSecondary: "#626a73",
    colorBorder: "#e1e3e6",
    colorBgLayout: "#ffffff",
    colorBgContainer: "#ffffff",
    borderRadius: 5,
    controlHeight: 32,
    fontSize: 13,
    fontFamily: '"Segoe UI", "Microsoft YaHei", "PingFang SC", system-ui, sans-serif',
  },
  components: {
    Menu: {
      itemHeight: 34,
      itemBorderRadius: 4,
      itemSelectedBg: "#eef1f4",
      itemSelectedColor: "#24282d",
    },
    Table: {
      headerBg: "#f6f7f8",
      headerColor: "#626a73",
      cellPaddingBlock: 10,
      cellPaddingInline: 12,
    },
  },
};

const rootEl = document.getElementById("root");
if (rootEl) {
  ReactDOM.createRoot(rootEl).render(
    <React.StrictMode>
      <ConfigProvider theme={theme}>
        <App />
      </ConfigProvider>
    </React.StrictMode>,
  );
}
