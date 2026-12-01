import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Empty, Form, Input, Select, Space, Tabs, Tag, Typography } from "antd";
import { PlusOutlined } from "@ant-design/icons";
import type { DockerWorkload, JSONObject, SystemdWorkload, Workload } from "../types/vela";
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
  const [draft, setDraft] = useState(() => JSON.stringify(value || {}, null, 2));
  const [error, setError] = useState("");
  useEffect(() => {
    setDraft(JSON.stringify(value || {}, null, 2));
    setError("");
  }, [value]);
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
  return (
    <div>
      <Input.TextArea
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
  );
}

export interface AdvancedWorkloadEditorProps {
  manifestText: string;
  onChange: (nextManifestText: string) => void;
  disabled?: boolean;
}

export function AdvancedWorkloadEditor({ manifestText, onChange, disabled }: AdvancedWorkloadEditorProps) {
  const [selectedId, setSelectedId] = useState("");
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
  };
  if (!parsed) {
    return (
      <Alert
        type="info"
        showIcon
        message="高级工作负载编辑器等待有效 JSON"
        description="先修正上方 Manifest JSON 语法，再编辑 Docker 与 systemd 字段。"
      />
    );
  }
  return (
    <section className="advanced-workload-editor">
      <header>
        <div>
          <Text className="advanced-workload-kicker">结构化高级字段</Text>
          <Title level={2}>工作负载</Title>
          <Text type="secondary">此编辑器直接更新 Manifest JSON；未覆盖字段会保持不变。</Text>
        </div>
        <Button icon={<PlusOutlined />} disabled={disabled} onClick={addWorkload}>
          添加工作负载
        </Button>
      </header>
      {!workloads.length ? (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description="尚无工作负载；可创建 Docker 或 systemd 工作负载。"
        />
      ) : (
        <div className="advanced-workload-layout">
          <aside>
            {workloads.map((item, index) => (
              <button
                type="button"
                key={item.id ?? index}
                className={item.id === selectedId ? "is-active" : ""}
                onClick={() => setSelectedId(item.id || "")}
              >
                <strong>{item.id}</strong>
                <span>
                  {item.runtime} / {item.component || "未绑定组件"}
                </span>
              </button>
            ))}
          </aside>
          <main>
            {workload && (
              <>
                <div className="advanced-workload-title">
                  <Space>
                    <Tag>{workload.runtime}</Tag>
                    <Text strong>{workload.id}</Text>
                  </Space>
                </div>
                <Form layout="vertical" disabled={disabled}>
                  <div className="advanced-workload-grid">
                    <Form.Item label="工作负载 ID">
                      <Input value={workload.id || ""} onChange={(event) => patch(["id"], event.target.value)} />
                    </Form.Item>
                    <Form.Item label="关联组件">
                      <Input
                        value={workload.component || ""}
                        onChange={(event) => patch(["component"], event.target.value)}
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
              </>
            )}
          </main>
        </div>
      )}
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
              <Form.Item label="Container Name">
                <Input
                  value={value.containerName || ""}
                  onChange={(event) => patch(["docker", "containerName"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="Image">
                <Input value={value.image || ""} onChange={(event) => patch(["docker", "image"], event.target.value)} />
              </Form.Item>
              <Form.Item label="Restart Policy">
                <Input
                  value={value.restart || ""}
                  onChange={(event) => patch(["docker", "restart"], event.target.value)}
                  placeholder="unless-stopped"
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="Command">
                <Input
                  value={value.command || ""}
                  onChange={(event) => patch(["docker", "command"], event.target.value)}
                  placeholder="例如 /app/server --config /etc/app.yaml"
                />
              </Form.Item>
              <Form.Item label="Depends On（每行一个）">
                <Input.TextArea
                  value={asText(value.dependsOn)}
                  onChange={(event) => patch(["docker", "dependsOn"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="Ports（每行一个）">
                <Input.TextArea
                  value={asText(value.ports)}
                  onChange={(event) => patch(["docker", "ports"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="Volumes（每行一个）">
                <Input.TextArea
                  value={asText(value.volumes)}
                  onChange={(event) => patch(["docker", "volumes"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="Environment JSON">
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
              <Form.Item label="Unit Name">
                <Input
                  value={value.unitName || ""}
                  onChange={(event) => patch(["systemd", "unitName"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="Description">
                <Input
                  value={value.description || ""}
                  onChange={(event) => patch(["systemd", "description"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="User">
                <Input value={value.user || ""} onChange={(event) => patch(["systemd", "user"], event.target.value)} />
              </Form.Item>
              <Form.Item label="Group">
                <Input
                  value={value.group || ""}
                  onChange={(event) => patch(["systemd", "group"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="Working Directory">
                <Input
                  value={value.workingDirectory || ""}
                  onChange={(event) => patch(["systemd", "workingDirectory"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="ExecStart">
                <Input
                  value={value.execStart || ""}
                  onChange={(event) => patch(["systemd", "execStart"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="ExecStop">
                <Input
                  value={value.execStop || ""}
                  onChange={(event) => patch(["systemd", "execStop"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="Restart">
                <Input
                  value={value.restart || ""}
                  onChange={(event) => patch(["systemd", "restart"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="After（每行一个）">
                <Input.TextArea
                  value={asText(value.after)}
                  onChange={(event) => patch(["systemd", "after"], splitList(event.target.value))}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                />
              </Form.Item>
              <Form.Item label="WantedBy">
                <Input
                  value={value.wantedBy || ""}
                  onChange={(event) => patch(["systemd", "wantedBy"], event.target.value)}
                />
              </Form.Item>
              <Form.Item label="Environment File">
                <Input
                  value={value.environmentFile || ""}
                  onChange={(event) => patch(["systemd", "environmentFile"], event.target.value)}
                />
              </Form.Item>
              <Form.Item className="advanced-workload-wide" label="Environment JSON">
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
