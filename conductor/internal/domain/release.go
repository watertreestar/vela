package domain

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	ReleaseChannelBeta   = "beta"
	ReleaseChannelRC     = "rc"
	ReleaseChannelStable = "stable"

	BuildKindCandidate        = "candidate"
	BuildKindReleaseRepackage = "release_repackage"

	QAQualificationUnverified      = "unverified"
	QAQualificationReleaseEligible = "release_eligible"
	QAQualificationRejected        = "rejected"

	ReleaseDocsDrafting      = "drafting"
	ReleaseDocsPendingReview = "pending_review"
	ReleaseDocsApproved      = "approved"

	ReleaseArtifactsUnbound        = "unbound"
	ReleaseArtifactsPartiallyBound = "partially_bound"
	ReleaseArtifactsReady          = "ready"

	ReleaseRepackageNotStarted = "not_started"
	ReleaseRepackageRunning    = "running"
	ReleaseRepackageSucceeded  = "succeeded"
	ReleaseRepackageFailed     = "failed"

	ReleaseStatusOpen                 = "open"
	ReleaseStatusPendingFinalApproval = "pending_final_approval"
	ReleaseStatusPublished            = "published"
	ReleaseStatusCanceled             = "canceled"

	ReleaseDriftNone         = "none"
	ReleaseDriftDetected     = "drift_detected"
	ReleaseDriftAcknowledged = "drift_acknowledged"
)

// BuildQAQualification records QA regression verification independently from
// ProductRelease document drafting so both tracks can progress in parallel.
type BuildQAQualification struct {
	Status           string    `json:"status"` // unverified | release_eligible | rejected
	EligibleChannels []string  `json:"eligibleChannels,omitempty"`
	VerifiedBy       string    `json:"verifiedBy,omitempty"`
	VerifiedRole     string    `json:"verifiedRole,omitempty"`
	VerifiedAt       time.Time `json:"verifiedAt,omitempty"`
	Summary          string    `json:"summary,omitempty"`
	TestReportURL    string    `json:"testReportUrl,omitempty"`
	KnownIssues      string    `json:"knownIssues,omitempty"`
}

// ReleaseDocsSnapshot is the read-only text payload injected into
// context/release-docs/ during a controlled BuildLock Repackage.
type ReleaseDocsSnapshot struct {
	ProductReleaseID     string              `json:"productReleaseId"`
	Version              string              `json:"version"`
	TargetChannel        string              `json:"targetChannel"`
	ReleaseTitle         string              `json:"releaseTitle"`
	ReleaseNotesMarkdown string              `json:"releaseNotesMarkdown"`
	ReleaseNotesPlain    string              `json:"releaseNotesPlain,omitempty"`
	ChangeItems          []ReleaseChangeItem `json:"changeItems,omitempty"`
	MigrationGuide       string              `json:"migrationGuide,omitempty"`
	NoMigrationRequired  bool                `json:"noMigrationRequired"`
	BreakingChanges      []string            `json:"breakingChanges,omitempty"`
	NoBreakingChanges    bool                `json:"noBreakingChanges"`
	RollbackGuide        string              `json:"rollbackGuide,omitempty"`
	UpgradeNotice        string              `json:"upgradeNotice,omitempty"`
	GeneratedAt          time.Time           `json:"generatedAt"`
}

// CanonicalSHA256 computes a stable SHA-256 digest over the document contents,
// excluding GeneratedAt so identical text produces an identical digest.
func (d ReleaseDocsSnapshot) CanonicalSHA256() (string, error) {
	value, err := canonicalJSONValue(d)
	if err != nil {
		return "", err
	}
	delete(value.(map[string]any), "generatedAt")
	return hashCanonicalValue(value)
}

// BuildReleaseRef is a read-only projection attached to Build queries showing
// which ProductReleases and active channels reference the build.
type BuildReleaseRef struct {
	ProductReleaseID string     `json:"productReleaseId"`
	Channel          string     `json:"channel"`
	ReleaseStatus    string     `json:"releaseStatus"`
	Role             string     `json:"role"` // source_qa | final_repackage
	IsCurrentChannel bool       `json:"isCurrentChannel"`
	PublishedAt      *time.Time `json:"publishedAt,omitempty"`
}

