package api

import (
	"net/http"
	"strings"
	"time"

	"vela/conductor/internal/domain"
)

const executionGraphSchemaVersion = "vela.execution-graph/v1"

func (s Server) getBuildExecutionGraph(w http.ResponseWriter, r *http.Request) {
	build, err := s.store.ReadBuild(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, buildExecutionGraph(build))
}

func buildExecutionGraph(build domain.Build) domain.ExecutionGraph {
	runnerClaimedAt, _ := executionLogTime(build, "claimed by runner")
	packageCreatedAt, packageCreated := executionLogTime(build, "package created:")
	packageFailedAt, packageFailed := executionLogTime(build, "failed:")

	approvalStatus, approvalSummary := executionApprovalState(build)
	dispatchStatus, dispatchSummary := executionDispatchState(build)
	runnerStatus, runnerSummary := executionRunnerState(build)
	packageStatus, packageSummary, packageError := executionPackageState(build, packageCreated, packageFailed)
	artifactStatus, artifactSummary := executionArtifactState(build, build.ArtifactUploadID != "", "final artifact")
	checksumStatus, checksumSummary := executionArtifactState(build, build.ChecksumUploadID != "", "checksum")
	verificationStatus, verificationSummary := executionVerificationState(build)
	previewStatus, previewSummary := executionPreviewState(build)
	releaseStatus, releaseSummary := executionReleaseState(build)
	publishStatus, publishSummary := executionPublishState(build)

	completedAt := terminalCompletionTime(build)
	return domain.ExecutionGraph{
		SchemaVersion: executionGraphSchemaVersion,
		BuildID:       build.ID,
		UpdatedAt:     build.UpdatedAt,
		Nodes: []domain.ExecutionGraphNode{
			executionNode("request", "request", "创建构建", "succeeded", "BuildLock 已生成，等待后续处理。", timeRef(build.CreatedAt), timeRef(build.CreatedAt), ""),
			executionNode("approval", "approval", "审批", approvalStatus, approvalSummary, nil, build.ApprovedAt, ""),
			executionNode("dispatch", "dispatch", "调度 Runner", dispatchStatus, dispatchSummary, firstTime(build.DispatchStartedAt, build.ApprovedAt), runnerClaimedAt, ""),
			executionNode("runner", "runner", "Runner 执行", runnerStatus, runnerSummary, build.DispatchStartedAt, completedAt, build.Error),
			executionNode("package", "package", "生成安装包", packageStatus, packageSummary, build.DispatchStartedAt, firstTime(packageCreatedAt, packageFailedAt, completedAt), packageError),
			executionNode("artifact", "artifact", "上传最终制品", artifactStatus, artifactSummary, packageCreatedAt, build.ArtifactVerifiedAt, ""),
			executionNode("checksum", "checksum", "上传校验和", checksumStatus, checksumSummary, packageCreatedAt, build.ArtifactVerifiedAt, ""),
			executionNode("verification", "verification", "服务端读回校验", verificationStatus, verificationSummary, build.ArtifactVerifiedAt, build.ArtifactVerifiedAt, ""),
			executionNode("preview", "preview", "QA 验收", previewStatus, previewSummary, build.ArtifactVerifiedAt, qaQualificationTime(build), ""),
			executionNode("release", "release", "通道准入门禁", releaseStatus, releaseSummary, qaQualificationTime(build), releaseCompletionTime(build), ""),
			executionNode("publish", "publish", "发布单治理", publishStatus, publishSummary, qaQualificationTime(build), nil, ""),
		},
		Edges: []domain.ExecutionGraphEdge{
			{ID: "request-approval", Source: "request", Target: "approval"},
			{ID: "approval-dispatch", Source: "approval", Target: "dispatch"},
			{ID: "dispatch-runner", Source: "dispatch", Target: "runner"},
			{ID: "runner-package", Source: "runner", Target: "package"},
			{ID: "package-artifact", Source: "package", Target: "artifact"},
			{ID: "artifact-checksum", Source: "artifact", Target: "checksum"},
			{ID: "checksum-verification", Source: "checksum", Target: "verification"},
			{ID: "verification-preview", Source: "verification", Target: "preview"},
			{ID: "preview-release", Source: "preview", Target: "release"},
			{ID: "release-publish", Source: "release", Target: "publish"},
		},
	}
}

