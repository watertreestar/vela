import { useEffect, useMemo, useState } from "react";
import { AutoComplete, Button, Drawer, Empty, Form, Input, Popconfirm, Select, Space, Switch, Table, Tabs, Tag, Typography } from "antd";
import { InlineNotice } from "./InlineNotice";
import { MonoText, PrimaryCell, SubtleChip, TableCard } from "./TablePrimitives";
import { CopyOutlined, DeleteOutlined, PlusOutlined } from "@ant-design/icons";
import type { DockerWorkload, JSONObject, SystemdWorkload, Workload } from "../types/vela";
import { formatRuntimeLabel } from "../lib/statusLabels";
import "./advanced-workload-editor.css";

const { Text, Title } = Typography;

interface ExtendedDockerWorkload extends DockerWorkload {
  containerName?: string;
  image?: string;
  command?: string;
  dependsOn?: string[];
  environment?: Record<string, string>;
  ports?: string[];
  restart?: string;
  volumes?: string[];
}

interface EditableWorkload extends Workload {
  id?: string;
  runtime?: string;
  component?: string;
  module?: string;
  docker?: ExtendedDockerWorkload;
  systemd?: SystemdWorkload;
}

interface ParsedManifest extends JSONObject {
  components?: Array<{ id?: string }>;
  workloads?: EditableWorkload[];
}

type PatchWorkloadFn = (path: string[], value: unknown) => void;

const splitList = (value: string): string[] =>
  String(value || "")
    .split("\n")
    .map((item) => item.trim())
    .filter(Boolean);

const asText = (value: unknown): string => (Array.isArray(value) ? value.join("\n") : "");

const emptyDocker: ExtendedDockerWorkload = {
  containerName: "",
  image: "",
  command: "",
  dependsOn: [],
  environment: {},
  ports: [],
  restart: "",
  volumes: [],
};

const emptySystemd: SystemdWorkload = {
  unitName: "",
  description: "",
  user: "",
  group: "",
  workingDirectory: "",
  execStart: "",
  execStop: "",
  restart: "",
  after: [],
  wantedBy: "",
  environment: {},
  environmentFile: "",
};

interface JsonObjectFieldProps {
  value?: Record<string, string>;
  onChange: (next: JSONObject) => void;
  placeholder?: string;
}

function JsonObjectField({ value, onChange, placeholder }: JsonObjectFieldProps) {
  const [jsonMode, setJsonMode] = useState(false);
  const [draft, setDraft] = useState(() => JSON.stringify(value || {}, null, 2));
  const [error, setError] = useState("");
  const [newKey, setNewKey] = useState("");
  const [newVal, setNewVal] = useState("");
  useEffect(() => {
    setDraft(JSON.stringify(value || {}, null, 2));
    setError("");
  }, [value]);
  const entries = Object.entries(value || {});
  const commit = () => {
    try {
      const parsed: unknown = JSON.parse(draft || "{}");
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
        onChange(parsed as JSONObject);
        setError("");
      } else {
        setError("必须是 JSON 对象。");
      }
    } catch {
      setError("请输入有效 JSON；修正后失焦即可应用。");
    }
  };
  const updateEntry = (key: string, nextVal: string) => {
    onChange({ ...(value || {}), [key]: nextVal });
  };
  const removeEntry = (key: string) => {
    const next = { ...(value || {}) };
    delete next[key];
    onChange(next);
  };
  const addEntry = () => {
    const trimmed = newKey.trim();
    if (!trimmed) return;
    onChange({ ...(value || {}), [trimmed]: newVal });
    setNewKey("");
    setNewVal("");
  };
  return (
    <Space direction="vertical" size={8} style={{ width: "100%" }}>
      <Space size={8} align="center">
        <Switch size="small" aria-label="环境变量 JSON 源码模式" checked={jsonMode} onChange={setJsonMode} />
        <Text type="secondary">{jsonMode ? "JSON 源码编辑" : "结构化键值编辑"}</Text>
      </Space>
      {jsonMode ? (
        <div>
          <Input.TextArea
            aria-label="环境变量 JSON"
            value={draft}
            autoSize={{ minRows: 3, maxRows: 8 }}
            onChange={(event) => setDraft(event.target.value)}
            onBlur={commit}
            placeholder={placeholder}
          />
          {error && (
            <Text type="danger" className="advanced-workload-error">
              {error}
            </Text>
          )}
        </div>
      ) : (
        <Space direction="vertical" size={6} style={{ width: "100%" }}>
          {entries.map(([k, v]) => (
            <Space key={k} size={6} style={{ width: "100%", display: "flex" }}>
              <Input size="small" aria-label={`环境变量名 ${k}`} value={k} disabled style={{ width: 170 }} />
              <Input
                size="small"
                aria-label={`环境变量值 ${k}`}
                value={String(v ?? "")}
                onChange={(event) => updateEntry(k, event.target.value)}
                style={{ flex: 1 }}
              />
              <Button
                size="small"
                danger
                icon={<DeleteOutlined />}
                aria-label={`删除环境变量 ${k}`}
                onClick={() => removeEntry(k)}
              />
            </Space>
          ))}
          <Space size={6} style={{ width: "100%", display: "flex" }}>
            <Input
              size="small"
              aria-label="新增环境变量名"
              placeholder="变量名，如 CUSTOMER_NAME"
              value={newKey}
              onChange={(event) => setNewKey(event.target.value)}
              style={{ width: 170 }}
            />
            <Input
              size="small"
              aria-label="新增环境变量值"
              placeholder="变量值，如 {{customer.name}}"
              value={newVal}
              onChange={(event) => setNewVal(event.target.value)}
              onPressEnter={addEntry}
              style={{ flex: 1 }}
            />
            <Button size="small" icon={<PlusOutlined />} aria-label="添加环境变量" disabled={!newKey.trim()} onClick={addEntry}>
              添加
            </Button>
          </Space>
        </Space>
      )}
    </Space>
  );
}