// ProductRelease coordinates dual-track parallel release governance:
// Track A (product + engineering docs) and Track B (QA build qualification),
// joined via controlled BuildLock Repackage and atomic ChannelPointer update.
type ProductRelease struct {
	ID                       string                          `json:"id"`
	ProductID                string                          `json:"productId"`
	Version                  string                          `json:"version"`
	TargetChannel            string                          `json:"targetChannel"` // beta | rc | stable
	TargetPlatforms          []string                        `json:"targetPlatforms"`
	WindowsSigning           *bool                           `json:"windowsSigning,omitempty"`
	CreatedBy                string                          `json:"createdBy"`
	CreatedRole              string                          `json:"createdRole,omitempty"`
	DocsStatus               string                          `json:"docsStatus"`      // drafting | pending_review | approved
	ArtifactsStatus          string                          `json:"artifactsStatus"` // unbound | partially_bound | ready
	RepackageStatus          string                          `json:"repackageStatus"` // not_started | running | succeeded | failed
	ReleaseStatus            string                          `json:"releaseStatus"`   // open | pending_final_approval | published | canceled
	ProductNotes             *ProductReleaseProductNotes     `json:"productNotes,omitempty"`
	ProductNotesRevision     int                             `json:"productNotesRevision"`
	EngineeringNotes         *ProductReleaseEngineeringNotes `json:"engineeringNotes,omitempty"`
	EngineeringNotesRevision int                             `json:"engineeringNotesRevision"`
	DocsReviewedBy           string                          `json:"docsReviewedBy,omitempty"`
	DocsReviewedAt           *time.Time                      `json:"docsReviewedAt,omitempty"`
	BoundBuilds              []ProductReleaseBoundBuild      `json:"boundBuilds,omitempty"`
	FinalApproval            *ProductReleaseApproval         `json:"finalApproval,omitempty"`
	NotesRevisions           []ReleaseNotesRevision          `json:"notesRevisions,omitempty"`
	EvidenceArchiveURI       string                          `json:"evidenceArchiveUri,omitempty"`
	NotesRepackagePending    bool                            `json:"notesRepackagePending,omitempty"`
	Revision                 int                             `json:"revision"`
	CreatedAt                time.Time                       `json:"createdAt"`
	UpdatedAt                time.Time                       `json:"updatedAt"`
	PublishedAt              *time.Time                      `json:"publishedAt,omitempty"`
}

type ProductReleaseFilter struct {
	ProductID     string
	Channel       string
	ReleaseStatus string
	DocsStatus    string
	BuildID       string
	Limit         int
}

type ReleaseChangeItem struct {
	Type string `json:"type"` // feature | fix | improvement | breaking | security
	Text string `json:"text"`
}

type ProductReleaseProductNotes struct {
	ReleaseTitle         string              `json:"releaseTitle"`
	ChangeItems          []ReleaseChangeItem `json:"changeItems,omitempty"`
	ReleaseNotesMarkdown string              `json:"releaseNotesMarkdown"`
	UpgradeNotice        string              `json:"upgradeNotice,omitempty"`
	Audience             string              `json:"audience,omitempty"`
	Confirmed            bool                `json:"confirmed"`
	UpdatedBy            string              `json:"updatedBy"`
	UpdatedAt            time.Time           `json:"updatedAt"`
}

type ProductReleaseEngineeringNotes struct {
	MigrationGuide           string            `json:"migrationGuide,omitempty"`
	NoMigrationRequired      bool              `json:"noMigrationRequired"`
	BreakingChanges          []string          `json:"breakingChanges,omitempty"`
	NoBreakingChanges        bool              `json:"noBreakingChanges"`
	RollbackGuide            string            `json:"rollbackGuide,omitempty"`
	MinDependencies          string            `json:"minDependencies,omitempty"`
	BaselineComponentCommits map[string]string `json:"baselineComponentCommits,omitempty"` // componentId -> commitSha/version/sha256
	Confirmed                bool              `json:"confirmed"`
	UpdatedBy                string            `json:"updatedBy"`
	UpdatedAt                time.Time         `json:"updatedAt"`
}