func executionNode(id string, kind string, title string, status string, summary string, startedAt *time.Time, completedAt *time.Time, errorMessage string) domain.ExecutionGraphNode {
	return domain.ExecutionGraphNode{ID: id, Kind: kind, Title: title, Status: status, Summary: summary, StartedAt: startedAt, CompletedAt: completedAt, Error: errorMessage}
}

func executionApprovalState(build domain.Build) (string, string) {
	if build.ApprovedAt != nil {
		return "succeeded", "已审批，允许进入 Runner 调度。"
	}
	switch build.Status {
	case domain.BuildRejected:
		return "failed", "构建请求已被拒绝。"
	case domain.BuildCanceled:
		return "canceled", "构建在审批前被取消。"
	case domain.BuildPendingApproval:
		return "running", "等待具备权限的操作员审批。"
	default:
		return "succeeded", "构建已越过审批阶段。"
	}
}

func executionDispatchState(build domain.Build) (string, string) {
	switch build.Status {
	case domain.BuildPendingApproval:
		return "blocked", "审批完成后才会创建 Runner 调度。"
	case domain.BuildRejected, domain.BuildCanceled:
		return "skipped", "构建没有进入 Runner 调度。"
	case domain.BuildDispatching, domain.BuildQueued:
		return "running", "已提交调度，等待 Runner 领取。"
	}
	if build.DispatchStartedAt != nil || build.RunnerID != "" {
		return "succeeded", "Runner 已领取调度任务。"
	}
	return "pending", "等待调度器准备任务。"
}

func executionRunnerState(build domain.Build) (string, string) {
	switch build.Status {
	case domain.BuildRunning:
		return "running", "Runner 正在执行，并持续回传日志与心跳。"
	case domain.BuildSucceeded:
		return "succeeded", "Runner 已报告构建成功。"
	case domain.BuildFailed:
		return "failed", firstNonEmpty(build.Error, "Runner 报告构建失败。")
	case domain.BuildCanceled:
		return "canceled", "Runner 执行被取消。"
	case domain.BuildRejected:
		return "skipped", "构建未获得 Runner 执行资格。"
	case domain.BuildPendingApproval, domain.BuildDispatching, domain.BuildQueued:
		return "pending", "等待 Runner 领取任务。"
	default:
		return "pending", "等待 Runner 状态。"
	}
}

func executionPackageState(build domain.Build, packageCreated bool, packageFailed bool) (string, string, string) {
	if packageCreated {
		return "succeeded", "Runner 已生成安装包。", ""
	}
	if packageFailed {
		return "failed", "Runner 在生成安装包前或期间失败。", build.Error
	}
	if build.Status == domain.BuildRunning {
		return "running", "等待 Runner 生成安装包。", ""
	}
	if build.Status == domain.BuildFailed {
		return "failed", "未观察到成功的安装包生成记录。", build.Error
	}
	if build.Status == domain.BuildCanceled || build.Status == domain.BuildRejected {
		return "skipped", "构建未完成安装包生成。", ""
	}
	return "pending", "等待 Runner 开始打包。", ""
}

func executionArtifactState(build domain.Build, uploaded bool, label string) (string, string) {
	if uploaded {
		return "succeeded", "已绑定到当前构建尝试。"
	}
	if build.Status == domain.BuildRunning {
		return "pending", "安装包生成后将上传" + label + "。"
	}
	if build.Status == domain.BuildFailed {
		return "blocked", "构建失败，未形成可验证的" + label + "。"
	}
	if build.Status == domain.BuildCanceled || build.Status == domain.BuildRejected {
		return "skipped", "构建未进入制品上传阶段。"
	}
	return "pending", "等待制品上传。"
}

