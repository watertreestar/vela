import type { ApiErrorDetail } from "../types/vela";

const errorMessages: Record<string, string> = {
  AUTH_REQUIRED: "请先登录后再继续",
  AUTH_FORBIDDEN: "当前账号没有执行该操作的权限",
  VALIDATION_INVALID_JSON: "请求 JSON 无法解析",
  VALIDATION_REQUIRED_FIELD: "缺少必填字段",
  VALIDATION_INVALID_REQUEST: "请求参数不正确",
  MANIFEST_SCHEMA_INVALID: "Manifest 校验失败",
  MANIFEST_DRY_RUN_FAILED: "Manifest 试运行失败",
  RESOURCE_NOT_FOUND: "资源不存在",
  BUILD_NOT_FOUND: "构建不存在",
  BUILD_STATE_CONFLICT: "当前构建状态不允许执行该操作",
  BUILD_CREATE_INVALID_RELEASE_CHANNEL: "不能直接创建 Release 构建",
  BUILD_RELEASE_GATE_BLOCKED: "Release 门禁未通过",
  BUILD_PREVIEW_NOT_READY: "Preview 验证门禁未通过",
  BUILD_ARTIFACT_NOT_AVAILABLE: "构建制品不可下载",
  ARTIFACT_EXPIRED: "制品已超过保留期限",
  UPLOAD_TOO_LARGE: "上传文件超过限制",
  UPLOAD_STORE_FAILED: "上传存储失败",
  RUNNER_UNAVAILABLE: "Runner 不可用",
  SCHEDULER_SUBMIT_FAILED: "调度器提交失败",
  SCHEDULER_STOP_FAILED: "调度器停止任务失败",
  STORAGE_UNAVAILABLE: "存储服务不可用",
  UPSTREAM_UNAVAILABLE: "上游依赖不可用",
  SYSTEM_INTERNAL_ERROR: "服务端内部错误",
  API_UNAVAILABLE: "无法连接后端 API",
  REQUEST_FAILED: "请求失败",
  COMPONENT_REQUEST_CONFLICT: "组件请求状态或修订号已变化，请刷新",
  COMPONENT_VERSION_CONFLICT: "同组件版本的内容、位置或来源冲突",
  COMPONENT_VERSION_NOT_VERIFIED: "组件尚未完成来源与字节核验",
  COMPONENT_STORAGE_PATH_INVALID: "组件路径超出配置的允许范围",
  COMPONENT_STORAGE_UNAVAILABLE: "固定组件仓库不可用",
  COMPONENT_STORAGE_NOT_FOUND: "组件文件或清单尚未到达",
  COMPONENT_OUTPUT_INTEGRITY_MISMATCH: "组件大小或 SHA-256 不匹配",
  COMPONENT_STORAGE_LIMIT_EXCEEDED: "组件读取超过资源限制",
  COMPONENT_MANIFEST_INVALID: "组件清单不符合完整预期产出契约",
  COMPONENT_SOURCE_MISMATCH: "组件来源与固定的执行身份不匹配",
  COMPONENT_OUTPUTS_TIMEOUT: "组件请求已超过核验期限",
  COMPONENT_SUBMISSION_UNKNOWN: "Pipeline 提交结果不明，禁止自动重发",
  COMPONENT_SUBMISSION_AMBIGUOUS: "无法唯一确认关联的 Pipeline",
  COMPONENT_SUBMISSION_FAILED: "管理员已将不明提交结案为失败",
  COMPONENT_PIPELINE_FAILED: "组件 Pipeline 未成功完成",
  COMPONENT_BUILD_FORBIDDEN: "配置策略不允许此组件构建",
};

