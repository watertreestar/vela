package artifact

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"vela/conductor/internal/config"
)

func TestGitLabHubTransportObservesAllJobsAndLiveState(t *testing.T) {
	var state atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "fixture-token" {
			t.Error("missing governed provider token")
		}
		switch r.URL.Path {
		case "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"org/project"}`))
		case "/api/v4/projects/42/repository/branches":
			if r.URL.Query().Get("page") == "1" {
				w.Header().Set("X-Next-Page", "2")
				_, _ = w.Write([]byte(`[{"name":"main","commit":{"id":"abc"}}]`))
			} else {
				_, _ = w.Write([]byte(`[{"name":"develop","commit":{"id":"def"}}]`))
			}
		case "/api/v4/projects/42/repository/tags":
			_, _ = w.Write([]byte(`[{"name":"v1","commit":{"id":"abc"}}]`))
		case "/api/v4/projects/42/pipelines/7":
			status := "running"
			if state.Load() > 0 {
				status = "failed"
			}
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"main","status":"` + status + `"}`))
		case "/api/v4/projects/42/pipelines/7/jobs":
			_, _ = w.Write([]byte(`[{"id":8,"name":"test","stage":"test","status":"failed","pipeline":{"id":7},"commit":{"id":"abc"}}]`))
		case "/api/v4/projects/42/pipelines/7/retry":
			if r.Method != http.MethodPost {
				t.Error("retry must POST")
			}
			_, _ = w.Write([]byte(`{"id":7,"project_id":42,"sha":"abc","ref":"main","status":"pending"}`))
		case "/api/v4/projects/42/jobs/8":
			_, _ = w.Write([]byte(`{"id":8,"pipeline":{"id":7}}`))
		case "/api/v4/projects/42/jobs/8/trace":
			_, _ = w.Write([]byte("first\nsecond\nlast\n"))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer fixture.Close()
	st, err := NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: fixture.URL, GitLabPackageToken: "fixture-token", GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"}})
	if err != nil {
		t.Fatal(err)
	}
	refs, err := st.ListGitLabHubRefs("corp", "42")
	if err != nil || len(refs.Branches) != 2 || len(refs.Tags) != 1 {
		t.Fatalf("refs=%#v %v", refs, err)
	}
	pipeline, err := st.GetGitLabHubPipeline("corp", "42", 7)
	if err != nil || pipeline.Status != "running" {
		t.Fatalf("pipeline=%#v %v", pipeline, err)
	}
	state.Store(1)
	pipeline, err = st.GetGitLabHubPipeline("corp", "42", 7)
	if err != nil || pipeline.Status != "failed" {
		t.Fatalf("hub reused catalog cache: %#v %v", pipeline, err)
	}
	jobs, err := st.ListGitLabHubJobs("corp", "42", 7)
	if err != nil || len(jobs) != 1 || jobs[0].Status != "failed" {
		t.Fatalf("jobs=%#v %v", jobs, err)
	}
	if pipeline, err := st.MutateGitLabHubPipeline("corp", "42", 7, "retry"); err != nil || pipeline.Status != "pending" {
		t.Fatalf("retry=%#v %v", pipeline, err)
	}
	tail, err := st.GetGitLabHubJobLogTail("corp", "42", 8, 2)
	if err != nil || tail.Tail != "second\nlast\n" || !tail.Truncated || tail.PipelineID != 7 {
		t.Fatalf("tail=%#v %v", tail, err)
	}
}

func TestGitLabHubTransportRejectsMismatchedIdentities(t *testing.T) {
	var mode atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"path_with_namespace":"org/project"}`))
		case strings.HasSuffix(r.URL.Path, "/jobs"):
			_, _ = w.Write([]byte(`[{"id":8,"pipeline":{"id":99},"status":"failed"}]`))
		case strings.HasSuffix(r.URL.Path, "/jobs/8"):
			_, _ = w.Write([]byte(`{"id":88,"pipeline":{"id":7}}`))
		default:
			project := "42"
			if mode.Load() == 0 {
				project = "99"
			}
			_, _ = w.Write([]byte(`{"id":7,"project_id":` + project + `,"sha":"abc","ref":"main","status":"running"}`))
		}
	}))
	defer fixture.Close()
	st, err := NewStore(config.Config{DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: fixture.URL, GitLabProviderID: "corp", GitLabPackageAllowedProjects: []string{"42"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetGitLabHubPipeline("corp", "42", 7); err == nil {
		t.Fatal("foreign pipeline accepted")
	}
	mode.Store(1)
	if _, err := st.ListGitLabHubJobs("corp", "42", 7); err == nil {
		t.Fatal("foreign job accepted")
	}
	if _, err := st.GetGitLabHubJobLogTail("corp", "42", 8, 2); err == nil {
		t.Fatal("wrong job id accepted")
	}
	if _, err := st.GetGitLabHubPipeline("unconfigured", "42", 7); err == nil {
		t.Fatal("unconfigured provider accepted")
	}
}
