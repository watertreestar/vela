import { useMemo, useState } from "react";
import { Button, Collapse, Drawer, Form, Input, InputNumber, Radio, Select, Space, Switch, Table, Tag, Typography } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import { can } from "../lib/appPermissions";
import type { OverlayKind, PageProps } from "../lib/appTypes";
import { formatProfileLabel } from "../lib/statusLabels";
import type { JSONObject, OverlayRecord } from "../types/vela";
import { GuardedButton } from "./BuildCommon";
import { asJson, inspectJson, JsonEditor } from "./JsonEditor";
import { PrimaryCell, SubtleChip, TableCard } from "./TablePrimitives";
import { useDiscardDialog } from "./useDiscardDialog";

const { Text } = Typography;

export function Overlays({ overlay, auth }: Pick<PageProps, "product" | "overlay" | "auth">) {
  const [kindFilter, setKindFilter] = useState<"all" | OverlayKind>("all");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const canWrite = can(auth, "overlay.write");
  const dirty = overlay.overlayDirty;
  const [saving, setSaving] = useState(false);
  const { confirmDiscard, discardHolder } = useDiscardDialog();
  const closeEditor = async () => {
    if (saving || (dirty && !(await confirmDiscard("覆盖配置")))) return;
    overlay.resetOverlay();
    setDrawerOpen(false);
  };
  const syntax = useMemo(() => inspectJson(overlay.overlayText), [overlay.overlayText]);

  const parsedOverlay = useMemo<JSONObject | null>(() => {
    if (!syntax.valid) return null;
    try {
      const value = JSON.parse(overlay.overlayText) as unknown;
      return value && typeof value === "object" && !Array.isArray(value) ? (value as JSONObject) : null;
    } catch {
      return null;
    }
  }, [overlay.overlayText, syntax.valid]);

  const rows = useMemo(() => {
    const profiles = (overlay.overlays.profiles || []).map((item) => ({ ...item, kind: "profiles" as OverlayKind }));
    const customers = (overlay.overlays.customers || []).map((item) => ({ ...item, kind: "customers" as OverlayKind }));
    const all = [...profiles, ...customers];
    return kindFilter === "all" ? all : all.filter((item) => item.kind === kindFilter);
  }, [overlay.overlays, kindFilter]);

  const patchOverlay = (updater: (current: JSONObject) => JSONObject) => {
    if (!canWrite) return;
    const base = parsedOverlay || {};
    overlay.setOverlayText(asJson(updater(base)));
  };

  const patchSection = (sectionKey: string, key: string, value: unknown) => {
    patchOverlay((current) => {
      const prevSection =
        current[sectionKey] && typeof current[sectionKey] === "object" && !Array.isArray(current[sectionKey])
          ? { ...(current[sectionKey] as JSONObject) }
          : {};
      if (value === "" || value === undefined || value === null) delete prevSection[key];
      else prevSection[key] = value;
      const next = { ...current };
      if (Object.keys(prevSection).length === 0) delete next[sectionKey];
      else next[sectionKey] = prevSection;
      return next;
    });
  };

  const openNew = () => {
    overlay.resetOverlay({ kind: kindFilter === "customers" ? "customers" : "profiles", name: "", text: "{}" });
    setDrawerOpen(true);
  };

  const openEdit = async (kind: OverlayKind, name: string) => {
    if (await overlay.loadOverlay(kind, name)) setDrawerOpen(true);
  };

  const customerCfg = (parsedOverlay?.customer as Record<string, unknown> | undefined) || {};
  const portsCfg = (parsedOverlay?.ports as Record<string, unknown> | undefined) || {};
  const dbCfg = (parsedOverlay?.database as Record<string, unknown> | undefined) || {};
  const modulesCfg = (parsedOverlay?.modules as Record<string, unknown> | undefined) || {};

  return (
    <div className="vela-overlays-workbench">
      <TableCard
        toolbar={
          <>
            <Radio.Group
              optionType="button"
              size="small"
              value={kindFilter}
              onChange={(event) => setKindFilter(event.target.value as "all" | OverlayKind)}
              options={[
                { value: "all", label: `全部 (${(overlay.overlays.profiles?.length || 0) + (overlay.overlays.customers?.length || 0)})` },
                { value: "profiles", label: `环境配置 (${overlay.overlays.profiles?.length || 0})` },
                { value: "customers", label: `客户覆盖 (${overlay.overlays.customers?.length || 0})` },
              ]}
            />
            <Button type="primary" icon={<PlusOutlined />} onClick={openNew}>
              新建覆盖
            </Button>
          </>
        }
      >
        <Table<OverlayRecord & { kind: OverlayKind }>
          size="small"
          rowKey={(item) => `${item.kind}:${item.name}`}
          dataSource={rows}
          pagination={false}
          locale={{ emptyText: "尚无覆盖配置，点击「新建覆盖」添加。" }}
          columns={[
            {
              title: "覆盖名称",
              dataIndex: "name",
              render: (name: string, item) => (
                <PrimaryCell
                  title={item.kind === "profiles" ? formatProfileLabel(name, true) : name}
                  subtitle={item.file || "—"}
                  monoSubtitle
                />
              ),
            },
            {
              title: "分类",
              dataIndex: "kind",
              width: 140,
              render: (kind: OverlayKind) => <SubtleChip tone={kind === "customers" ? "info" : "default"}>{kind === "customers" ? "客户覆盖" : "环境配置"}</SubtleChip>,
            },
            {
              title: "操作",
              key: "actions",
              align: "right",
              width: 96,
              render: (_, item) => (
                <span className="vela-table-actions">
                  <Button type="text" size="small" onClick={() => openEdit(item.kind, item.name)}>
                    编辑
                  </Button>
                </span>
              ),
            },
          ]}
        />
      </TableCard>
      {discardHolder}
      <Drawer
        title={overlay.overlayName ? `编辑覆盖 · ${overlay.overlayName}` : "新建覆盖"}
        open={drawerOpen}
        onClose={closeEditor}
        width={560}
        destroyOnHidden
        footer={
          <Space>
            <GuardedButton
              auth={auth}
              permission="overlay.write"
              type="primary"
              disabled={!syntax.valid || !overlay.overlayName.trim()}
              loading={saving}
              onClick={async () => {
                setSaving(true);
                try {
                  if (await overlay.saveOverlay()) setDrawerOpen(false);
                } finally {
                  setSaving(false);
                }
              }}
            >
              保存覆盖
            </GuardedButton>
            <Button disabled={saving} onClick={closeEditor}>取消</Button>
            {dirty && <Tag color="warning">未保存</Tag>}
          </Space>
        }
      >
        <Form layout="vertical" disabled={!canWrite || saving}>
          <div className="vela-form-grid">
            <Form.Item label="覆盖分类" required>
              <Select
                aria-label="覆盖分类"
                value={overlay.overlayKind}
                onChange={(value: OverlayKind) => overlay.setOverlayKind(value)}
                options={[
                  { value: "profiles", label: "环境配置" },
                  { value: "customers", label: "客户覆盖" },
                ]}
              />
            </Form.Item>
            <Form.Item label="名称" required>
              <Input
                aria-label="覆盖名称"
                placeholder="例如 staging 或 city-bank"
                value={overlay.overlayName}
                onChange={(event) => overlay.setOverlayName(event.target.value)}
              />
            </Form.Item>
            <Form.Item label="客户名称（可选）">
              <Input
                aria-label="覆盖客户名称"
                placeholder="例如 城市商业银行"
                value={typeof customerCfg.name === "string" ? customerCfg.name : ""}
                onChange={(event) => patchSection("customer", "name", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="授权类型（可选）">
              <Input
                aria-label="覆盖授权类型"
                placeholder="例如 enterprise"
                value={typeof customerCfg.license === "string" ? customerCfg.license : ""}
                onChange={(event) => patchSection("customer", "license", event.target.value)}
              />
            </Form.Item>
            <Form.Item label="Web 端口覆盖（可选）">
              <InputNumber
                aria-label="覆盖 Web 端口"
                min={1}
                max={65535}
                style={{ width: "100%" }}
                value={typeof portsCfg.web === "number" ? portsCfg.web : undefined}
                onChange={(value) => patchSection("ports", "web", value ?? undefined)}
              />
            </Form.Item>
            <Form.Item label="数据库密码策略（可选）">
              <Select
                aria-label="覆盖密码策略"
                allowClear
                placeholder="继承默认"
                value={typeof dbCfg.passwordPolicy === "string" ? dbCfg.passwordPolicy : undefined}
                onChange={(value: string | undefined) => patchSection("database", "passwordPolicy", value)}
                options={[
                  { value: "standard", label: "标准（Standard）" },
                  { value: "strong", label: "高强度（Strong）" },
                ]}
              />
            </Form.Item>
          </div>
          <div className="vela-overlay-modules">
            <Text type="secondary">功能模块开关</Text>
            <Space wrap size={16}>
              {(["camera", "push", "map"] as const).map((mod) => (
                <Space key={mod} size={6}>
                  <Switch
                    size="small"
                    aria-label={`模块 ${mod}`}
                    checked={Boolean(modulesCfg[mod])}
                    onChange={(checked) => patchSection("modules", mod, checked)}
                  />
                  <Text>{mod}</Text>
                </Space>
              ))}
            </Space>
          </div>
          <Collapse
            ghost
            size="small"
            style={{ marginTop: 12 }}
            items={[
              {
                key: "overlay-json",
                label: "高级覆盖 JSON",
                children: <JsonEditor label="覆盖配置 JSON" rows={12} value={overlay.overlayText} onChange={overlay.setOverlayText} />,
              },
            ]}
          />
        </Form>
      </Drawer>
    </div>
  );
}
