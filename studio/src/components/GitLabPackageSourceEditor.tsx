import { useEffect, useMemo, useRef, useState } from "react";
import { Alert, Button, Descriptions, Form, Select, Space, Spin, Tag, Typography } from "antd";
import {
  listSourceProviderPackageFiles,
  listSourceProviderPackages,
  listSourceProviderProjects,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type {
  ComponentResolutionResult,
  ComponentSource,
  GitLabPackage,
  GitLabPackageFile,
  GitLabProject,
  SourceProvider,
} from "../types/vela";
import "./gitlab-package-source-editor.css";

const { Text } = Typography;

type LoadingKey = "providers" | "projects" | "packages" | "files" | "resolve";

export interface GitLabPackageSourceEditorProps {
  value?: ComponentSource;
  version?: string;
  onChange?: (source: ComponentSource) => void;
}

function messageFor(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  if (error && typeof error === "object" && "message" in error && typeof error.message === "string" && error.message) {
    return error.message;
  }
  return "GitLab 目录暂时不可用，请检查 Provider 配置后重试。";
}

export function GitLabPackageSourceEditor({
  value = {},
  version = "",
  onChange,
}: GitLabPackageSourceEditorProps) {
  const source: ComponentSource = { kind: "gitlab-package", ...value };
  const [providers, setProviders] = useState<SourceProvider[]>([]);
  const [projects, setProjects] = useState<GitLabProject[]>([]);
  const [packages, setPackages] = useState<GitLabPackage[]>([]);
  const [files, setFiles] = useState<GitLabPackageFile[]>([]);
  const [loading, setLoading] = useState<Partial<Record<LoadingKey, boolean>>>({});
  const [error, setError] = useState<string>("");
  const [resolution, setResolution] = useState<ComponentResolutionResult | null>(null);
  const requestSequence = useRef({ projects: 0, packages: 0, files: 0, resolve: 0 });
  const sourceRef = useRef<ComponentSource>(source);
  sourceRef.current = source;

  const setBusy = (key: LoadingKey, busy: boolean): void => {
    setLoading((current) => ({ ...current, [key]: busy }));
  };

  const update = (patch: Partial<ComponentSource>): void => {
    requestSequence.current.resolve += 1;
    setResolution(null);
    onChange?.({ ...sourceRef.current, ...patch, kind: "gitlab-package" });
  };

  useEffect(() => {
    let active = true;
    setBusy("providers", true);
    listSourceProviders()
      .then((items) => {
        if (!active) return;
        const gitlab = (items || []).filter((item) => item.kind === "gitlab" && item.enabled);
        setProviders(gitlab);
        if (!sourceRef.current.providerId && gitlab[0]) update({ providerId: gitlab[0].id });
      })
      .catch((cause: unknown) => {
        if (active) setError(messageFor(cause));
      })
      .finally(() => {
        if (active) setBusy("providers", false);
      });
    return () => {
      active = false;
    };
  }, []);

  const loadProjects = async (search = ""): Promise<void> => {
    if (!source.providerId) return;
    const request = ++requestSequence.current.projects;
    setBusy("projects", true);
    setError("");
    try {
      const page = await listSourceProviderProjects(source.providerId, { search, perPage: 50 });
      if (request === requestSequence.current.projects) setProjects(page.items || []);
    } catch (cause) {
      if (request === requestSequence.current.projects) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.projects) setBusy("projects", false);
    }
  };

  useEffect(() => {
    requestSequence.current.projects += 1;
    requestSequence.current.packages += 1;
    requestSequence.current.files += 1;
    setProjects([]);
    setPackages([]);
    setFiles([]);
    void loadProjects();
  }, [source.providerId]);

  const loadPackages = async (search = ""): Promise<void> => {
    if (!source.providerId || !source.project) return;
    const request = ++requestSequence.current.packages;
    setBusy("packages", true);
    setError("");
    try {
      const page = await listSourceProviderPackages(source.providerId, source.project, { search, perPage: 100 });
      if (request === requestSequence.current.packages) setPackages(page.items || []);
    } catch (cause) {
      if (request === requestSequence.current.packages) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.packages) setBusy("packages", false);
    }
  };

  useEffect(() => {
    requestSequence.current.packages += 1;
    requestSequence.current.files += 1;
    setPackages([]);
    setFiles([]);
    void loadPackages();
  }, [source.providerId, source.project]);

  const packageNames = useMemo(() => [...new Set(packages.map((item) => item.name))], [packages]);
  const versions = useMemo(
    () => packages.filter((item) => item.name === source.packageName),
    [packages, source.packageName],
  );
  const selectedPackage = versions.find((item) => item.version === source.packageVersion);

  useEffect(() => {
    const request = ++requestSequence.current.files;
    setFiles([]);
    if (!source.providerId || !source.project || !selectedPackage?.id) {
      setBusy("files", false);
      return;
    }
    setBusy("files", true);
    setError("");
    listSourceProviderPackageFiles(source.providerId, source.project, selectedPackage.id, { perPage: 100 })
      .then((page) => {
        if (request === requestSequence.current.files) setFiles(page.items || []);
      })
      .catch((cause: unknown) => {
        if (request === requestSequence.current.files) setError(messageFor(cause));
      })
      .finally(() => {
        if (request === requestSequence.current.files) setBusy("files", false);
      });
  }, [source.providerId, source.project, selectedPackage?.id]);

  const ready = Boolean(
    source.providerId && source.project && source.packageName && source.packageVersion && source.file,
  );

  const preview = async (): Promise<void> => {
    if (!ready) return;
    const request = ++requestSequence.current.resolve;
    const selectedSource = sourceRef.current;
    setBusy("resolve", true);
    setError("");
    setResolution(null);
    try {
      const nextResolution = await resolveComponentSource(selectedSource, version);
      if (request === requestSequence.current.resolve) setResolution(nextResolution);
    } catch (cause) {
      if (request === requestSequence.current.resolve) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.resolve) setBusy("resolve", false);
    }
  };

  return (
    <div className="vela-gitlab-source">
      <div className="vela-gitlab-source-grid">
        <Form.Item label="Provider">
          <Select<string>
            aria-label="GitLab Provider"
            loading={loading.providers}
            placeholder="选择服务端 Provider"
            value={source.providerId || undefined}
            options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))}
            onChange={(providerId) => update({ providerId, project: "", packageName: "", packageVersion: "", file: "" })}
            notFoundContent={loading.providers ? <Spin size="small" /> : "没有可用 Provider"}
          />
        </Form.Item>
        <Form.Item label="Project">
          <Select<string>
            aria-label="GitLab Project"
            showSearch
            filterOption={false}
            allowClear
            loading={loading.projects}
            disabled={!source.providerId}
            placeholder="按项目名称搜索"
            value={source.project || undefined}
            options={projects.map((item) => ({
              value: String(item.id),
              label: item.pathWithNamespace,
              title: item.pathWithNamespace,
            }))}
            onSearch={loadProjects}
            onChange={(project = "") => update({ project, packageName: "", packageVersion: "", file: "" })}
            notFoundContent={loading.projects ? <Spin size="small" /> : "没有 allowlist 内项目"}
          />
        </Form.Item>
        <Form.Item label="Package">
          <Select<string>
            aria-label="GitLab Package"
            showSearch
            filterOption={false}
            allowClear
            loading={loading.packages}
            disabled={!source.project}
            placeholder="选择 Generic Package"
            value={source.packageName || undefined}
            options={packageNames.map((name) => ({ value: name }))}
            onSearch={loadPackages}
            onChange={(packageName = "") => update({ packageName, packageVersion: "", file: "" })}
            notFoundContent={loading.packages ? <Spin size="small" /> : "项目没有 Generic Package"}
          />
        </Form.Item>
        <Form.Item label="Version">
          <Select<string>
            aria-label="GitLab Package Version"
            showSearch
            allowClear
            disabled={!source.packageName}
            placeholder="选择不可变版本"
            value={source.packageVersion || undefined}
            options={versions.map((item) => ({ value: item.version, label: item.version }))}
            onChange={(packageVersion = "") => update({ packageVersion, file: "" })}
            notFoundContent="没有可选版本"
          />
        </Form.Item>
        <Form.Item label="File">
          <Select<string>
            aria-label="GitLab Package File"
            showSearch
            allowClear
            loading={loading.files}
            disabled={!selectedPackage}
            placeholder="选择精确文件"
            value={source.file || undefined}
            options={files.map((item) => ({
              value: item.fileName,
              label: item.fileName,
              title: `${item.size || 0} bytes`,
            }))}
            onChange={(file = "") => update({ file })}
            notFoundContent={loading.files ? <Spin size="small" /> : "该版本没有文件"}
          />
        </Form.Item>
      </div>
      {error && (
        <Alert
          type="error"
          showIcon
          message="GitLab 来源读取失败"
          description={error}
          closable
          onClose={() => setError("")}
        />
      )}
      <div className="vela-gitlab-source-actions">
        <Text type="secondary">所有目录请求都经过 Conductor；浏览器不会接触 GitLab token。</Text>
        <Button disabled={!ready} loading={loading.resolve} onClick={preview}>解析并校验</Button>
      </div>
      {resolution && (
        <div className="vela-gitlab-resolution" aria-label="GitLab 来源解析结果">
          <Space size={8}>
            <Text strong>不可变来源</Text>
            <Tag color="success">SHA-256 已计算</Tag>
          </Space>
          <Descriptions size="small" column={1} colon={false}>
            <Descriptions.Item label="文件">
              <Text>{resolution.sourceIdentity?.file || source.file}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="摘要">
              <Text code copyable>{resolution.sha256}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="URI">
              <Text copyable ellipsis={{ tooltip: resolution.uri }}>{resolution.uri}</Text>
            </Descriptions.Item>
          </Descriptions>
        </div>
      )}
    </div>
  );
}
