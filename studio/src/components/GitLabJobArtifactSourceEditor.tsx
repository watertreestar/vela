import { useEffect, useRef, useState } from "react";
import { Alert, Button, Descriptions, Form, Input, Select, Space, Spin, Tag, Typography } from "antd";
import {
  listSourceProviderJobArtifactFiles,
  listSourceProviderJobs,
  listSourceProviderPipelines,
  listSourceProviderProjects,
  listSourceProviders,
  resolveComponentSource,
} from "../lib/api";
import type {
  ComponentResolutionResult,
  ComponentSource,
  GitLabJob,
  GitLabJobArtifactFile,
  GitLabPipeline,
  GitLabProject,
  SourceProvider,
} from "../types/vela";
import "./gitlab-package-source-editor.css";

const { Text } = Typography;

type LoadingKey = "providers" | "projects" | "pipelines" | "jobs" | "files" | "resolve";

export interface GitLabJobArtifactSourceEditorProps {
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
  return "GitLab Job Artifact 暂时不可用，请检查 Provider 和制品保留期后重试。";
}

function shortSHA(value?: string): string {
  return String(value || "").slice(0, 12);
}

export function GitLabJobArtifactSourceEditor({
  value = {},
  version = "",
  onChange,
}: GitLabJobArtifactSourceEditorProps) {
  const source: ComponentSource = { kind: "gitlab-job-artifact", ...value };
  const [providers, setProviders] = useState<SourceProvider[]>([]);
  const [projects, setProjects] = useState<GitLabProject[]>([]);
  const [pipelines, setPipelines] = useState<GitLabPipeline[]>([]);
  const [jobs, setJobs] = useState<GitLabJob[]>([]);
  const [files, setFiles] = useState<GitLabJobArtifactFile[]>([]);
  const [loading, setLoading] = useState<Partial<Record<LoadingKey, boolean>>>({});
  const [error, setError] = useState<string>("");
  const [resolution, setResolution] = useState<ComponentResolutionResult | null>(null);
  const requestSequence = useRef({ projects: 0, pipelines: 0, jobs: 0, files: 0, resolve: 0 });
  const sourceRef = useRef<ComponentSource>(source);
  sourceRef.current = source;

  const setBusy = (key: LoadingKey, busy: boolean): void => {
    setLoading((current) => ({ ...current, [key]: busy }));
  };

  const update = (patch: Partial<ComponentSource>): void => {
    requestSequence.current.resolve += 1;
    setResolution(null);
    onChange?.({ ...sourceRef.current, ...patch, kind: "gitlab-job-artifact" });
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
    const providerId = sourceRef.current.providerId;
    if (!providerId) return;
    const request = ++requestSequence.current.projects;
    setBusy("projects", true);
    setError("");
    try {
      const page = await listSourceProviderProjects(providerId, { search, perPage: 50 });
      if (request === requestSequence.current.projects) setProjects(page.items || []);
    } catch (cause) {
      if (request === requestSequence.current.projects) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.projects) setBusy("projects", false);
    }
  };

  useEffect(() => {
    requestSequence.current.projects += 1;
    requestSequence.current.pipelines += 1;
    requestSequence.current.jobs += 1;
    requestSequence.current.files += 1;
    setProjects([]);
    setPipelines([]);
    setJobs([]);
    setFiles([]);
    void loadProjects();
  }, [source.providerId]);

  const loadPipelines = async (): Promise<void> => {
    const current = sourceRef.current;
    if (!current.providerId || !current.project) return;
    const request = ++requestSequence.current.pipelines;
    setBusy("pipelines", true);
    setError("");
    try {
      const page = await listSourceProviderPipelines(current.providerId, current.project, {
        ref: current.ref || "",
        sha: current.commitSha || "",
        perPage: 50,
      });
      if (request === requestSequence.current.pipelines) setPipelines(page.items || []);
    } catch (cause) {
      if (request === requestSequence.current.pipelines) setError(messageFor(cause));
    } finally {
      if (request === requestSequence.current.pipelines) setBusy("pipelines", false);
    }
  };

  useEffect(() => {
    requestSequence.current.pipelines += 1;
    requestSequence.current.jobs += 1;
    requestSequence.current.files += 1;
    setPipelines([]);
    setJobs([]);
    setFiles([]);
    if (source.project) void loadPipelines();
  }, [source.providerId, source.project]);

  useEffect(() => {
    const request = ++requestSequence.current.jobs;
    setJobs([]);
    setFiles([]);
    if (!source.providerId || !source.project || !source.pipelineId) {
      setBusy("jobs", false);
      return;
    }
    setBusy("jobs", true);
    setError("");
    listSourceProviderJobs(source.providerId, source.project, source.pipelineId, { perPage: 100 })
      .then((page) => {
        if (request === requestSequence.current.jobs) setJobs(page.items || []);
      })
      .catch((cause: unknown) => {
        if (request === requestSequence.current.jobs) setError(messageFor(cause));
      })
      .finally(() => {
        if (request === requestSequence.current.jobs) setBusy("jobs", false);
      });
  }, [source.providerId, source.project, source.pipelineId]);

  useEffect(() => {
    const request = ++requestSequence.current.files;
    setFiles([]);
    if (!source.providerId || !source.project || !source.jobId) {
      setBusy("files", false);
      return;
    }
    setBusy("files", true);
    setError("");
    listSourceProviderJobArtifactFiles(source.providerId, source.project, source.jobId, { perPage: 100 })
      .then((page) => {
        if (request === requestSequence.current.files) setFiles(page.items || []);
      })
      .catch((cause: unknown) => {
        if (request === requestSequence.current.files) setError(messageFor(cause));
      })
      .finally(() => {
        if (request === requestSequence.current.files) setBusy("files", false);
      });
  }, [source.providerId, source.project, source.jobId]);

  const selectedJob = jobs.find((item) => item.id === source.jobId);
  const ready = Boolean(
    source.providerId && source.project && source.commitSha && source.pipelineId && source.jobId && source.artifactPath,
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
    <div className="vela-gitlab-source vela-gitlab-job-source">
      <Alert
        type="warning"
        showIcon
        message="仅用于 Preview"
        description="Job Artifact 可能过期。Release Gate 默认阻止发布；请先晋升为 Generic Package 或受控长期制品。"
      />
      <div className="vela-gitlab-source-grid vela-gitlab-job-source-grid">
        <Form.Item label="Provider">
          <Select<string>
            aria-label="GitLab Job Provider"
            loading={loading.providers}
            placeholder="选择服务端 Provider"
            value={source.providerId || undefined}
            options={providers.map((item) => ({ value: item.id, label: item.name || item.id }))}
            onChange={(providerId) =>
              update({ providerId, project: "", ref: "", commitSha: "", pipelineId: 0, jobId: 0, artifactPath: "" })
            }
            notFoundContent={loading.providers ? <Spin size="small" /> : "没有可用 Provider"}
          />
        </Form.Item>
        <Form.Item label="Project">
          <Select<string>
            aria-label="GitLab Job Project"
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
              update({ project, ref: "", commitSha: "", pipelineId: 0, jobId: 0, artifactPath: "" })
            }
            notFoundContent={loading.projects ? <Spin size="small" /> : "没有 allowlist 内项目"}
          />
        </Form.Item>
        <Form.Item label="Branch / Tag">
          <Input
            aria-label="GitLab Pipeline Ref"
            disabled={!source.project}
            placeholder="例如 main 或 v2.3.1"
            value={source.ref || ""}
            onChange={(event) => update({ ref: event.target.value, pipelineId: 0, jobId: 0, artifactPath: "" })}
            onPressEnter={loadPipelines}
          />
        </Form.Item>
        <Form.Item label="Commit SHA">
          <Input
            aria-label="GitLab Pipeline Commit"
            disabled={!source.project}
            placeholder="可筛选；选择 Pipeline 后自动锁定"
            value={source.commitSha || ""}
            onChange={(event) => update({ commitSha: event.target.value, pipelineId: 0, jobId: 0, artifactPath: "" })}
            onPressEnter={loadPipelines}
          />
        </Form.Item>
        <Form.Item label="Pipeline">
          <Select<number>
            aria-label="GitLab Pipeline"
            allowClear
            loading={loading.pipelines}
            disabled={!source.project}
            placeholder="选择成功 Pipeline"
            value={source.pipelineId || undefined}
            options={pipelines.map((item) => ({
              value: item.id,
              label: `#${item.iid || item.id} · ${item.ref || "detached"} · ${shortSHA(item.sha)}`,
            }))}
            onChange={(pipelineId = 0) => {
              const pipeline = pipelines.find((item) => item.id === pipelineId);
              update({
                pipelineId,
                ref: pipeline?.ref || source.ref || "",
                commitSha: pipeline?.sha || "",
                jobId: 0,
                artifactPath: "",
              });
            }}
            notFoundContent={loading.pipelines ? <Spin size="small" /> : "没有匹配的成功 Pipeline"}
          />
        </Form.Item>
        <Form.Item label="Job">
          <Select<number>
            aria-label="GitLab Artifact Job"
            allowClear
            loading={loading.jobs}
            disabled={!source.pipelineId}
            placeholder="选择成功且有制品的 Job"
            value={source.jobId || undefined}
            options={jobs.map((item) => ({
              value: item.id,
              label: `${item.stage || "job"} / ${item.name}`,
              title: item.artifactFileName,
            }))}
            onChange={(jobId = 0) => update({ jobId, artifactPath: "" })}
            notFoundContent={loading.jobs ? <Spin size="small" /> : "没有可用 Job Artifact"}
          />
        </Form.Item>
        <Form.Item label="Artifact file">
          <Select<string>
            aria-label="GitLab Job Artifact File"
            showSearch
            allowClear
            loading={loading.files}
            disabled={!source.jobId}
            placeholder="选择 ZIP 内精确文件"
            value={source.artifactPath || undefined}
            options={files.map((item) => ({
              value: item.path,
              label: item.path,
              title: `${item.size || 0} bytes`,
            }))}
            onChange={(artifactPath = "") => update({ artifactPath })}
            notFoundContent={loading.files ? <Spin size="small" /> : "Job Artifact 中没有可用文件"}
          />
        </Form.Item>
      </div>
      {selectedJob?.artifactsExpireAt && (
        <Text type="warning">当前 Job Artifact 过期时间：{selectedJob.artifactsExpireAt}</Text>
      )}
      {error && (
        <Alert
          type="error"
          showIcon
          message="GitLab Job Artifact 读取失败"
          description={error}
          closable
          onClose={() => setError("")}
        />
      )}
      <div className="vela-gitlab-source-actions">
        <Text type="secondary">Conductor 只列出成功且未过期的制品；浏览器不会接触 GitLab token。</Text>
        <Space wrap>
          <Button disabled={!source.project} loading={loading.pipelines} onClick={loadPipelines}>
            刷新成功 Pipeline
          </Button>
          <Button type="primary" disabled={!ready} loading={loading.resolve} onClick={preview}>
            解析并校验 Preview 来源
          </Button>
        </Space>
      </div>
      {resolution && (
        <div className="vela-gitlab-resolution" role="region" aria-label="GitLab Job Artifact 解析结果">
          <Space size={8} wrap>
            <Text strong>不可变 Preview 来源</Text>
            <Tag color="success">SHA-256 已计算</Tag>
            <Tag color="warning">Release 阻止</Tag>
          </Space>
          <Descriptions size="small" column={1} colon={false}>
            <Descriptions.Item label="Commit">
              <Text code copyable>{resolution.sourceIdentity?.commitSha || source.commitSha}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="Pipeline / Job">
              <Text>
                {resolution.sourceIdentity?.pipelineId || source.pipelineId} /{" "}
                {resolution.sourceIdentity?.jobId || source.jobId}
              </Text>
            </Descriptions.Item>
            <Descriptions.Item label="文件">
              <Text>{resolution.sourceIdentity?.artifactPath || source.artifactPath}</Text>
            </Descriptions.Item>
            <Descriptions.Item label="过期">
              <Text>{resolution.sourceIdentity?.expiresAt || "GitLab 未设置过期时间"}</Text>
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
