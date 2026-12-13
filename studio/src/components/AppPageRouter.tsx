import { useEffect, useState } from "react";
import { Breadcrumb, Button, Space, Table, Tabs, Typography } from "antd";
import { ArrowLeftOutlined } from "@ant-design/icons";
import { can, when } from "../lib/appPermissions";
import { navMenuKey } from "../lib/appRoutes";
import type { PageProps } from "../lib/appTypes";
import { formatTargetLabel } from "../lib/statusLabels";
import type { BuildRecord } from "../types/vela";
import { AutomationWorkflowPage } from "./AutomationWorkflowPage";
import { BuildTable } from "./BuildsPage";
import { ComponentDeliveryPage, isRepositoryTab } from "./ComponentDeliveryPage";
import { CreateForm } from "./CreateBuildPage";
import { GitLabIntegrationPage } from "./GitLabIntegrationPage";
import { GitLabProjectHubPage } from "./GitLabProjectHubPage";
import { NotificationRoutingPage } from "./NotificationRoutingPage";
import { OCIRegistryPage } from "./OCIRegistryPage";
import { Audit, LogsWorkspace, RunnerTable, Uploads } from "./OperationsViews";
import { Overview, StartBuild } from "./OverviewPage";
import { ProductReleasePage } from "./ProductReleasePage";
import { ProductsWorkbench } from "./ProductsWorkbenchPage";
import { SecretReferencePage } from "./SecretReferencePage";
import { SecuritySettingsPage } from "./SecuritySettingsPage";
import { PrimaryCell, TableCard } from "./TablePrimitives";
import { UserManagementPage } from "./UserManagementPage";

const { Text } = Typography;