type ReleaseComponentDiff struct {
	ComponentID string `json:"componentId"`
	FromRef     string `json:"fromRef,omitempty"`
	ToRef       string `json:"toRef,omitempty"`
	ChangeType  string `json:"changeType"` // added | changed | removed
}

type ProductReleaseBoundBuild struct {
	Target                      string                 `json:"target"` // linux | windows
	SourceQABuildID             string                 `json:"sourceQaBuildId"`
	SourceQASHA256              string                 `json:"sourceQaSha256"`
	BuildLockHash               string                 `json:"buildLockHash"`
	BoundBy                     string                 `json:"boundBy"`
	BoundAt                     time.Time              `json:"boundAt"`
	DriftStatus                 string                 `json:"driftStatus"` // none | drift_detected | drift_acknowledged
	DriftDiffs                  []ReleaseComponentDiff `json:"driftDiffs,omitempty"`
	DriftAcknowledgedBy         string                 `json:"driftAcknowledgedBy,omitempty"`
	DriftAcknowledgedAt         *time.Time             `json:"driftAcknowledgedAt,omitempty"`
	DriftAcknowledgementComment string                 `json:"driftAcknowledgementComment,omitempty"`
	RepackageStatus             string                 `json:"repackageStatus"` // not_started | running | succeeded | failed
	RepackagedBuildID           string                 `json:"repackagedBuildId,omitempty"`
	FinalUploadID               string                 `json:"finalUploadId,omitempty"`
	FinalChecksumUploadID       string                 `json:"finalChecksumUploadId,omitempty"`
	FinalArtifactURI            string                 `json:"finalArtifactUri,omitempty"`
	FinalSHA256                 string                 `json:"finalSha256,omitempty"`
	FinalSize                   int64                  `json:"finalSize,omitempty"`
	DisplayFileName             string                 `json:"displayFileName,omitempty"`
	SmokeVerifiedAt             *time.Time             `json:"smokeVerifiedAt,omitempty"`
	WindowsSigningRequested     bool                   `json:"windowsSigningRequested,omitempty"`
	WindowsSigningApplied       bool                   `json:"windowsSigningApplied,omitempty"`
	WindowsSigningStatus        string                 `json:"windowsSigningStatus,omitempty"`
	RepackageError              string                 `json:"repackageError,omitempty"`
}

type ProductReleaseApproval struct {
	DecidedBy   string    `json:"decidedBy"`
	DecidedRole string    `json:"decidedRole,omitempty"`
	DecidedAt   time.Time `json:"decidedAt"`
	Decision    string    `json:"decision"` // approved | rejected | auto_published
	Comment     string    `json:"comment,omitempty"`
}

type ReleaseNotesRevision struct {
	Revision         int                             `json:"revision"`
	EditedBy         string                          `json:"editedBy"`
	EditedAt         time.Time                       `json:"editedAt"`
	Reason           string                          `json:"reason"`
	ProductNotes     *ProductReleaseProductNotes     `json:"productNotes,omitempty"`
	EngineeringNotes *ProductReleaseEngineeringNotes `json:"engineeringNotes,omitempty"`
}

// ChannelPointer maps (productId, target, channel) atomically to the active
// final release artifact and preserves history for instant rollback.
type ChannelPointer struct {
	ProductID               string                  `json:"productId"`
	Target                  string                  `json:"target"`
	Channel                 string                  `json:"channel"` // beta | rc | stable
	CurrentProductReleaseID string                  `json:"currentProductReleaseId"`
	CurrentBuildID          string                  `json:"currentBuildId"` // final repackaged build
	SourceQABuildID         string                  `json:"sourceQaBuildId,omitempty"`
	CurrentVersion          string                  `json:"currentVersion"`
	UploadID                string                  `json:"uploadId"`
	ChecksumUploadID        string                  `json:"checksumUploadId,omitempty"`
	ArtifactURI             string                  `json:"artifactUri"`
	SHA256                  string                  `json:"sha256"`
	Size                    int64                   `json:"size"`
	DisplayFileName         string                  `json:"displayFileName"`
	UpdatedBy               string                  `json:"updatedBy"`
	UpdatedAt               time.Time               `json:"updatedAt"`
	History                 []ChannelPointerHistory `json:"history,omitempty"`
	ReleaseDocs             *ReleaseDocsSnapshot    `json:"releaseDocs,omitempty"`
	ReleaseDocsSHA256       string                  `json:"releaseDocsSha256,omitempty"`
}