export interface AdvancedWorkloadEditorProps {
  manifestText: string;
  onChange: (nextManifestText: string) => void;
  disabled?: boolean;
}

export function AdvancedWorkloadEditor({ manifestText, onChange, disabled }: AdvancedWorkloadEditorProps) {
  const [selectedId, setSelectedId] = useState("");
  const [drawerOpen, setDrawerOpen] = useState(false);
  const parsed = useMemo<ParsedManifest | null>(() => {
    try {
      const result: unknown = JSON.parse(manifestText);
      if (result && typeof result === "object" && !Array.isArray(result)) {
        return result as ParsedManifest;
      }
      return null;
    } catch {
      return null;
    }
  }, [manifestText]);
  const workloads = Array.isArray(parsed?.workloads) ? parsed.workloads : [];
  const componentOptions = useMemo(
    () =>
      (Array.isArray(parsed?.components) ? parsed.components : [])
        .map((item) => item.id || "")
        .filter(Boolean)
        .map((id) => ({ value: id })),
    [parsed],
  );
  useEffect(() => {
    if (!workloads.some((item) => item.id === selectedId)) {
      setSelectedId(workloads[0]?.id || "");
    }
  }, [manifestText]);
  const selectedIndex = workloads.findIndex((item) => item.id === selectedId);
  const workload = selectedIndex >= 0 ? workloads[selectedIndex] : null;
  const patch: PatchWorkloadFn = (path, value) => {
    if (!parsed || selectedIndex < 0 || path.length === 0) return;
    const next = structuredClone(parsed);
    if (!Array.isArray(next.workloads) || !next.workloads[selectedIndex]) return;
    let target = next.workloads[selectedIndex] as Record<string, unknown>;
    for (const key of path.slice(0, -1)) {
      const existing = target[key];
      if (!existing || typeof existing !== "object" || Array.isArray(existing)) {
        target[key] = {};
      }
      target = target[key] as Record<string, unknown>;
    }
    const lastKey = path[path.length - 1];
    target[lastKey] = value;
    onChange(JSON.stringify(next, null, 2));
  };
  const addWorkload = () => {
    if (!parsed) return;
    const next = structuredClone(parsed);
    next.workloads ||= [];
    const id = `workload-${next.workloads.length + 1}`;
    next.workloads.push({ id, runtime: "docker", component: "", docker: { ...emptyDocker } });
    onChange(JSON.stringify(next, null, 2));
    setSelectedId(id);
    setDrawerOpen(true);
  };
  const cloneWorkload = (source: EditableWorkload) => {
    if (!parsed) return;
    const next = structuredClone(parsed);
    next.workloads ||= [];
    const base = source.id || "workload";
    let candidate = `${base}-copy`;
    let idx = 2;
    while (next.workloads.some((item) => item.id === candidate)) {
      candidate = `${base}-copy-${idx++}`;
    }
    next.workloads.push({ ...structuredClone(source), id: candidate });
    onChange(JSON.stringify(next, null, 2));
    setSelectedId(candidate);
    setDrawerOpen(true);
  };
  const removeWorkload = (targetId: string) => {
    if (!parsed) return;
    const next = structuredClone(parsed);
    next.workloads = (next.workloads || []).filter((item) => item.id !== targetId);
    onChange(JSON.stringify(next, null, 2));
    if (selectedId === targetId) {
      setDrawerOpen(false);
    }
  };
  if (!parsed) {
    return (
      <InlineNotice inline tone="warning" title="工作负载编辑器需要有效的产品配置 JSON" detail="请修正产品配置 JSON 后再编辑工作负载。" />
    );
  }
  return (
    <section className="advanced-workload-editor">
      <header>
        <span />
        <Button type="primary" icon={<PlusOutlined />} disabled={disabled} onClick={addWorkload}>
          添加工作负载
        </Button>
      </header>
      {!workloads.length ? (
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚无工作负载" />
      ) : (
        <TableCard>
          <Table<EditableWorkload>
            size="small"
            rowKey={(item) => item.id || `${item.runtime || "workload"}-${item.component || ""}`}
            pagination={false}
            dataSource={workloads}
            columns={[
              {
                title: "工作负载 / 关联组件",
                dataIndex: "id",
                render: (v: string | undefined, item) => (
                  <PrimaryCell
                    title={v || "—"}
                    badge={<SubtleChip tone={item.runtime === "systemd" ? "info" : "default"}>{formatRuntimeLabel(item.runtime || "docker")}</SubtleChip>}
                    subtitle={item.component ? `组件：${item.component}` : "未绑定组件"}
                    monoSubtitle
                  />
                ),
              },
              { title: "模块条件", dataIndex: "module", render: (v?: string) => (v ? <MonoText>{v}</MonoText> : "—") },
              {
                title: "操作",
                key: "actions",
                align: "right",
                width: 210,
                render: (_, item) => (
                  <span className="vela-table-actions">
                    <Button type="text" size="small" onClick={() => { setSelectedId(item.id || ""); setDrawerOpen(true); }}>
                      编辑
                    </Button>
                    <Button
                      type="text"
                      size="small"
                      icon={<CopyOutlined />}
                      disabled={disabled}
                      onClick={() => cloneWorkload(item)}
                    >
                      复制
                    </Button>
                    <Popconfirm
                      title={`确认删除工作负载「${item.id || "未命名"}」？`}
                      onConfirm={() => removeWorkload(item.id || "")}
                    >
                      <Button type="text" size="small" danger icon={<DeleteOutlined />} disabled={disabled}>
                        删除
                      </Button>
                    </Popconfirm>
                  </span>
                ),
              },
            ]}
          />
        </TableCard>
      )}
      <Drawer
        title={workload ? `编辑工作负载 · ${workload.id || ""}` : "编辑工作负载"}
        open={drawerOpen && Boolean(workload)}
        onClose={() => setDrawerOpen(false)}
        width={580}
      >
        {workload && (
          <Form layout="vertical" disabled={disabled}>
            <div className="advanced-workload-grid">
              <Form.Item label="工作负载 ID">
                <Input value={workload.id || ""} onChange={(event) => patch(["id"], event.target.value)} />
              </Form.Item>
              <Form.Item label="关联组件">
                <AutoComplete
                  value={workload.component || ""}
                  options={componentOptions}
                  placeholder="选择或输入组件 ID"
                  onChange={(value) => patch(["component"], value)}
                />
              </Form.Item>
              <Form.Item label="模块条件">
                <Input
                  value={workload.module || ""}
                  onChange={(event) => patch(["module"], event.target.value)}
                  placeholder="例如 map"
                />
              </Form.Item>
              <Form.Item label="运行时">
                <Select
                  value={workload.runtime || "docker"}
                  options={[
                    { value: "docker", label: "Docker" },
                    { value: "systemd", label: "systemd" },
                  ]}
                  onChange={(value: string) => patch(["runtime"], value)}
                />
              </Form.Item>
            </div>
            {workload.runtime === "systemd" ? (
              <SystemdFields value={workload.systemd || emptySystemd} patch={patch} />
            ) : (
              <DockerFields value={workload.docker || emptyDocker} patch={patch} />
            )}
          </Form>
        )}
      </Drawer>
    </section>
  );
}