func executionVerificationState(build domain.Build) (string, string) {
	switch build.ArtifactVerificationStatus {
	case "verified":
		return "succeeded", "最终制品与 checksum 已完成服务端读回校验。"
	case "legacy-unverified":
		return "blocked", "旧 Runner 完成方式未提供可验证的服务端输出绑定。"
	}
	if build.ArtifactUploadID != "" || build.ChecksumUploadID != "" {
		return "running", "等待服务端完成制品与 checksum 校验。"
	}
	if build.Status == domain.BuildFailed {
		return "blocked", "构建未提供可读回验证的输出。"
	}
	return "pending", "等待 Runner 上传制品和 checksum。"
}

func executionPreviewState(build domain.Build) (string, string) {
	if build.QAQualification != nil {
		switch build.QAQualification.Status {
		case domain.QAQualificationReleaseEligible:
			return "succeeded", "QA 已验收，可按准入通道绑定发布单。"
		case domain.QAQualificationRejected:
			return "failed", firstNonEmpty(build.QAQualification.Summary, "QA 未通过。")
		}
	}
	switch build.Status {
	case domain.BuildSucceeded:
		return "pending", "候选包已生成，等待 QA 回归验收。"
	case domain.BuildFailed, domain.BuildCanceled, domain.BuildRejected:
		return "skipped", "构建未完成，无法进行 QA 验收。"
	default:
		return "pending", "等待候选制品。"
	}
}

func executionReleaseState(build domain.Build) (string, string) {
	check := buildReleaseCheck(build)
	if check.ReleaseReady {
		return "succeeded", "候选包满足 QA 资格及 stable 来源门禁；发布由独立发布单管理。"
	}
	if build.Status == domain.BuildFailed || build.Status == domain.BuildCanceled || build.Status == domain.BuildRejected {
		return "skipped", "构建未满足通道准入条件。"
	}
	return "blocked", firstNonEmpty(releaseCheckSummary(check).FirstBlockedReason, "等待 QA 验收及通道门禁检查。")
}

func executionPublishState(build domain.Build) (string, string) {
	if build.Status == domain.BuildFailed || build.Status == domain.BuildCanceled || build.Status == domain.BuildRejected {
		return "skipped", "构建未进入发布单治理。"
	}
	if len(build.ReleaseRefs) > 0 {
		return "pending", "候选包已关联发布单；重封包、终审与通道状态请查看发布单。"
	}
	if build.QAQualification != nil && build.QAQualification.Status == domain.QAQualificationReleaseEligible {
		return "pending", "QA 已验收，等待绑定独立发布单。"
	}
	return "blocked", "需要先完成 QA 验收。"
}

func executionLogTime(build domain.Build, phrase string) (*time.Time, bool) {
	needle := strings.ToLower(phrase)
	for index := len(build.Logs) - 1; index >= 0; index-- {
		entry := build.Logs[index]
		if strings.Contains(strings.ToLower(entry.Message), needle) {
			at := entry.Time
			return &at, true
		}
	}
	return nil, false
}

func terminalCompletionTime(build domain.Build) *time.Time {
	switch build.Status {
	case domain.BuildSucceeded, domain.BuildFailed, domain.BuildCanceled, domain.BuildRejected:
		return timeRef(build.UpdatedAt)
	default:
		return nil
	}
}

func releaseCompletionTime(build domain.Build) *time.Time {
	if buildReleaseCheck(build).ReleaseReady {
		return qaQualificationTime(build)
	}
	return nil
}

func qaQualificationTime(build domain.Build) *time.Time {
	if build.QAQualification == nil {
		return nil
	}
	return timeRef(build.QAQualification.VerifiedAt)
}

func timeRef(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copy := value
	return &copy
}

func firstTime(values ...*time.Time) *time.Time {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}