type ChannelPointerHistory struct {
	ProductReleaseID  string               `json:"productReleaseId"`
	BuildID           string               `json:"buildId"`
	SourceQABuildID   string               `json:"sourceQaBuildId,omitempty"`
	Version           string               `json:"version"`
	UploadID          string               `json:"uploadId"`
	ChecksumUploadID  string               `json:"checksumUploadId,omitempty"`
	ArtifactURI       string               `json:"artifactUri,omitempty"`
	Size              int64                `json:"size"`
	ReleaseDocs       *ReleaseDocsSnapshot `json:"releaseDocs,omitempty"`
	ReleaseDocsSHA256 string               `json:"releaseDocsSha256,omitempty"`
	SHA256            string               `json:"sha256"`
	DisplayFileName   string               `json:"displayFileName,omitempty"`
	Action            string               `json:"action"` // publish | rollback
	Reason            string               `json:"reason,omitempty"`
	ActorID           string               `json:"actorId"`
	ActivatedAt       time.Time            `json:"activatedAt"`
	ReplacedAt        *time.Time           `json:"replacedAt,omitempty"`
}

func ValidateReleaseChannel(channel string) error {
	switch strings.TrimSpace(channel) {
	case ReleaseChannelBeta, ReleaseChannelRC, ReleaseChannelStable:
		return nil
	default:
		return fmt.Errorf("unsupported release channel %q: must be beta, rc, or stable", channel)
	}
}

func validateTargetPlatform(target string) error {
	switch strings.TrimSpace(target) {
	case "linux", "windows":
		return nil
	default:
		return fmt.Errorf("unsupported target platform %q: must be linux or windows", target)
	}
}

func (r *ProductRelease) RecomputeDerivedStates() {
	productConfirmed := r.ProductNotes != nil && r.ProductNotes.Confirmed
	engineeringConfirmed := r.EngineeringNotes != nil && r.EngineeringNotes.Confirmed
	switch {
	case productConfirmed && engineeringConfirmed:
		r.DocsStatus = ReleaseDocsApproved
	case productConfirmed || engineeringConfirmed:
		r.DocsStatus = ReleaseDocsPendingReview
	default:
		r.DocsStatus = ReleaseDocsDrafting
	}
	expected := map[string]bool{}
	for _, target := range r.TargetPlatforms {
		expected[target] = true
	}
	boundCount := 0
	runningCount := 0
	failedCount := 0
	succeededCount := 0
	for _, bound := range r.BoundBuilds {
		if !expected[bound.Target] {
			continue
		}
		boundCount++
		switch bound.RepackageStatus {
		case ReleaseRepackageRunning:
			runningCount++
		case ReleaseRepackageFailed:
			failedCount++
		case ReleaseRepackageSucceeded:
			if bound.RepackagedBuildID != "" && bound.FinalUploadID != "" && bound.FinalSHA256 != "" {
				succeededCount++
			}
		}
	}
	switch {
	case boundCount == 0:
		r.ArtifactsStatus = ReleaseArtifactsUnbound
	case boundCount < len(expected):
		r.ArtifactsStatus = ReleaseArtifactsPartiallyBound
	default:
		r.ArtifactsStatus = ReleaseArtifactsReady
	}

	switch {
	case boundCount == 0:
		r.RepackageStatus = ReleaseRepackageNotStarted
	case failedCount > 0:
		r.RepackageStatus = ReleaseRepackageFailed
	case runningCount > 0:
		r.RepackageStatus = ReleaseRepackageRunning
	case boundCount == len(expected) && succeededCount == len(expected):
		r.RepackageStatus = ReleaseRepackageSucceeded
	default:
		r.RepackageStatus = ReleaseRepackageNotStarted
	}
}