const messageKeys: Record<string, string> = {
  "errors.auth.required": "请先登录后再继续",
  "errors.auth.forbidden": "当前账号没有执行该操作的权限",
  "errors.validation.invalidJson": "请求 JSON 无法解析",
  "errors.validation.requiredField": "缺少必填字段",
  "errors.validation.invalidRequest": "请求参数不正确",
  "errors.manifest.schemaInvalid": "Manifest 校验失败",
  "errors.build.stateConflict": "当前构建状态不允许执行该操作",
  "errors.build.invalidReleaseChannel": "不能直接创建 Release 构建",
  "errors.build.releaseGateBlocked": "Release 门禁未通过",
  "errors.build.previewNotReady": "Preview 验证门禁未通过",
  "errors.build.artifactNotAvailable": "构建制品不可下载",
  "errors.artifact.expired": "制品已超过保留期限",
  "errors.scheduler.submitFailed": "调度器提交失败",
  "errors.scheduler.stopFailed": "调度器停止任务失败",
  "errors.upstream.unavailable": "上游依赖不可用",
  "errors.system.internal": "服务端内部错误",
  "errors.api.unavailable": "无法连接后端 API",
  "errors.request.failed": "请求失败",
  "errors.component.requestConflict": "组件请求状态或修订号已变化，请刷新",
  "errors.component.versionConflict": "同组件版本的内容、位置或来源冲突",
  "errors.component.notVerified": "组件尚未完成来源与字节核验",
  "errors.component.pathInvalid": "组件路径超出配置的允许范围",
  "errors.component.storageUnavailable": "固定组件仓库不可用",
  "errors.component.objectMissing": "组件文件或清单尚未到达",
  "errors.component.integrityMismatch": "组件大小或 SHA-256 不匹配",
  "errors.component.limitExceeded": "组件读取超过资源限制",
  "errors.component.manifestInvalid": "组件清单不符合完整预期产出契约",
  "errors.component.sourceMismatch": "组件来源与固定的执行身份不匹配",
  "errors.component.outputsTimeout": "组件请求已超过核验期限",
  "errors.component.submissionUnknown": "Pipeline 提交结果不明，禁止自动重发",
  "errors.component.submissionAmbiguous": "无法唯一确认关联的 Pipeline",
  "errors.component.submissionFailed": "管理员已将不明提交结案为失败",
  "errors.component.pipelineFailed": "组件 Pipeline 未成功完成",
  "errors.component.buildForbidden": "配置策略不允许此组件构建",
};

const userActionKeys: Record<string, string> = {
  "actions.signIn": "请登录后重试",
  "actions.requestPermission": "请联系管理员开通所需权限",
  "actions.fixManifestSchema": "请修复 Manifest 校验错误后再保存",
  "actions.createPreviewFirst": "请先创建 Preview 构建，验证通过后再转 Release",
  "actions.fixReleaseGate": "请先修复阻塞项后再发布",
  "actions.validatePreview": "请先完成 Preview 构建并确认制品可下载",
  "actions.checkApiService": "请确认后端服务、PostgreSQL 和对象存储依赖已启动后重试",
};

const detailMessages: Record<string, string> = {
  "preview.succeeded": "需要先完成 Preview 构建",
  "preview.channel": "Preview 验证只接受 preview 通道",
  "preview.artifact": "Preview 制品不可下载",
  "preview.build-lock": "构建锁未生成",
  "preview.lock-identity": "构建锁与构建参数不一致",
  "preview.required-components": "必需组件还没有锁定 URI",
  "release.preview-validated": "需要先验证 Preview",
  "release.fixed-version": "Release 需要固定版本，不能使用 latest",
  "release.exact-component-uris": "组件 URI 不能包含通配符",
  "release.fixed-component-versions": "组件版本不能使用 latest",
  "release.gitlab-source-identity": "GitLab 组件必须锁定完整来源身份和 SHA-256",
  "release.gitlab-job-artifact-policy": "Job Artifact 必须先晋升为 Generic Package 或受控长期制品",
  "release.gitlab-image-digest": "GitLab 容器镜像必须锁定精确 repository、digest 和平台",
  "release.gitlab-image-policy": "GitLab 容器镜像未通过体积、平台、签名或漏洞策略",
  "release.artifact": "Release 制品不可下载",
  "release.no-build-error": "构建存在错误记录",
};

const detailTitleMessages: Record<string, string> = {
  "preview.succeeded": "Preview 构建已成功",
  "preview.channel": "构建通道为 Preview",
  "preview.artifact": "Preview 制品可下载",
  "preview.build-lock": "构建锁已生成",
  "preview.lock-identity": "构建锁与构建参数一致",
  "preview.required-components": "必需组件已锁定 URI",
  "release.preview-validated": "Preview 已验证",
  "release.fixed-version": "构建版本固定",
  "release.exact-component-uris": "组件 URI 精确",
  "release.fixed-component-versions": "组件版本固定",
  "release.gitlab-source-identity": "GitLab 组件来源不可变",
  "release.gitlab-job-artifact-policy": "Release 来源使用长期制品",
  "release.gitlab-image-digest": "容器镜像已锁定 digest 与平台",
  "release.gitlab-image-policy": "容器镜像满足安全策略",
  "release.artifact": "Release 制品可下载",
  "release.no-build-error": "构建无错误记录",
};