export function Page(props: PageProps) {
  const { page } = props;
  const [integrationTab, setIntegrationTab] = useState("projects");
  const releaseId = props.resourceRoute.get("release") || "";
  const productId = props.resourceRoute.get("product") || "";
  const managedProjectId = props.resourceRoute.get("managedProject") || "";
  useEffect(() => {
    if (managedProjectId) setIntegrationTab("projects");
  }, [props.resourceRoute, managedProjectId]);
  if (page === "overview") return <Overview {...props} />;
  if (page === "create") {
    return (
      <Space direction="vertical" size={12} style={{ width: "100%" }}>
        <Breadcrumb
          items={[
            {
              title: (
                <Button
                  type="link"
                  size="small"
                  icon={<ArrowLeftOutlined />}
                  style={{ padding: 0 }}
                  onClick={() => props.changePage("builds")}
                >
                  安装包构建
                </Button>
              ),
            },
            { title: "发起构建" },
          ]}
        />
        {props.resourceRoute.get("fromRelease") && (
          <Button type="link" onClick={() => props.changePage("releases", { product: productId, release: props.resourceRoute.get("fromRelease") })}>
            返回发布单
          </Button>
        )}
        <CreateForm {...props} />
      </Space>
    );
  }
  if (page === "builds" || page === "logs") {
    return (
      <Tabs
        destroyOnHidden
        tabBarExtraContent={<StartBuild auth={props.auth} changePage={props.changePage} />}
        activeKey={page === "logs" ? "logs" : "builds"}
        onChange={(key) => props.changePage(key)}
        items={[
          { key: "builds", label: "构建记录", children: <BuildTable {...props} /> },
          {
            key: "logs",
            label: "日志与锁定",
            children: (
              <LogsWorkspace
                builds={props.allBuilds || props.builds}
                selectedBuildId={props.logBuildId}
                onSelectBuild={props.setLogBuildId}
              />
            ),
          },
        ]}
      />
    );
  }
  if (page === "releases") {
    return (
      <ProductReleasePage
        onDirtyChange={props.onNotesDirty}
        onBuild={
          can(props.auth, "build.create")
            ? (release, target) => {
                const product = props.products.find((p) => p.id === release.productId);
                if (!product) return;
                void props.selectProduct(product, true, { syncRoute: false, preset: { target, version: release.version, signing: release.windowsSigning } });
                props.changePage("create", { product: release.productId, target, version: release.version, fromRelease: release.id });
              }
            : undefined
        }
        onInspect={(id, channel) => {
          const build = (props.allBuilds || props.builds).find((item) => item.id === id);
          if (build) void props.inspect(build, { syncRoute: false, resetTab: true, channel });
          else props.changePage("builds", { build: id });
        }}
        onDownload={can(props.auth, "download.platform") ? props.download : undefined}
        key={`${productId}:${releaseId}:${props.inboxNavigation}`}
        products={props.products}
        builds={props.allBuilds || props.builds}
        auth={props.auth}
        initialReleaseId={releaseId}
        initialProductId={productId}
        windowsSigningConfigured={props.windowsSigningConfigured}
      />
    );
  }
  if (page === "storage" || page === "uploads" || page === "registries" || page === "repositories") {
    const asset = props.resourceRoute.get("asset");
    const settings = navMenuKey(page) === "repositories";
    const activeTab =
      page === "uploads" || page === "registries"
        ? page
        : settings
          ? asset && isRepositoryTab(asset)
            ? asset
            : "input"
          : asset === "requests" || asset === "packages"
            ? asset
            : "catalog";
    return (
      <ComponentDeliveryPage
        key={navMenuKey(page)}
        canManage={can(props.auth, "storage.manage")}
        canOperate={can(props.auth, "pipeline.trigger")}
        initialTab={activeTab}
        onTabSelect={(key) => {
          if (key === "uploads" || key === "registries") {
            props.changePage(key);
          } else if (isRepositoryTab(key)) {
            props.changePage("repositories", { asset: key === "input" ? null : key });
          } else {
            props.changePage("storage", { asset: key === "catalog" ? null : key });
          }
        }}
        uploadsTab={<Uploads {...props} uploads={props.uploads.filter((u) => !["final", "checksum"].includes(u.kind || ""))} />}
        packagesTab={
          <TableCard toolbar={<Text type="secondary">候选包用于 QA 验收。正式封包来自发布单，发布状态请到产品发布查看。</Text>}>
            <Table<BuildRecord>
              size="small"
              rowKey="id"
              scroll={{ x: 700 }}
              dataSource={(props.allBuilds || props.builds).filter((b) => b.status === "succeeded" && (b.artifactUri || b.downloadUrl))}
              locale={{ emptyText: "构建成功后的安装包会出现在这里" }}
              columns={[
                { title: "产品 / 版本", render: (_, b) => <PrimaryCell title={props.products.find((p) => p.id === b.productId)?.name || b.productId} subtitle={b.version} /> },
                { title: "平台", render: (_, b) => formatTargetLabel(b.target) },
                { title: "类型", render: (_, b) => (b.kind === "release_repackage" ? "正式封包" : "候选包") },
                { title: "构建时间", render: (_, b) => when(b.createdAt) },
                {
                  title: "操作",
                  align: "right",
                  render: (_, b) => (
                    <span className="vela-table-actions">
                      <Button type="text" size="small" onClick={() => void props.inspect(b, { syncRoute: false, resetTab: true })}>
                        详情
                      </Button>
                      <Button
                        type="text"
                        size="small"
                        disabled={!can(props.auth, b.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")}
                        onClick={() => void props.download(b)}
                      >
                        下载
                      </Button>
                    </span>
                  ),
                },
              ]}
            />
          </TableCard>
        }
        registriesTab={<OCIRegistryPage canManage={can(props.auth, "storage.manage")} />}
      />
    );
  }
  if (page === "products" || page === "overlays") {
    return <ProductsWorkbench {...props} initialSection={page === "overlays" ? "overlays" : "basics"} />;
  }
  if (page === "audit") return <Audit {...props.audit} />;
  if (page === "integrations") {
    return (
      <Tabs
        activeKey={integrationTab}
        onChange={setIntegrationTab}
        items={[
          {
            key: "projects",
            label: "项目中心",
            children: (
              <GitLabProjectHubPage
                key={`${managedProjectId || "list"}:${props.inboxNavigation}`}
                initialProjectId={managedProjectId}
                canManage={can(props.auth, "integration.manage")}
                canTrigger={can(props.auth, "pipeline.trigger")}
              />
            ),
          },
          {
            key: "legacy",
            label: "历史联动",
            children: (
              <GitLabIntegrationPage
                builds={props.allBuilds || props.builds}
                canTrigger={can(props.auth, "pipeline.trigger")}
                canManage={can(props.auth, "integration.manage")}
                onOpenBuild={(build: BuildRecord | undefined, buildId: string) => {
                  props.changePage("builds", { build: buildId });
                  if (build) void props.inspect(build, { syncRoute: false, resetTab: true });
                }}
              />
            ),
          },
        ]}
      />
    );
  }
  if (page === "runners" || page === "automation" || page === "notifications") {
    return (
      <Tabs
        destroyOnHidden
        activeKey={page}
        onChange={(key) => props.changePage(key)}
        items={[
          { key: "runners", label: "Runner 节点", children: <RunnerTable runners={props.runners} builds={props.allBuilds || props.builds} inspect={props.inspect} /> },
          { key: "automation", label: "交付工作流", children: <AutomationWorkflowPage canManage={can(props.auth, "security.manage")} /> },
          { key: "notifications", label: "通知路由", children: <NotificationRoutingPage canManage={can(props.auth, "security.manage")} /> },
        ]}
      />
    );
  }
  return (
    <Tabs
      destroyOnHidden
      activeKey={page === "users" || page === "secrets" ? page : "security"}
      onChange={(key) => props.changePage(key)}
      items={[
        { key: "users", label: "用户管理", children: <UserManagementPage canManage={can(props.auth, "security.manage")} currentUsername={props.auth.username} /> },
        { key: "secrets", label: "密钥引用", children: <SecretReferencePage canManage={can(props.auth, "secret.manage")} canVerify={can(props.auth, "secret.verify")} /> },
        { key: "security", label: "认证与密钥后端", children: <SecuritySettingsPage canManage={can(props.auth, "security.manage")} /> },
      ]}
    />
  );
}
