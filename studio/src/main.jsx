import React from "react";
import ReactDOM from "react-dom/client";
import { ConfigProvider } from "antd";
import "antd/dist/reset.css";
import App from "./App.jsx";
import "./styles.css";

const theme = {
  token: {
    motion: false,
    colorPrimary: "#2f6fdb",
    colorInfo: "#2f6fdb",
    colorSuccess: "#27835f",
    colorWarning: "#c56a1a",
    colorError: "#c2413b",
    colorText: "#1f2937",
    colorTextSecondary: "#667085",
    colorBorder: "#dfe3e8",
    colorBgLayout: "#f3f5f8",
    colorBgContainer: "#ffffff",
    borderRadius: 6,
    controlHeight: 32,
    fontSize: 13,
    fontFamily: 'Inter, "Noto Sans SC", "PingFang SC", "Microsoft YaHei", system-ui, sans-serif',
  },
  components: {
    Menu: {
      itemHeight: 34,
      itemBorderRadius: 4,
      itemSelectedBg: "#edf4ff",
      itemSelectedColor: "#245fbd",
    },
    Table: {
      headerBg: "#f7f8fa",
      headerColor: "#667085",
      cellPaddingBlock: 10,
      cellPaddingInline: 12,
    },
  },
};

ReactDOM.createRoot(document.getElementById("root")).render(
  <React.StrictMode>
    <ConfigProvider theme={theme}>
      <App />
    </ConfigProvider>
  </React.StrictMode>,
);
