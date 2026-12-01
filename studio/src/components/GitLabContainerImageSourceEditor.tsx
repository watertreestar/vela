import { useEffect, useRef, useState } from "react";
import { Alert, Button, Descriptions, Form, Radio, Select, Space, Spin, Tag, Typography } from "antd";
import type { RadioChangeEvent } from "antd";
import {
  listSourceProviderProjects,
  listSourceProviderRegistryRepositories,
  listSourceProviderRegistryTags,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type {
  ComponentResolutionResult,
  ComponentSource,
  GitLabProject,
  GitLabRegistryRepository,
  GitLabRegistryTag,
  SourceProvider,
} from "../types/vela";
import "./gitlab-package-source-editor.css";

const { Text } = Typography;

type LoadingKey = "providers" | "projects" | "repositories" | "tags" | "resolve";

export interface GitLabContainerImageSourceEditorProps {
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
  return "GitLab Container Registry 暂时不可用，请检查 Provider、Registry 权限和平台策略后重试。";
}

function formatBytes(value?: number | string | null): string {
  const bytes = Number(value || 0);
  if (!Number.isFinite(bytes) || bytes <= 0) return "未知";
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MiB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GiB`;
}

export function GitLabContainerImageSourceEditor({
  value = {},
  version = "",
  onChange,
}: GitLabContainerImageSourceEditorProps) {
  const source: ComponentSource = {
    platform: "linux/amd64",
    deliveryMode: "online",
    kind: "gitlab-container-image",
    ...value,
  };
  const [providers, setProviders] = useState<SourceProvider[]>([]);
  const [projects, setProjects] = useState<GitLabProject[]>([]);
  const [repositories, setRepositories] = useState<GitLabRegistryRepository[]>([]);
  const [tags, setTags] = useState<GitLabRegistryTag[]>([]);
  const [loading, setLoading] = useState<Partial<Record<LoadingKey, boolean>>>({});
  const [error, setError] = useState<string>("");
  const [resolution, setResolution] = useState<ComponentResolutionResult | null>(null);
  const requestSequence = useRef({ projects: 0, repositories: 0, tags: 0, resolve: 0 });
  const sourceRef = useRef<ComponentSource>(source);
  sourceRef.current = source;

  const setBusy = (key: LoadingKey, busy: boolean): void => {
    setLoading((current) => ({ ...current, [key]: busy }));
  };

  const update = (patch: Partial<ComponentSource>): void => {
    requestSequence.current.resolve += 1;
    setResolution(null);
    onChange?.({ ...sourceRef.current, ...patch, kind: "gitlab-container-image" });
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
    const current = sourceRef.current;
    if (!current.providerId) return;
    const request = ++requestSequence.current.projects;
    setBusy("projects", true);
    setError("");
    try {
      const page = await listSourceProviderProjects(current.providerId, { search, perPage: 50 });
      if (request === requestSequence.current.projects) setProjects(page.items || []);
    } catch (cause) {
      if (request === requestSequence.current.projects) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.projects) setBusy("projects", false);
    }
  };

  useEffect(() => {
    requestSequence.current.projects += 1;
    requestSequence.current.repositories += 1;
    requestSequence.current.tags += 1;
    setProjects([]);
    setRepositories([]);
    setTags([]);
    void loadProjects();
  }, [source.providerId]);

  useEffect(() => {
    const request = ++requestSequence.current.repositories;
    requestSequence.current.tags += 1;
    setRepositories([]);
    setTags([]);
    if (!source.providerId || !source.project) {
      setBusy("repositories", false);
      return;
    }
    setBusy("repositories", true);
    setError("");
    listSourceProviderRegistryRepositories(source.providerId, source.project, { perPage: 100 })
      .then((page) => {
        if (request === requestSequence.current.repositories) setRepositories(page.items || []);
      })
      .catch((cause: unknown) => {
        if (request === requestSequence.current.repositories) setError(messageFor(cause));
      })
      .finally(() => {
        if (request === requestSequence.current.repositories) setBusy("repositories", false);
      });
  }, [source.providerId, source.project]);

  useEffect(() => {
    const request = ++requestSequence.current.tags;
    setTags([]);
    if (!source.providerId || !source.project || !source.registryRepositoryId) {
      setBusy("tags", false);
      return;
    }
    setBusy("tags", true);
    setError("");
    listSourceProviderRegistryTags(source.providerId, source.project, source.registryRepositoryId, { perPage: 100 })
      .then((page) => {
        if (request === requestSequence.current.tags) setTags(page.items || []);
      })
      .catch((cause: unknown) => {
        if (request === requestSequence.current.tags) setError(messageFor(cause));
      })
      .finally(() => {
        if (request === requestSequence.current.tags) setBusy("tags", false);
      });
  }, [source.providerId, source.project, source.registryRepositoryId]);

  const ready = Boolean(
    source.providerId &&
      source.project &&
      source.registryRepositoryId &&
      source.imageRepository &&
      source.tag &&
      source.platform &&
      source.deliveryMode,
  );

  const preview = async (): Promise<void> => {
    if (!ready) return;
    const request = ++requestSequence.current.resolve;
    setBusy("resolve", true);
    setError("");
    setResolution(null);
    try {
      const nextResolution = await resolveComponentSource(sourceRef.current, version);
      if (request === requestSequence.current.resolve) setResolution(nextResolution);
    } catch (cause) {
      if (request === requestSequence.current.resolve) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.resolve) setBusy("resolve", false);
    }
  };

  return (
    <div className="vela-gitlab-source vela-gitlab-image-source">
      <div className="vela-gitlab-source-grid vela-gitlab-image-source-grid">
        <Form.Item label="Provider">
          <Select<string>
            aria-label="GitLab Registry Provider"
            loading={loading.providers}
            placeholder="选择服务端 Provider"
            value={source.providerId || undefined}
            options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))}
            onChange={(providerId) =>
              update({ providerId, project: "", registryRepositoryId: 0, imageRepository: "", tag: "", digest: "" })
            }
            notFoundContent={loading.providers ? <Spin size="small" /> : "没有可用 Provider"}
          />
        </Form.Item>
        <Form.Item label="Project">
          <Select<string>
            aria-label="GitLab Registry Project"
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
            onChange={(project = "") =>
              update({ project, registryRepositoryId: 0, imageRepository: "", tag: "", digest: "" })
            }
            notFoundContent={loading.projects ? <Spin size="small" /> : "没有 allowlist 内项目"}
          />
        </Form.Item>
        <Form.Item label="Registry Repository">
          <Select<number>
            aria-label="GitLab Registry Repository"
            showSearch
            allowClear
            loading={loading.repositories}
            disabled={!source.project}
            placeholder="选择项目内镜像仓库"
            value={source.registryRepositoryId || undefined}
            options={repositories.map((item) => ({
              value: item.id,
              label: item.location || item.path || item.name,
              title: item.location,
            }))}
            onChange={(registryRepositoryId = 0) => {
              const repository = repositories.find((item) => item.id === registryRepositoryId);
              update({ registryRepositoryId, imageRepository: repository?.location || "", tag: "", digest: "" });
            }}
            notFoundContent={loading.repositories ? <Spin size="small" /> : "项目没有 Container Registry 仓库"}
          />
        </Form.Item>
        <Form.Item label="Tag">
          <Select<string>
            aria-label="GitLab Registry Tag"
            showSearch
            allowClear
            loading={loading.tags}
            disabled={!source.registryRepositoryId}
            placeholder="选择要解析的 tag"
            value={source.tag || undefined}
            options={tags.map((item) => ({ value: item.name, label: item.name, title: item.location || item.path }))}
            onChange={(tag = "") => update({ tag, digest: "" })}
            notFoundContent={loading.tags ? <Spin size="small" /> : "仓库没有可用 tag"}
          />
        </Form.Item>
        <Form.Item label="目标平台">
          <Select<string>
            aria-label="GitLab Image Platform"
            value={source.platform}
            options={[
              { value: "linux/amd64", label: "Linux amd64" },
              { value: "linux/arm64", label: "Linux arm64" },
            ]}
            onChange={(platform) => update({ platform, digest: "" })}
          />
        </Form.Item>
        <Form.Item label="交付模式">
          <Radio.Group
            className="vela-image-delivery"
            aria-label="GitLab Image Delivery Mode"
            optionType="button"
            buttonStyle="solid"
            value={source.deliveryMode}
            onChange={(event: RadioChangeEvent) => update({ deliveryMode: String(event.target.value) })}
            options={[
              { value: "online", label: "在线拉取" },
              { value: "offline", label: "离线归档" },
            ]}
          />
        </Form.Item>
      </div>
      <Alert
        type={source.deliveryMode === "offline" ? "warning" : "info"}
        showIcon
        message={source.deliveryMode === "offline" ? "镜像将进入离线安装包" : "运行时按 digest 拉取镜像"}
        description={
          source.deliveryMode === "offline"
            ? "Runner 经 Conductor 取得 OCI archive 并复核 manifest digest；构建时间和安装包体积会随镜像增大。"
            : "Compose image 会改写为 repository@sha256:…；tag 后续移动不会改变本次 BuildLock。"
        }
      />
      {error && (
        <Alert
          type="error"
          showIcon
          message="GitLab Container Registry 读取失败"
          description={error}
          closable
          onClose={() => setError("")}
        />
      )}
      <div className="vela-gitlab-source-actions">
        <Text type="secondary">Registry 认证和 manifest 解析都在 Conductor；浏览器与 Runner 不会获得 GitLab token。</Text>
        <Button type="primary" disabled={!ready} loading={loading.resolve} onClick={preview}>
          解析并锁定 digest
        </Button>
      </div>
      {resolution && (
        <div className="vela-gitlab-resolution" role="region" aria-label="GitLab Container Image 解析结果">
          <Space size={8} wrap>
            <Text strong>不可变镜像来源</Text>
            <Tag color="success">Digest 已锁定</Tag>
            <Tag>{resolution.sourceIdentity?.platform || source.platform}</Tag>
          </Space>
          <Descriptions size="small" column={1} colon={false}>
            <Descriptions.Item label="镜像">
              <Text copyable>{resolution.sourceIdentity?.imageRepository || source.imageRepository}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="Tag">
              <Text>{resolution.sourceIdentity?.imageTag || source.tag}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="Digest">
              <Text code copyable>{resolution.sourceIdentity?.imageDigest || `sha256:${resolution.sha256}`}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="交付">
              <Text>
                {(resolution.sourceIdentity?.deliveryMode || source.deliveryMode) === "offline"
                  ? "离线 OCI archive"
                  : "在线 digest 拉取"}
              </Text>
            </Descriptions.Item>
            <Descriptions.Item label="镜像体积">
              <Text>{formatBytes(resolution.sourceIdentity?.imageSize)}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="策略">
              <Text>
                {resolution.sourceIdentity?.policyStatus === "pass" ? "平台、体积与供应链策略通过" : "等待策略结果"}
              </Text>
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
