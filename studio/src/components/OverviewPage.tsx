import { Button, Empty, Space, Table, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { PlusOutlined, RightOutlined } from "@ant-design/icons";
import { when } from "../lib/appPermissions";
import type { BuildFilterKey, PageProps } from "../lib/appTypes";
import { formatProfileLabel, formatTargetLabel } from "../lib/statusLabels";
import type { BuildRecord } from "../types/vela";
import { buildStatus, GuardedButton, releaseGateStatus } from "./BuildCommon";
import { DeliveryTrend } from "./DeliveryTrend";
import { PrimaryCell, SubtleChip, TableCard } from "./TablePrimitives";

const { Title, Text } = Typography;

export function StartBuild({ auth, changePage }: Pick<PageProps, "auth" | "changePage">) {
  return (
    <GuardedButton
      auth={auth}
      permission="build.create"
      type="primary"
      icon={<PlusOutlined aria-hidden="true" />}
      onClick={() => changePage("create")}
    >
      发起构建
    </GuardedButton>
  );
}

export function Overview({
  auth,
  products,
  builds,
  runners,
  uploads,
  inspect,
  setBuildFilter,
  allBuilds,
  changePage,
}: Pick<PageProps, "auth" | "products" | "builds" | "runners" | "uploads" | "inspect" | "setBuildFilter" | "allBuilds" | "changePage">) {
  const records = allBuilds || builds;
  const pending = records.filter((b) => b.status === "pending_approval");
  const failed = records.filter((b) => ["failed", "canceled"].includes(b.status));
  const attention = [...pending, ...failed];
  const active = records.filter((b) => ["queued", "running"].includes(b.status));
  const awaitingQA = records.filter((b) => b.status === "succeeded" && b.qaQualification?.status !== "release_eligible");
  const releaseReady = records.filter((b) => b.releaseCheckSummary?.releaseReady || b.releaseReady);
  const blocked = records.filter((b) => b.status === "succeeded" && !(b.releaseCheckSummary?.releaseReady || b.releaseReady));
  const metrics: ReadonlyArray<readonly [string, number, BuildFilterKey]> = [
    ["需要处理", attention.length, "attention"],
    ["执行中", active.length, "active"],
    ["待 QA 验收", awaitingQA.length, "preview"],
    ["具备发布资格", releaseReady.length, "releaseReady"],
    ["发布阻塞", blocked.length, "blocked"],
  ];
  const recent = [...records].sort((a, b) => (Date.parse(b.updatedAt || "") || 0) - (Date.parse(a.updatedAt || "") || 0)).slice(0, 8);
  const queue = (filter: BuildFilterKey) => {
    setBuildFilter(filter, { sync: false });
    void changePage("builds", { filter, q: null });
  };
  const columns: ColumnsType<BuildRecord> = [
    {
      title: "构建 / 产品",
      ellipsis: true,
      render: (_value, build) => {
        const productName = products.find((item) => item.id === build.productId)?.name || build.productId;
        return (
          <PrimaryCell
            title={
              <Button type="link" size="small" onClick={() => void inspect(build)} aria-label={`查看构建 ${build.id}`}>
                {build.id}
              </Button>
            }
            subtitle={`${productName} · ${build.version || "—"}`}
          />
        );
      },
    },
    { title: "状态", width: "max(104px, 15%)", render: (_value, build) => buildStatus(build) },
    {
      title: "目标 / 环境",
      responsive: ["md"],
      width: "max(150px, 18%)",
      render: (_value, build) => (
        <Space size={4}>
          <SubtleChip>{formatTargetLabel(build.target)}</SubtleChip>
          <SubtleChip tone={build.profile === "prod" ? "accent" : "default"}>{formatProfileLabel(build.profile)}</SubtleChip>
        </Space>
      ),
    },
    { title: "发布门禁", responsive: ["sm"], width: "max(126px, 16%)", render: (_value, build) => releaseGateStatus(build) },
    {
      title: "更新时间",
      dataIndex: "updatedAt",
      responsive: ["lg"],
      align: "right",
      width: "max(150px, 18%)",
      render: (value?: string) => (
        <time className="vela-num-cell" dateTime={value || undefined}>
          {when(value)}
        </time>
      ),
    },
  ];
  return (
    <div className="vela-overview">
      <DeliveryTrend records={records} products={products}>
        <section className="vela-queue-summary" aria-label="发布流水线概览">
          <header>
            <strong>当前队列</strong>
            <small>全部产品 · 状态可重叠</small>
          </header>
          {metrics.map(([title, value, filter]) => (
            <Button
              type="text"
              className="vela-metric-btn"
              key={filter}
              data-alert={value > 0 && (filter === "attention" || filter === "blocked")}
              aria-label={`${title}：${value}，查看队列`}
              onClick={() => queue(filter)}
            >
              <span className="queue-name">{title}</span>
              <span className="queue-track" aria-hidden="true">
                <span style={{ width: `${records.length ? (value / records.length) * 100 : 0}%` }} />
              </span>
              <strong>{value}</strong>
              <RightOutlined aria-hidden="true" />
            </Button>
          ))}
        </section>
      </DeliveryTrend>
      <section className="vela-recent" aria-labelledby="recent-title">
        <TableCard
          toolbar={
            <>
              <div className="vela-table-card-toolbar-meta">
                <Title level={2} id="recent-title" style={{ margin: 0, fontSize: "var(--vela-text-section)", lineHeight: "22px" }}>
                  最近构建
                </Title>
                <Text type="secondary">最近更新的 {recent.length} 条</Text>
              </div>
              <div className="vela-table-card-toolbar-actions">
                <Button type="link" size="small" onClick={() => queue("all")}>
                  全部构建
                </Button>
                <StartBuild auth={auth} changePage={changePage} />
              </div>
            </>
          }
        >
          <Table<BuildRecord>
            size="small"
            rowKey="id"
            tableLayout="fixed"
            dataSource={recent}
            columns={columns}
            pagination={false}
            locale={{
              emptyText: (
                <Empty description="还没有构建记录，选择产品后发起第一次候选构建。" image={Empty.PRESENTED_IMAGE_SIMPLE} />
              ),
            }}
          />
        </TableCard>
      </section>
      <nav className="vela-resource-links" aria-label="平台资源">
        <span>平台资源</span>
        <Button type="text" size="small" onClick={() => changePage("products")}>
          产品定义 <strong>{products.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => changePage("runners")}>
          Runner <strong>{runners.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => changePage("uploads")}>
          上传制品 <strong>{uploads.length}</strong>
        </Button>
        <Button type="text" size="small" onClick={() => queue("all")}>
          构建记录 <strong>{records.length}</strong>
        </Button>
      </nav>
    </div>
  );
}