func (r ProductRelease) HasUnacknowledgedDrift() bool {
	for _, bound := range r.BoundBuilds {
		if bound.DriftStatus == ReleaseDriftDetected {
			return true
		}
	}
	return false
}

func (r ProductRelease) CanEnterFinalSignoff() (bool, string) {
	if (r.ReleaseStatus == ReleaseStatusPublished && !r.NotesRepackagePending) || r.ReleaseStatus == ReleaseStatusCanceled {
		return false, fmt.Sprintf("product release is in terminal state %q", r.ReleaseStatus)
	}
	if r.DocsStatus != ReleaseDocsApproved {
		return false, "product and engineering docs must be approved first"
	}
	if r.ArtifactsStatus != ReleaseArtifactsReady {
		return false, "all declared target platforms must have release_eligible QA builds bound"
	}
	if r.HasUnacknowledgedDrift() {
		return false, "component drift between docs baseline and bound QA build must be acknowledged"
	}
	if r.RepackageStatus != ReleaseRepackageSucceeded {
		return false, "controlled BuildLock repackage must succeed for all bound targets"
	}
	return true, ""
}

var releaseVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

func (r ProductRelease) Validate() error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("product release id is required")
	}
	if strings.TrimSpace(r.ProductID) == "" {
		return fmt.Errorf("productId is required")
	}
	version := strings.TrimSpace(r.Version)
	if version == "" || strings.EqualFold(version, "latest") || !releaseVersionPattern.MatchString(version) {
		return fmt.Errorf("a fixed version matching [A-Za-z0-9][A-Za-z0-9._+-]{0,63} is required")
	}
	if err := ValidateReleaseChannel(r.TargetChannel); err != nil {
		return err
	}
	if len(r.TargetPlatforms) == 0 {
		return fmt.Errorf("at least one target platform is required")
	}
	seenTargets := map[string]bool{}
	for _, target := range r.TargetPlatforms {
		if err := validateTargetPlatform(target); err != nil {
			return err
		}
		if seenTargets[target] {
			return fmt.Errorf("duplicate target platform %q", target)
		}
		seenTargets[target] = true
	}
	if strings.TrimSpace(r.CreatedBy) == "" {
		return fmt.Errorf("createdBy is required")
	}
	switch r.DocsStatus {
	case ReleaseDocsDrafting, ReleaseDocsPendingReview, ReleaseDocsApproved:
	default:
		return fmt.Errorf("invalid docsStatus %q", r.DocsStatus)
	}
	switch r.ArtifactsStatus {
	case ReleaseArtifactsUnbound, ReleaseArtifactsPartiallyBound, ReleaseArtifactsReady:
	default:
		return fmt.Errorf("invalid artifactsStatus %q", r.ArtifactsStatus)
	}
	switch r.RepackageStatus {
	case ReleaseRepackageNotStarted, ReleaseRepackageRunning, ReleaseRepackageSucceeded, ReleaseRepackageFailed:
	default:
		return fmt.Errorf("invalid repackageStatus %q", r.RepackageStatus)
	}
	switch r.ReleaseStatus {
	case ReleaseStatusOpen, ReleaseStatusPendingFinalApproval, ReleaseStatusPublished, ReleaseStatusCanceled:
	default:
		return fmt.Errorf("invalid releaseStatus %q", r.ReleaseStatus)
	}
	seenBound := map[string]bool{}
	for _, bound := range r.BoundBuilds {
		if !seenTargets[bound.Target] {
			return fmt.Errorf("bound build target %q is not in targetPlatforms", bound.Target)
		}
		if seenBound[bound.Target] {
			return fmt.Errorf("duplicate bound build for target %q", bound.Target)
		}
		seenBound[bound.Target] = true
		if strings.TrimSpace(bound.SourceQABuildID) == "" {
			return fmt.Errorf("bound build for target %q requires sourceQaBuildId", bound.Target)
		}
		if strings.TrimSpace(bound.BuildLockHash) == "" {
			return fmt.Errorf("bound build for target %q requires buildLockHash", bound.Target)
		}
	}
	if r.Revision < 1 {
		return fmt.Errorf("revision must be >= 1")
	}
	return nil
}

