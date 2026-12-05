import { request } from "./api";
import type { GitLabJob } from "../types/vela";

export interface ManagedGitLabProject {
  id: string;
  providerId: string;
  projectId: number;
  projectPath: string;
  name: string;
  stack: "go" | "node" | "python" | "java" | "mixed";
  componentId?: string;
  allowedTriggerRefs: string[];
  defaultVariables: Record<string, string>;
  notificationRouteIds: string[];
  notifyOn: string[];
  webhookManaged: boolean;
  enabled: boolean;
  updatedAt?: string;
}
export interface PipelineRun {
  managedProjectId: string;
  providerId: string;
  projectId: number;
  pipelineId: number;
  projectPath: string;
  ref: string;
  commitSha: string;
  status: string;
  webUrl?: string;
  source: string;
  triggeredBy?: string;
  jobsSummary?: Record<string, number>;
  failedJobs?: GitLabJob[];
  notifiedTerminalStatus?: string;
  createdAt?: string;
  updatedAt?: string;
  observedAt?: string;
  jobsUpdatedAt?: string;
}
export interface ProjectRefs { branches: { name: string; commitSha: string }[]; tags: { name: string; commitSha: string }[] }
export interface JobLogTail { jobId: number; pipelineId: number; lines: number; tail: string; truncated: boolean }
const root = "/api/gitlab-projects";
const projectPath = (id: string) => `${root}/${encodeURIComponent(id)}`;
const json = (method: string, body: unknown): RequestInit => ({ method, body: JSON.stringify(body) });
export const gitlabHubApi = {
  list: () => request<ManagedGitLabProject[]>(root),
  get: (id: string) => request<ManagedGitLabProject>(projectPath(id)),
  create: (body: ManagedGitLabProject) => request<ManagedGitLabProject>(root, json("POST", body)),
  update: (id: string, body: ManagedGitLabProject) => request<ManagedGitLabProject>(projectPath(id), json("PUT", body)),
  remove: (id: string) => request<unknown>(projectPath(id), { method: "DELETE" }),
  refs: (id: string) => request<ProjectRefs>(`${projectPath(id)}/refs`),
  pipelines: (id: string) => request<PipelineRun[]>(`${projectPath(id)}/pipelines`),
  trigger: (id: string, ref: string, variables: Record<string, string>) => request<PipelineRun>(`${projectPath(id)}/pipelines`, json("POST", { ref, variables })),
  action: (id: string, pipelineId: number, action: "cancel" | "retry") => request<PipelineRun>(`${projectPath(id)}/pipelines/${pipelineId}/${action}`, json("POST", {})),
  jobs: (id: string, pipelineId: number) => request<GitLabJob[]>(`${projectPath(id)}/pipelines/${pipelineId}/jobs`),
  log: (id: string, jobId: number) => request<JobLogTail>(`${projectPath(id)}/jobs/${jobId}/log-tail?lines=200`),
};
