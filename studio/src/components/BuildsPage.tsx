import { useEffect, useRef, useState } from "react";
import { Button, Dropdown, Empty, Space, Table, Typography, type MenuProps } from "antd";
import type { ColumnsType } from "antd/es/table";
import { can, when } from "../lib/appPermissions";
import type { BuildFilterKey, PageProps } from "../lib/appTypes";
import { formatProfileLabel, formatTargetLabel } from "../lib/statusLabels";
import type { BuildRecord } from "../types/vela";
import { buildActionItems, buildStatus, FieldLabel, releaseGateStatus } from "./BuildCommon";
import { MonoText, PrimaryCell, SubtleChip, TableCard } from "./TablePrimitives";

const { Text } = Typography;

export interface BuildTableProps
  extends Pick<PageProps, "builds" | "inspect" | "runAction" | "download" | "auth" | "allBuilds" | "buildFilter" | "setBuildFilter" | "busy"> {
  compact?: boolean;
}

export function BuildTable({
  builds,
  inspect,
  runAction,
  download,
  auth,
  allBuilds,
  buildFilter,
  setBuildFilter,
  busy,
  compact = false,
}: BuildTableProps) {
  const tableRoot = useRef<HTMLDivElement | null>(null);
  const [pageSize, setPageSize] = useState(8);
  useEffect(() => {
    const resize = () => {
      const table = tableRoot.current?.querySelector(".ant-table");
      if (!table) return;
      const rowHeight = Math.max(56, ...Array.from(table.querySelectorAll("tbody tr.ant-table-row"), (row) => row.getBoundingClientRect().height));
      const available = window.innerHeight - table.getBoundingClientRect().top - 144;
      setPageSize(Math.max(1, Math.min(12, Math.floor(available / rowHeight))));
    };
    resize();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(resize);
    if (tableRoot.current) observer?.observe(tableRoot.current);
    window.addEventListener("resize", resize);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", resize);
    };
  }, [builds, compact]);

  const filterOptions: ReadonlyArray<readonly [BuildFilterKey, string]> = [
    ["all", "全部"],
    ["attention", "待处理"],
    ["active", "执行中"],
    ["preview", "待 QA 验收"],
    ["validated", "已验证"],
    ["releaseReady", "可发布"],
    ["blocked", "发布阻塞"],
  ];

  const count = (key: BuildFilterKey) =>
    (allBuilds || builds).filter((b) => {
      const ready = Boolean(b.releaseCheckSummary?.releaseReady || b.releaseReady);
      return (
        key === "all" ||
        (key === "attention" && ["pending_approval", "failed", "canceled"].includes(b.status)) ||
        (key === "active" && ["queued", "running"].includes(b.status)) ||
        (key === "preview" && b.status === "succeeded" && b.qaQualification?.status !== "release_eligible") ||
        (key === "validated" && b.qaQualification?.status === "release_eligible") ||
        (key === "releaseReady" && ready) ||
        (key === "blocked" && b.status === "succeeded" && !ready)
      );
    }).length;

  const columns: ColumnsType<BuildRecord> = [
    {
      title: "构建 / 产品",
      dataIndex: "id",
      render: (v: string, r) => (
        <PrimaryCell
          title={
            <Button className="vela-build-id" type="link" size="small" title={v} onClick={() => void inspect(r)}>
              {v}
            </Button>
          }
          subtitle={[r.productId, r.version || "—", r.customer, r.runnerId].filter(Boolean).join(" · ")}
        />
      ),
    },
    {
      title: "目标 / 环境",
      width: 136,
      responsive: ["md"],
      render: (_value, r) => (
        <Space size={4}>
          <SubtleChip>{formatTargetLabel(r.target)}</SubtleChip>
          <SubtleChip tone={r.profile === "prod" ? "accent" : "default"}>{formatProfileLabel(r.profile)}</SubtleChip>
        </Space>
      ),
    },
    { title: "状态", width: 104, render: (_value, r) => buildStatus(r) },
    {
      title: <FieldLabel tip="列表展示服务端计算的门禁摘要；打开详情查看具体检查项。">发布门禁</FieldLabel>,
      width: 118,
      responsive: ["md"],
      render: (_value, r) => releaseGateStatus(r),
    },
    {
      title: "Runner",
      dataIndex: "runnerId",
      width: 124,
      ellipsis: true,
      responsive: ["xxl"],
      render: (v?: string) => <MonoText>{v || "—"}</MonoText>,
    },
    {
      title: "更新时间",
      dataIndex: "updatedAt",
      align: "right",
      width: 146,
      responsive: ["lg"],
      render: (v?: string) => <span className="vela-num-cell">{when(v)}</span>,
    },
    {
      title: "操作",
      align: "right",
      width: "var(--build-actions-width, 140px)",
      render: (_value, r) => {
        const items: MenuProps["items"] = buildActionItems(r, runAction, Boolean(busy)).map((item) => ({
          key: item.key,
          label: item.label,
          danger: item.danger,
          disabled: item.disabled || !can(auth, item.permission),
          onClick: item.onClick,
        }));
        return (
          <span className="vela-table-actions">
            <Button className="build-detail-action" type="text" size="small" onClick={() => void inspect(r)}>
              详情
            </Button>
            {items.length > 0 && (
              <Dropdown menu={{ items }}>
                <Button type="text" size="small">
                  操作
                </Button>
              </Dropdown>
            )}
            {(r.downloadUrl || r.artifactUri) && (
              <Button
                type="text"
                size="small"
                disabled={!can(auth, r.downloadPolicy === "restricted" ? "download.restricted" : "download.platform")}
                onClick={() => void download(r)}
              >
                下载
              </Button>
            )}
          </span>
        );
      },
    },
  ];

  const activeLabel = filterOptions.find(([key]) => key === buildFilter)?.[1] || "全部";
  return (
    <div ref={tableRoot} className="vela-build-table">
      <TableCard
        toolbar={
          setBuildFilter ? (
            <>
              <div className="vela-table-card-toolbar-meta">
                <Text strong>构建队列</Text>
                <Text type="secondary">
                  当前显示 {builds.length} 个构建 · 筛选：{activeLabel}
                </Text>
              </div>
              <Space wrap className="vela-build-filters" role="group" aria-label="构建状态筛选">
                {filterOptions.map(([key, label]) => (
                  <Button
                    key={key}
                    aria-pressed={buildFilter === key}
                    type="text"
                    size="small"
                    onClick={() => setBuildFilter(key)}
                  >
                    {label} <span>{count(key)}</span>
                  </Button>
                ))}
              </Space>
            </>
          ) : undefined
        }
      >
        <Table<BuildRecord>
          size="small"
          rowKey="id"
          tableLayout="fixed"
          dataSource={builds}
          columns={columns}
          locale={{
            emptyText: (
              <Empty description="当前筛选下没有构建；可切换状态或清除搜索条件" image={Empty.PRESENTED_IMAGE_SIMPLE} />
            ),
          }}
          pagination={compact ? false : { pageSize, showSizeChanger: false, showTotal: (total) => `共 ${total} 个构建` }}
        />
      </TableCard>
    </div>
  );
}