func (p ChannelPointer) Validate() error {
	if strings.TrimSpace(p.ProductID) == "" {
		return fmt.Errorf("channel pointer productId is required")
	}
	if err := validateTargetPlatform(p.Target); err != nil {
		return err
	}
	if err := ValidateReleaseChannel(p.Channel); err != nil {
		return err
	}
	if strings.TrimSpace(p.CurrentProductReleaseID) == "" || strings.TrimSpace(p.CurrentBuildID) == "" {
		return fmt.Errorf("channel pointer requires currentProductReleaseId and currentBuildId")
	}
	if strings.TrimSpace(p.CurrentVersion) == "" || strings.EqualFold(strings.TrimSpace(p.CurrentVersion), "latest") {
		return fmt.Errorf("channel pointer requires a fixed currentVersion")
	}
	if strings.TrimSpace(p.UploadID) == "" || strings.TrimSpace(p.SHA256) == "" {
		return fmt.Errorf("channel pointer requires uploadId and sha256")
	}
	return nil
}

// CanonicalBuildLockHash computes a stable content digest for a BuildLock
// ignoring BuildID so a repackage derived from a QA build yields the same hash
// when components, workloads, and config are strictly identical.
func CanonicalBuildLockHash(lock BuildLock) (string, error) {
	components := append([]ResolvedComponent(nil), lock.Components...)
	sort.Slice(components, func(i, j int) bool { return components[i].ID < components[j].ID })
	workloads := append([]ResolvedWorkload(nil), lock.Workloads...)
	sort.Slice(workloads, func(i, j int) bool { return workloads[i].ID < workloads[j].ID })
	value, err := canonicalJSONValue(map[string]any{
		"productId": lock.ProductID, "target": lock.Target, "profile": lock.Profile,
		"customer": lock.Customer, "version": lock.Version, "config": lock.Config,
		"components": components, "workloads": workloads, "templates": lock.Templates,
	})
	if err != nil {
		return "", err
	}
	object := value.(map[string]any)
	if len(lock.Templates) == 0 {
		object["templates"] = nil
	}
	if values, ok := object["components"].([]any); ok {
		for _, component := range values {
			if identity, ok := component.(map[string]any)["sourceIdentity"].(map[string]any); ok {
				delete(identity, "resolvedAt")
			}
		}
	}
	return hashCanonicalValue(value)
}

// ComponentRefFingerprint returns the strongest immutable identifier available
// for a locked component (commitSha > imageDigest > sha256 > version).
func ComponentRefFingerprint(component ResolvedComponent) string {
	if component.SourceIdentity != nil {
		if sha := strings.TrimSpace(component.SourceIdentity.CommitSHA); sha != "" {
			return "commit:" + sha
		}
		if digest := strings.TrimSpace(component.SourceIdentity.ImageDigest); digest != "" {
			return "digest:" + digest
		}
	}
	if sha := strings.TrimSpace(component.SHA256); sha != "" {
		return "sha256:" + sha
	}
	return "version:" + strings.TrimSpace(component.Version)
}