interface DockerFieldsProps {
  value: ExtendedDockerWorkload;
  patch: PatchWorkloadFn;
}

function DockerFields({ value, patch }: DockerFieldsProps) {
  return (
    <Tabs
      items={[
        {
          key: "docker",
          label: "Docker 高级字段",
          children: (
            <div className="advanced-workload-grid">
              <Form.Item label="容器名称">
                <Input
                  value={value.containerName || ""}
                  onChange={(event) => patch(["docker", "containerName"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="镜像地址">
                <Input value={value.image || ""} onChange={(event) => patch(["docker", "image"], event.target.value)} />
              </Form.Item>
              <Form.Item label="重启策略">
                <Input
                  value={value.restart || ""}
                  onChange={(event) => patch(["docker", "restart"], event.target.value)}
                  placeholder="unless-stopped"
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="启动命令">
                <Input
                  value={value.command || ""}
                  onChange={(event) => patch(["docker", "command"], event.target.value)}
                  placeholder="例如 /app/server --config /etc/app.yaml"
                />
              </Form.Item>
              <Form.Item label="依赖服务（每行一个）">
                <Input.TextArea
                  value={asText(value.dependsOn)}
                  onChange={(event) => patch(["docker", "dependsOn"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="端口映射（每行一个）">
                <Input.TextArea
                  value={asText(value.ports)}
                  onChange={(event) => patch(["docker", "ports"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="数据卷挂载（每行一个）">
                <Input.TextArea
                  value={asText(value.volumes)}
                  onChange={(event) => patch(["docker", "volumes"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="环境变量">
                <JsonObjectField
                  value={value.environment}
                  onChange={(next) => patch(["docker", "environment"], next)}
                  placeholder='{"CUSTOMER_NAME":"{{customer.name}}"}'
                />
              </Form.Item>
            </div>
          ),
        },
      ]}
    />
  );
}

interface SystemdFieldsProps {
  value: SystemdWorkload;
  patch: PatchWorkloadFn;
}

function SystemdFields({ value, patch }: SystemdFieldsProps) {
  return (
    <Tabs
      items={[
        {
          key: "systemd",
          label: "systemd 高级字段",
          children: (
            <div className="advanced-workload-grid">
              <Form.Item label="服务单元名">
                <Input
                  value={value.unitName || ""}
                  onChange={(event) => patch(["systemd", "unitName"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="服务说明">
                <Input
                  value={value.description || ""}
                  onChange={(event) => patch(["systemd", "description"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="运行用户">
                <Input value={value.user || ""} onChange={(event) => patch(["systemd", "user"], event.target.value)} />
              </Form.Item>
              <Form.Item label="运行用户组">
                <Input
                  value={value.group || ""}
                  onChange={(event) => patch(["systemd", "group"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="工作目录">
                <Input
                  value={value.workingDirectory || ""}
                  onChange={(event) => patch(["systemd", "workingDirectory"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="启动命令（ExecStart）">
                <Input
                  value={value.execStart || ""}
                  onChange={(event) => patch(["systemd", "execStart"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="停止命令（ExecStop）">
                <Input
                  value={value.execStop || ""}
                  onChange={(event) => patch(["systemd", "execStop"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="重启策略">
                <Input
                  value={value.restart || ""}
                  onChange={(event) => patch(["systemd", "restart"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="前置依赖（After，每行一个）">
                <Input.TextArea
                  value={asText(value.after)}
                  onChange={(event) => patch(["systemd", "after"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="目标单元（WantedBy）">
                <Input
                  value={value.wantedBy || ""}
                  onChange={(event) => patch(["systemd", "wantedBy"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="环境变量文件">
                <Input
                  value={value.environmentFile || ""}
                  onChange={(event) => patch(["systemd", "environmentFile"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="环境变量（JSON）">
                <JsonObjectField
                  value={value.environment}
                  onChange={(next) => patch(["systemd", "environment"], next)}
                  placeholder='{"LSAP_PROFILE":"{{profile}}"}'
                />
              </Form.Item>
            </div>
          ),
        },
      ]}
    />
  );
}