const legacyReasonMessages: Record<string, string> = {
  "only succeeded preview builds can be validated": "需要先完成 Preview 构建",
  "preview validation requires preview channel": "Preview 验证只接受 preview 通道",
  "preview artifact is not available": "Preview 制品不可下载",
  "Build Lock is not available": "构建锁未生成",
  "Build Lock does not match build target, profile, or version": "构建锁与构建参数不一致",
  "preview requires locked required component URIs": "必需组件还没有锁定 URI",
  "only validated preview builds can be published": "需要先验证 Preview",
  "release requires a fixed build version": "Release 需要固定版本，不能使用 latest",
  "release requires exact component URIs without wildcards": "组件 URI 不能包含通配符",
  "release requires fixed component versions": "组件版本不能使用 latest",
  "release requires complete GitLab source identity and sha256": "GitLab 组件必须锁定完整来源身份和 SHA-256",
  "release requires GitLab job artifacts to be promoted to a Generic Package or controlled long-term storage":
    "Job Artifact 必须先晋升为 Generic Package 或受控长期制品",
  "release requires GitLab container images to lock an exact digest, repository, and platform":
    "GitLab 容器镜像必须锁定精确 repository、digest 和平台",
  "release requires GitLab container images to pass size, platform, signature, and vulnerability policy":
    "GitLab 容器镜像未通过体积、平台、签名或漏洞策略",
  "release artifact is not available": "Release 制品不可下载",
  "release requires a build without errors": "构建存在错误记录",
};

const errorSurfaces: Record<string, "alert" | "toast"> = {
  AUTH_REQUIRED: "alert",
  AUTH_FORBIDDEN: "toast",
  BUILD_STATE_CONFLICT: "toast",
  MANIFEST_SCHEMA_INVALID: "alert",
  MANIFEST_DRY_RUN_FAILED: "alert",
  BUILD_RELEASE_GATE_BLOCKED: "alert",
  BUILD_PREVIEW_NOT_READY: "alert",
  ARTIFACT_EXPIRED: "alert",
  SCHEDULER_SUBMIT_FAILED: "alert",
  SCHEDULER_STOP_FAILED: "alert",
  STORAGE_UNAVAILABLE: "alert",
  UPSTREAM_UNAVAILABLE: "alert",
  API_UNAVAILABLE: "alert",
};

export interface ErrorLike {
  code?: string;
  status?: number;
  message?: string;
  messageKey?: string;
  severity?: string;
  retryable?: boolean;
  userAction?: string;
  userActionKey?: string;
  requestId?: string;
  correlationId?: string;
  details?: ApiErrorDetail[];
}

export function translateError(error: ErrorLike | null | undefined): string {
  if (!error) return "操作失败";
  return (
    (error.messageKey && messageKeys[error.messageKey]) ||
    (error.code && errorMessages[error.code]) ||
    translateLegacyReason(error.message) ||
    error.message ||
    "操作失败"
  );
}

export function translateUserAction(error: ErrorLike | null | undefined): string {
  if (!error) return "";
  return (
    (error.userActionKey && userActionKeys[error.userActionKey]) ||
    translateLegacyReason(error.userAction) ||
    error.userAction ||
    ""
  );
}

export function translateErrorDetail(detail: Partial<ApiErrorDetail> | null | undefined): ApiErrorDetail {
  if (!detail) return { title: "", message: "" };
  return {
    ...detail,
    title:
      (detail.code && detailTitleMessages[detail.code]) ||
      (detail.titleKey && messageKeys[detail.titleKey]) ||
      detail.title ||
      "",
    message:
      (detail.code && detailMessages[detail.code]) ||
      (detail.messageKey && messageKeys[detail.messageKey]) ||
      translateLegacyReason(detail.message) ||
      detail.message ||
      "",
  };
}

export function translateLegacyReason(reason: string | null | undefined): string {
  const normalized = String(reason || "").trim();
  if (!normalized) return "";
  return legacyReasonMessages[normalized] || normalized;
}

export function errorSurface(error: ErrorLike | null | undefined): "alert" | "toast" {
  if (!error) return "alert";
  if (error.code && errorSurfaces[error.code]) return errorSurfaces[error.code];
  if (error.status === 409) return "toast";
  if (error.severity === "critical") return "alert";
  return "alert";
}
