import type { ReactNode } from "react";
import {
  AuditOutlined,
  BellOutlined,
  BuildOutlined,
  CloudServerOutlined,
  CloudUploadOutlined,
  CodeOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  FileTextOutlined,
  HistoryOutlined,
  LinkOutlined,
  PlusOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  UserOutlined,
} from "@ant-design/icons";
import { isRepositoryTab } from "../components/ComponentDeliveryPage";
import type { BrowserRouteState, BuildFilterKey, DetailTabKey, PageKey } from "./appTypes";

export type { BrowserRouteState, BuildFilterKey, DetailTabKey, PageKey } from "./appTypes";

export const pages: ReadonlyArray<readonly [PageKey, string, ReactNode]> = [
  ["overview", "总览", <DashboardOutlined />],
  ["create", "发起构建", <PlusOutlined />],
  ["builds", "安装包构建", <HistoryOutlined />],
  ["releases", "产品发布", <SafetyCertificateOutlined />],
  ["registries", "镜像仓库", <DatabaseOutlined />],
  ["runners", "执行与自动化", <BuildOutlined />],
  ["uploads", "手动上传", <CloudUploadOutlined />],
  ["products", "产品配置", <FileTextOutlined />],
  ["overlays", "覆盖配置", <SettingOutlined />],
  ["audit", "审计日志", <AuditOutlined />],
  ["integrations", "GitLab 联动", <LinkOutlined />],
  ["storage", "制品管理", <DatabaseOutlined />],
  ["repositories", "仓库设置", <CloudServerOutlined />],
  ["secrets", "密钥引用", <SafetyCertificateOutlined />],
  ["security", "账号与安全", <SettingOutlined />],
  ["users", "用户管理", <UserOutlined />],
  ["notifications", "通知路由", <BellOutlined />],
  ["automation", "交付工作流", <BuildOutlined />],
  ["logs", "日志与锁定", <CodeOutlined />],
];

export const pageGroups: ReadonlyArray<readonly [string, ReadonlyArray<PageKey>]> = [
  ["交付中心", ["overview", "builds", "releases"]],
  ["制品与配置", ["storage", "products", "integrations"]],
  ["平台治理", ["runners", "security", "audit"]],
  ["系统设置", ["repositories"]],
];

export function navMenuKey(page: PageKey): PageKey {
  if (page === "create" || page === "logs") return "builds";
  if (page === "uploads") return "storage";
  if (page === "registries") return "repositories";
  if (page === "overlays") return "products";
  if (page === "automation" || page === "notifications") return "runners";
  if (page === "users" || page === "secrets") return "security";
  return page;
}

const pageKeys = new Set<string>(pages.map(([key]) => key));
const buildFilterKeys = new Set<string>(["all", "attention", "active", "preview", "validated", "releaseReady", "blocked"]);
const detailTabKeys = new Set<string>(["logs", "graph", "automation", "release", "components", "workloads", "config", "lock", "repro", "evidence"]);

export function toPageKey(value: string): PageKey {
  return pageKeys.has(value) ? (value as PageKey) : "overview";
}

export function toBuildFilterKey(value: string): BuildFilterKey {
  return buildFilterKeys.has(value) ? (value as BuildFilterKey) : "all";
}

export function toDetailTabKey(value: string): DetailTabKey {
  return detailTabKeys.has(value) ? (value as DetailTabKey) : "logs";
}

export function readBrowserRoute(): BrowserRouteState {
  if (typeof window === "undefined") {
    return {
      page: "overview",
      search: "",
      buildFilter: "all",
      buildId: "",
      detailTab: "logs",
      productId: "",
      logBuildId: "",
      auditFilter: { action: "", resourceType: "", resourceId: "", buildId: "", productId: "", uploadId: "" },
    };
  }
  const segment = window.location.pathname.split("/").filter(Boolean).pop() || "overview";
  const params = new URLSearchParams(window.location.search);
  const filter = params.get("filter") || "all";
  const tab = params.get("tab") || "logs";
  return {
    page: segment === "storage" && isRepositoryTab(params.get("asset")) ? "repositories" : toPageKey(segment),
    search: params.get("q") || "",
    buildFilter: toBuildFilterKey(filter),
    buildId: params.get("build") || "",
    detailTab: toDetailTabKey(tab),
    productId: params.get("product") || "",
    logBuildId: params.get("logBuild") || "",
    auditFilter: {
      action: params.get("action") || "",
      resourceType: params.get("resourceType") || "",
      resourceId: params.get("resourceId") || "",
      buildId: params.get("buildId") || "",
      productId: params.get("productId") || "",
      uploadId: params.get("uploadId") || "",
    },
  };
}

export function routePath(page: string): string {
  return `/${pageKeys.has(page) ? page : "overview"}`;
}

export const agentPrompts: Record<PageKey, string[]> = {
  overview: ["检查当前工作台的首要风险", "解释下一步为什么优先", "给出今天的构建处理顺序"],
  create: ["检查当前构建输入", "找出构建输入中的风险", "解释这些 Workload 会如何运行"],
  builds: ["分析当前构建队列", "找出最值得先处理的失败", "总结发布门禁状态"],
  releases: ["检查发布单的文档与产物就绪状态", "解释 Stable 职责分离要求", "检查通道回滚历史"],
  registries: ["检查镜像仓库可用性", "解释镜像摘要锁定", "检查仓库凭据引用边界"],
  runners: ["检查 Runner 容量与异常", "解释当前调度状态", "给出扩容前检查清单"],
  uploads: ["检查制品保留与下载风险", "找出即将过期的制品", "解释上传策略"],
  products: ["检查产品配置的结构风险", "解释当前产品定义", "给出发布前配置检查项"],
  overlays: ["检查覆盖配置冲突", "解释配置合并优先级", "找出可能覆盖错误的字段"],
  audit: ["总结最近的高风险操作", "按关联 ID 串联审计事件", "生成审计检查清单"],
  integrations: ["检查 GitLab 流水线联动失败", "解释组件核验目录与原始浏览的区别", "追踪提交到 Vela 构建"],
  storage: ["查看已核验组件", "解释组件构建记录", "检查手动上传流程"],
  repositories: ["检查当前制品存储配置", "解释对象存储凭据边界", "给出切换存储前检查项"],
  secrets: ["检查密钥引用健康状态", "找出未验证或即将到期的引用", "解释密钥引用与密钥值的边界"],
  security: ["检查密钥后端配置", "解释启动信任根边界", "给出切换密钥后端前检查项"],
  users: ["检查当前内置账号与角色分布", "解释最小权限与管理员保护策略", "梳理账号启用与密码重置清单"],
  notifications: ["检查当前通知路由配置", "找出失败的通知投递", "解释路由与密钥引用边界"],
  automation: ["检查交付工作流结构", "解释节点执行边界", "找出可能阻塞交付的连接"],
  logs: ["定位当前日志中的失败线索", "解释构建快照与最终配置差异", "总结发布证据"],
};
