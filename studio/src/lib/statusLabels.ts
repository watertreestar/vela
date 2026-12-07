export interface StatusLabelMeta {
  label: string;
  color: string;
}

function lookup(map: Record<string, StatusLabelMeta>, value?: string, fallbackLabel = "未知"): StatusLabelMeta {
  const key = (value || "").trim();
  if (!key) return { label: fallbackLabel, color: "default" };
  return map[key] || { label: key, color: "default" };
}

const releaseDocsMap: Record<string, StatusLabelMeta> = {
  draft: { label: "草稿", color: "default" },
  drafting: { label: "撰稿中", color: "default" },
  pending: { label: "待双签", color: "orange" },
  pending_review: { label: "待双签", color: "orange" },
  approved: { label: "已双签", color: "success" },
};

const releaseArtifactsMap: Record<string, StatusLabelMeta> = {
  pending: { label: "待绑定", color: "default" },
  unbound: { label: "未绑定", color: "default" },
  partially_bound: { label: "部分绑定", color: "orange" },
  ready: { label: "已就绪", color: "success" },
};

const releaseRepackageMap: Record<string, StatusLabelMeta> = {
  pending: { label: "待封包", color: "default" },
  not_started: { label: "未封包", color: "default" },
  running: { label: "封包中", color: "processing" },
  succeeded: { label: "封包通过", color: "success" },
  failed: { label: "封包失败", color: "error" },
  stale: { label: "待重新封包", color: "warning" },
};

const releaseStatusMap: Record<string, StatusLabelMeta> = {
  draft: { label: "草稿", color: "default" },
  open: { label: "进行中", color: "blue" },
  pending_final_approval: { label: "待终审签发", color: "orange" },
  published: { label: "已发布", color: "success" },
  canceled: { label: "已取消", color: "default" },
};

const driftStatusMap: Record<string, StatusLabelMeta> = {
  none: { label: "无漂移", color: "default" },
  clean: { label: "基线一致", color: "success" },
  drift_detected: { label: "检测到漂移", color: "warning" },
  acknowledged: { label: "已确认漂移", color: "blue" },
};

const qaStatusMap: Record<string, StatusLabelMeta> = {
  unverified: { label: "待 QA 验收", color: "default" },
  release_eligible: { label: "具备发布资格", color: "success" },
  rejected: { label: "已拒绝资格", color: "error" },
};

const componentRequestStatusMap: Record<string, StatusLabelMeta> = {
  queued: { label: "排队中", color: "blue" },
  submitting: { label: "提交中", color: "processing" },
  running: { label: "构建中", color: "processing" },
  awaiting_outputs: { label: "等待产出", color: "blue" },
  verifying: { label: "核验中", color: "processing" },
  succeeded: { label: "已核验收录", color: "success" },
  failed: { label: "失败", color: "error" },
  canceled: { label: "已取消", color: "default" },
  submission_unknown: { label: "提交状态不明", color: "warning" },
};

const pipelineStatusMap: Record<string, StatusLabelMeta> = {
  created: { label: "已创建", color: "default" },
  waiting_for_resource: { label: "等待资源", color: "default" },
  preparing: { label: "准备中", color: "default" },
  pending: { label: "排队中", color: "blue" },
  running: { label: "运行中", color: "processing" },
  success: { label: "成功", color: "success" },
  failed: { label: "失败", color: "error" },
  canceled: { label: "已取消", color: "warning" },
  skipped: { label: "已跳过", color: "default" },
  manual: { label: "手动", color: "default" },
};

const channelAccessModeMap: Record<string, StatusLabelMeta> = {
  platform: { label: "平台登录", color: "blue" },
  token: { label: "分发令牌", color: "orange" },
  public: { label: "公开只读", color: "green" },
};

const profileShortMap: Record<string, string> = {
  qa: "QA",
  prod: "Prod",
  production: "Prod",
  dev: "Dev",
  development: "Dev",
  staging: "Staging",
  test: "Test",
};

const profileVerboseMap: Record<string, string> = {
  qa: "测试环境（QA）",
  prod: "生产环境（Prod）",
  production: "生产环境（Prod）",
  dev: "开发环境（Dev）",
  development: "开发环境（Dev）",
  staging: "预发环境（Staging）",
  test: "测试环境（Test）",
};

const channelMap: Record<string, string> = {
  preview: "Preview",
  beta: "Beta",
  rc: "RC",
  stable: "Stable",
};

const targetMap: Record<string, string> = {
  linux: "Linux",
  windows: "Windows",
  macos: "macOS",
  darwin: "macOS",
};

const runtimeMap: Record<string, string> = {
  docker: "Docker",
  systemd: "systemd",
};

const stackMap: Record<string, string> = {
  go: "Go",
  node: "Node.js",
  python: "Python",
  java: "Java",
  mixed: "混合",
};

export const ROLE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
  { value: "admin", label: "管理员（Admin）" },
  { value: "operator", label: "交付运维（Operator）" },
  { value: "qa", label: "测试验收（QA）" },
  { value: "product", label: "产品经理（Product）" },
  { value: "viewer", label: "只读成员（Viewer）" },
];

const roleLabelMap: Record<string, string> = Object.fromEntries(ROLE_OPTIONS.map((item) => [item.value, item.label]));

export const formatProfileLabel = (value?: string, verbose = false): string => {
  const key = (value || "").trim();
  if (!key) return "—";
  const lower = key.toLowerCase();
  return (verbose ? profileVerboseMap[lower] : profileShortMap[lower]) || key;
};

export const formatChannelLabel = (value?: string): string => {
  const key = (value || "").trim();
  if (!key) return "—";
  return channelMap[key.toLowerCase()] || key;
};

export const formatTargetLabel = (value?: string): string => {
  const key = (value || "").trim();
  if (!key) return "—";
  return targetMap[key.toLowerCase()] || key;
};

export const formatRuntimeLabel = (value?: string): string => {
  const key = (value || "").trim();
  if (!key) return "—";
  return runtimeMap[key.toLowerCase()] || key;
};

export const formatStackLabel = (value?: string): string => {
  const key = (value || "").trim();
  if (!key) return "—";
  return stackMap[key.toLowerCase()] || key;
};

export const formatRoleLabel = (value?: string): string => {
  const key = (value || "").trim();
  if (!key) return "只读成员（Viewer）";
  return roleLabelMap[key.toLowerCase()] || key;
};

export const getReleaseDocsMeta = (value?: string) => lookup(releaseDocsMap, value, "撰稿中");
export const getReleaseArtifactsMeta = (value?: string) => lookup(releaseArtifactsMap, value, "未绑定");
export const getReleaseRepackageMeta = (value?: string) => lookup(releaseRepackageMap, value, "未封包");
export const getReleaseStatusMeta = (value?: string) => lookup(releaseStatusMap, value, "进行中");
export const getDriftStatusMeta = (value?: string) => lookup(driftStatusMap, value, "无漂移");
export const getQAStatusMeta = (value?: string) => lookup(qaStatusMap, value, "待 QA 验收");
export const getComponentRequestStatusMeta = (value?: string) => lookup(componentRequestStatusMap, value);
export const getPipelineStatusMeta = (value?: string) => lookup(pipelineStatusMap, value);
export const getChannelAccessModeMeta = (value?: string) => lookup(channelAccessModeMap, value, "平台登录");