// ComputeComponentDrift compares the engineering docs baseline component refs
// against the bound QA build's locked components. Empty baseline means no
// drift baseline was captured yet (treated as none).
func ComputeComponentDrift(baseline map[string]string, components []ResolvedComponent) (string, []ReleaseComponentDiff) {
	if len(baseline) == 0 {
		return ReleaseDriftNone, nil
	}
	current := make(map[string]string, len(components))
	for _, component := range components {
		current[component.ID] = ComponentRefFingerprint(component)
	}
	ids := make([]string, 0, len(baseline)+len(current))
	seen := map[string]bool{}
	for id := range baseline {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range current {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	diffs := []ReleaseComponentDiff{}
	for _, id := range ids {
		fromRef, hadBase := baseline[id]
		toRef, hasNow := current[id]
		switch {
		case !hadBase && hasNow:
			diffs = append(diffs, ReleaseComponentDiff{ComponentID: id, ToRef: toRef, ChangeType: "added"})
		case hadBase && !hasNow:
			diffs = append(diffs, ReleaseComponentDiff{ComponentID: id, FromRef: fromRef, ChangeType: "removed"})
		case strings.TrimSpace(fromRef) != strings.TrimSpace(toRef):
			diffs = append(diffs, ReleaseComponentDiff{ComponentID: id, FromRef: fromRef, ToRef: toRef, ChangeType: "changed"})
		}
	}
	if len(diffs) == 0 {
		return ReleaseDriftNone, nil
	}
	return ReleaseDriftDetected, diffs
}

// ValidateReleaseNotes is shared by both stores and the HTTP boundary.
func ValidateReleaseNotes(product *ProductReleaseProductNotes, engineering *ProductReleaseEngineeringNotes) error {
	if product != nil && product.Confirmed {
		title := strings.TrimSpace(product.ReleaseTitle)
		notes := strings.TrimSpace(product.ReleaseNotesMarkdown)
		if title == "" || len([]rune(title)) > 120 || notes == "" || len(notes) > 65536 {
			return fmt.Errorf("confirmed product notes require a title (1..120 characters) and release notes (1..65536 bytes)")
		}
	}
	if engineering != nil && engineering.Confirmed {
		hasMigration := strings.TrimSpace(engineering.MigrationGuide) != ""
		hasBreaking := len(engineering.BreakingChanges) > 0
		if hasMigration == engineering.NoMigrationRequired || hasBreaking == engineering.NoBreakingChanges {
			return fmt.Errorf("declare migration and breaking changes, or explicitly confirm neither is required")
		}
		for _, item := range engineering.BreakingChanges {
			if strings.TrimSpace(item) == "" {
				return fmt.Errorf("breaking changes must not contain empty entries")
			}
		}
	}
	return nil
}

func (r ProductRelease) DocsSnapshot(now time.Time) (ReleaseDocsSnapshot, error) {
	if r.ProductNotes == nil || r.EngineeringNotes == nil || !r.ProductNotes.Confirmed || !r.EngineeringNotes.Confirmed {
		return ReleaseDocsSnapshot{}, fmt.Errorf("both document blocks must be confirmed")
	}
	if err := ValidateReleaseNotes(r.ProductNotes, r.EngineeringNotes); err != nil {
		return ReleaseDocsSnapshot{}, err
	}
	p, e := r.ProductNotes, r.EngineeringNotes
	return ReleaseDocsSnapshot{
		ProductReleaseID: r.ID, Version: r.Version, TargetChannel: r.TargetChannel,
		ReleaseTitle: p.ReleaseTitle, ReleaseNotesMarkdown: p.ReleaseNotesMarkdown,
		ChangeItems: p.ChangeItems, UpgradeNotice: p.UpgradeNotice,
		MigrationGuide: e.MigrationGuide, NoMigrationRequired: e.NoMigrationRequired,
		BreakingChanges: e.BreakingChanges, NoBreakingChanges: e.NoBreakingChanges,
		RollbackGuide: e.RollbackGuide, GeneratedAt: now,
	}, nil
}

type ChannelAccessPolicy struct {
	ProductID      string    `json:"productId"`
	Channel        string    `json:"channel"`
	Target         string    `json:"target,omitempty"`
	AccessMode     string    `json:"accessMode"`
	TokenSecretRef string    `json:"tokenSecretRef,omitempty"`
	UpdatedBy      string    `json:"updatedBy,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`
}

func (p ChannelAccessPolicy) Validate() error {
	if strings.TrimSpace(p.ProductID) == "" {
		return fmt.Errorf("productId is required")
	}
	if err := ValidateReleaseChannel(p.Channel); err != nil {
		return err
	}
	if p.Target != "" {
		if err := validateTargetPlatform(p.Target); err != nil {
			return err
		}
	}
	switch p.AccessMode {
	case "platform", "public":
		if p.TokenSecretRef != "" {
			return fmt.Errorf("tokenSecretRef is only valid for token policies")
		}
	case "token":
		if strings.TrimSpace(p.TokenSecretRef) == "" {
			return fmt.Errorf("token policies require tokenSecretRef")
		}
	default:
		return fmt.Errorf("accessMode must be platform, token, or public")
	}
	return nil
}
