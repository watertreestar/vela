import type { ApiErrorDetail } from "../types/vela";

const errorMessages: Record<string, string> = {
  AUTH_REQUIRED: "请先登录后再继续",
  AUTH_FORBIDDEN: "当前账号没有执行该操作的权限",
  AUTH_INVALID_CREDENTIALS: "用户名或密码不正确，或账号已停用",
  AUTH_RATE_LIMITED: "登录失败次数过多，请稍后再试",
  AUTH_LOCAL_ACCOUNT_REQUIRED: "仅内置本地账号支持在此修改密码",
  AUTH_PASSWORD_CHANGE_REQUIRED: "请先修改初始或重置密码后再继续操作",
  SECRET_BACKEND_POLICY_VIOLATION: "密钥后端配置超出启动安全边界",
  USER_NOT_FOUND: "用户不存在",
  USER_ALREADY_EXISTS: "用户名已存在",
  USER_LAST_ADMIN_PROTECTED: "系统至少需要保留一个启用中的管理员账号",
  USER_SELF_DELETE_FORBIDDEN: "不能删除当前已登录的管理员账号",
  VALIDATION_INVALID_JSON: "请求 JSON 无法解析",
  VALIDATION_REQUIRED_FIELD: "缺少必填字段",
  VALIDATION_INVALID_REQUEST: "请求参数不正确",
  MANIFEST_SCHEMA_INVALID: "产品配置校验失败",
  MANIFEST_DRY_RUN_FAILED: "产品配置预检失败",
  PRODUCT_ALREADY_EXISTS: "产品标识已存在，请更换其他标识",
  RESOURCE_NOT_FOUND: "资源不存在",
  BUILD_NOT_FOUND: "构建不存在",
  BUILD_STATE_CONFLICT: "当前构建状态不允许执行该操作",
  BUILD_CREATE_INVALID_RELEASE_CHANNEL: "不能直接创建 Release 构建",
  BUILD_RELEASE_GATE_BLOCKED: "Release 门禁未通过",
  BUILD_PREVIEW_NOT_READY: "Preview 验证门禁未通过",
  BUILD_ARTIFACT_NOT_AVAILABLE: "构建制品不可下载",
  WINDOWS_SIGNING_NOT_CONFIGURED: "服务端尚未配置 Windows 代码签名命令（WINDOWS_SIGNING_CMD），请取消勾选签名或先配置签名证书",
  WINDOWS_SIGNING_REQUIRED_BUT_NOT_APPLIED: "本次构建要求 Windows 代码签名，但构建器未完成签名校验",
  CONFIG_FILE_PATH_INVALID: "配置文件路径不合法或命中系统保留路径，请使用安全相对路径（如 conf/app.yaml）",
  CONFIG_FILE_SCOPE_INVALID: "配置文件作用层级或名称不合法",
  CONFIG_FILE_NOT_UTF8: "配置文件正文必须是有效的 UTF-8 文本",
  CONFIG_FILE_TOO_LARGE: "配置文件正文超过 1 MiB 大小限制",
  CONFIG_FILE_PLAINTEXT_SECRET_FORBIDDEN: "禁止在配置文件中保存明文私钥，请改用 secret:<name> 密钥引用",
  CONFIG_FILE_OVERRIDES_TOO_MANY: "单次构建临时覆盖的配置文件数量超过上限",
  COMPONENT_TARGET_PATH_INVALID: "组件包内落盘路径不合法或命中系统保留路径",
  COMPONENT_TARGET_PATH_CONFLICT: "组件落盘路径与其他组件或配置文件路径冲突",
  COMPONENT_EXTRACT_UNSUPPORTED: "容器镜像来源不支持自动解压，请关闭自动解压或更换文件制品来源",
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
  RELEASE_NOT_FOUND: "发布单不存在",
  RELEASE_ALREADY_OPEN: "相同产品、版本和通道已有未结束的发布单",
  RELEASE_STATE_CONFLICT: "当前发布单状态不允许此操作",
  RELEASE_REVISION_CONFLICT: "发布单已有新修订，请重新载入并合并草稿",
  RELEASE_ENGINEERING_NOTES_INCOMPLETE: "研发说明缺少迁移或不兼容声明，或内容互斥",
  RELEASE_DRIFT_UNACKNOWLEDGED: "组件漂移尚未由研发确认",
  RELEASE_APPROVAL_SOD_VIOLATION: "终审职责分离检查失败，请由独立管理员审批",
  REPACKAGE_ALREADY_RUNNING: "目标平台正在封包，不能重复提交",
  REPACKAGE_INTEGRITY_MISMATCH: "封包锁、文档摘要或冒烟证据不一致",
  BUILD_IN_USE_BY_RELEASE: "构建已被发布单引用，不能撤销 QA 资格",
  BUILD_KIND_NOT_ELIGIBLE: "此类构建不能进行 QA 验收或作为发布源",
  CHANNEL_POINTER_NOT_FOUND: "通道尚无生效的发布指针",
  CHANNEL_ROLLBACK_TARGET_INVALID: "回滚目标不在历史中或产物已不可用",
  CHANNEL_TOKEN_INVALID: "分发令牌无效",
  GITLAB_PROJECT_NOT_FOUND: "纳管 GitLab 项目不存在",
  GITLAB_REF_NOT_ALLOWED: "项目策略不允许触发此分支或标签",
  GITLAB_PROJECT_ALREADY_MANAGED: "此 GitLab 项目已纳管",
  GITLAB_PROJECT_IDENTITY_IMMUTABLE: "已纳管项目的身份不可变更，请新建纳管记录",
  GITLAB_PROJECT_DISABLED: "此 GitLab 项目已停用",
  GITLAB_PIPELINE_VARIABLE_FORBIDDEN: "项目策略不允许此流水线变量",
  GITLAB_PIPELINE_IDENTITY_MISMATCH: "流水线不属于所选纳管项目",
  GITLAB_JOB_IDENTITY_MISMATCH: "任务不属于所选项目流水线",
  GITLAB_HUB_ALREADY_RUNNING: "GitLab 项目协调器已在运行",
  OCI_REGISTRY_NOT_FOUND: "OCI 镜像仓库不存在",
  OCI_REGISTRY_AUTH_FAILED: "OCI 仓库认证失败，请检查 SecretRef 与令牌范围",
  OCI_REPOSITORY_NOT_ALLOWED: "镜像仓库路径不在允许范围内",
  COMPONENT_ARTIFACT_VERIFY_FAILED: "组件产物来源或内容核验失败",
  COMPONENT_BUILD_REQUEST_NOT_FOUND: "组件构建请求不存在",
  COMPONENT_BUILD_REQUEST_CONFLICT: "组件构建请求状态已变化，请刷新",
  COMPONENT_OUTPUT_MANIFEST_INVALID: "组件输出清单不符合契约",
  COMPONENT_OUTPUT_PROVENANCE_MISMATCH: "组件输出来源与请求执行不一致",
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
  "preview.kind": "只有候选构建可以取得 QA 发布资格",
  "preview.output-available": "候选产物或校验文件缺失、过期或不可下载",
  "release.oci-source-identity": "OCI 镜像必须锁定仓库、精确 digest、平台及 Provider 位置",
  "preview.succeeded": "需要先完成 Preview 构建",
  "preview.channel": "Preview 验证只接受 preview 通道",
  "preview.artifact": "Preview 制品不可下载",
  "preview.build-lock": "构建锁未生成",
  "preview.lock-identity": "构建锁与构建参数不一致",
  "preview.required-components": "必需组件还没有锁定 URI",
  "release.qa-eligible": "QA 资格尚未包含所检查的目标通道",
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
  "preview.kind": "构建类型为候选",
  "preview.output-available": "候选输出可用",
  "release.oci-source-identity": "OCI 来源身份完整且不可变",
  "preview.succeeded": "Preview 构建已成功",
  "preview.channel": "构建通道为 Preview",
  "preview.artifact": "Preview 制品可下载",
  "preview.build-lock": "构建锁已生成",
  "preview.lock-identity": "构建锁与构建参数一致",
  "preview.required-components": "必需组件已锁定 URI",
  "release.qa-eligible": "QA 已准入目标通道",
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
    // A generic server message key must not hide a more specific error code.
    (error.messageKey === "errors.request.failed" && error.code && errorMessages[error.code]) ||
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
