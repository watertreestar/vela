package api

import (
	"net/http"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestBuildExecutionGraphRouteReturnsObservedLifecycle(t *testing.T) {
	store, _ := newTestServerStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	approved, dispatched := now.Add(time.Minute), now.Add(2*time.Minute)
	verified, validated := now.Add(3*time.Minute), now.Add(4*time.Minute)
	build := domain.Build{
		ID: "graph-build", ProductID: "lsap", Target: "linux", Profile: "qa", Version: "1.0.0", ReleaseChannel: "preview",
		Status: domain.BuildSucceeded, RunnerID: "runner-1", DispatchStartedAt: &dispatched, ApprovedAt: &approved,
		ArtifactUploadID: "output-1", ChecksumUploadID: "checksum-1", ArtifactVerificationStatus: "verified", ArtifactVerifiedAt: &verified,
		QAQualification: &domain.BuildQAQualification{Status: domain.QAQualificationReleaseEligible, EligibleChannels: []string{"stable"}, VerifiedAt: validated},
		BuildLock:       domain.BuildLock{BuildID: "graph-build", ProductID: "lsap", Target: "linux", Profile: "qa", Version: "1.0.0", ReleaseChannel: "preview"},
		CreatedAt:       now, UpdatedAt: validated,
		Logs: []domain.BuildLog{
			{Time: now.Add(150 * time.Second), Source: "runner-1", Message: "claimed by runner runner-1"},
			{Time: now.Add(170 * time.Second), Source: "runner-1", Message: "package created: /tmp/lsap.tar.gz"},
		},
	}
	if err := store.SaveBuild(build); err != nil {
		t.Fatal(err)
	}

	response := doRequest(t, NewServer(store, nil, nil).Routes(), http.MethodGet, "/api/builds/graph-build/execution-graph", "")
	assertStatus(t, response, http.StatusOK)
	var graph domain.ExecutionGraph
	decodeJSON(t, response, &graph)
	if graph.SchemaVersion != executionGraphSchemaVersion || graph.BuildID != build.ID {
		t.Fatalf("unexpected graph identity: %#v", graph)
	}
	if node := graphNode(t, graph, "runner"); node.Status != "succeeded" {
		t.Fatalf("runner state should be observed as succeeded: %#v", node)
	}
	if node := graphNode(t, graph, "dispatch"); node.StartedAt == nil || node.CompletedAt == nil || node.CompletedAt.Before(*node.StartedAt) {
		t.Fatalf("dispatch timestamps should be chronological when claim evidence exists: %#v", node)
	}
	if node := graphNode(t, graph, "package"); node.Status != "succeeded" || node.CompletedAt == nil {
		t.Fatalf("package state should include successful log evidence: %#v", node)
	}
	if node := graphNode(t, graph, "verification"); node.Status != "succeeded" {
		t.Fatalf("verification state should be verified: %#v", node)
	}
	if node := graphNode(t, graph, "preview"); node.Status != "succeeded" || node.CompletedAt == nil || !node.CompletedAt.Equal(validated) {
		t.Fatalf("QA state should include qualification evidence: %#v", node)
	}
}

func TestBuildExecutionGraphMarksRunnerFailure(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	build := domain.Build{
		ID: "failed-graph", Status: domain.BuildFailed, RunnerID: "runner-2", Error: "dagger exited with status 1",
		CreatedAt: now, UpdatedAt: now.Add(time.Minute), Logs: []domain.BuildLog{{Time: now.Add(30 * time.Second), Source: "runner-2", Message: "failed: dagger exited with status 1"}},
	}
	graph := buildExecutionGraph(build)
	if node := graphNode(t, graph, "runner"); node.Status != "failed" || node.Error != build.Error {
		t.Fatalf("runner failure was not represented: %#v", node)
	}
	if node := graphNode(t, graph, "package"); node.Status != "failed" {
		t.Fatalf("package failure was not represented: %#v", node)
	}
	if node := graphNode(t, graph, "preview"); node.Status != "skipped" {
		t.Fatalf("preview should be skipped after runner failure: %#v", node)
	}
}

func graphNode(t *testing.T, graph domain.ExecutionGraph, id string) domain.ExecutionGraphNode {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("node %q missing from graph: %#v", id, graph.Nodes)
	return domain.ExecutionGraphNode{}
}
