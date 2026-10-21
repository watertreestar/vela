package artifact

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestGitLabResilienceRetriesIdempotentRequests(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		call := calls.Add(1)
		status := http.StatusBadGateway
		if call == 3 {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	resilience := newGitLabResilience(transport, gitLabResilienceConfig{
		MaxConcurrent: 2, MaxAttempts: 3, FailureThreshold: 5, RetryBackoff: time.Nanosecond,
	})
	client := &http.Client{Transport: resilience}
	response, err := client.Get("https://gitlab.example.test/api/v4/projects")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || calls.Load() != 3 {
		t.Fatalf("status=%d calls=%d", response.StatusCode, calls.Load())
	}
	snapshot := resilience.snapshot(time.Now())
	if snapshot.RequestsTotal != 1 || snapshot.RetriesTotal != 2 || snapshot.FailuresTotal != 0 {
		t.Fatalf("unexpected metrics: %#v", snapshot)
	}
}

func TestGitLabResilienceDoesNotReplayPostRequests(t *testing.T) {
	var calls atomic.Int32
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	resilience := newGitLabResilience(transport, gitLabResilienceConfig{
		MaxConcurrent: 2, MaxAttempts: 3, FailureThreshold: 5, RetryBackoff: time.Nanosecond,
	})
	client := &http.Client{Transport: resilience}
	response, err := client.Post("https://gitlab.example.test/api/v4/projects/42/pipeline", "application/json", strings.NewReader(`{"ref":"main"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if calls.Load() != 1 {
		t.Fatalf("POST was replayed: calls=%d", calls.Load())
	}
	snapshot := resilience.snapshot(time.Now())
	if snapshot.RetriesTotal != 0 || snapshot.FailuresTotal != 1 {
		t.Fatalf("unexpected POST metrics: %#v", snapshot)
	}
}

func TestGitLabResilienceCircuitOpensAndRecoversWithProbe(t *testing.T) {
	var calls atomic.Int32
	failing := atomic.Bool{}
	failing.Store(true)
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		status := http.StatusOK
		if failing.Load() {
			status = http.StatusServiceUnavailable
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	resilience := newGitLabResilience(transport, gitLabResilienceConfig{
		MaxConcurrent: 2, MaxAttempts: 1, FailureThreshold: 2, OpenDuration: 10 * time.Millisecond,
	})
	client := &http.Client{Transport: resilience}
	for range 2 {
		response, err := client.Get("https://gitlab.example.test/api/v4/projects")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}
	if _, err := client.Get("https://gitlab.example.test/api/v4/projects"); !errors.Is(err, errGitLabCircuitOpen) {
		t.Fatalf("expected open circuit error, got %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("open circuit reached transport: calls=%d", calls.Load())
	}
	time.Sleep(15 * time.Millisecond)
	failing.Store(false)
	response, err := client.Get("https://gitlab.example.test/api/v4/projects")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if snapshot := resilience.snapshot(time.Now()); snapshot.CircuitState != "closed" || snapshot.RejectedTotal != 1 {
		t.Fatalf("unexpected recovered circuit: %#v", snapshot)
	}
}

func TestGitLabResilienceLimitsConcurrentRequests(t *testing.T) {
	var active atomic.Int32
	var maximum atomic.Int32
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		current := active.Add(1)
		for {
			observed := maximum.Load()
			if current <= observed || maximum.CompareAndSwap(observed, current) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	client := &http.Client{Transport: newGitLabResilience(transport, gitLabResilienceConfig{MaxConcurrent: 2, MaxAttempts: 1})}
	var group sync.WaitGroup
	for range 6 {
		group.Add(1)
		go func() {
			defer group.Done()
			response, err := client.Get("https://gitlab.example.test/api/v4/projects")
			if err == nil {
				response.Body.Close()
			}
		}()
	}
	group.Wait()
	if maximum.Load() > 2 {
		t.Fatalf("maximum concurrency = %d", maximum.Load())
	}
}

func TestGitLabCatalogCacheAvoidsDuplicateProviderRequests(t *testing.T) {
	var calls atomic.Int32
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Next-Page", "2")
		_, _ = w.Write([]byte(`[{"id":42,"name":"Workloads","path":"workloads","path_with_namespace":"platform/workloads"}]`))
	}))
	defer gitlab.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: gitlab.URL,
		GitLabProviderID: "corp", GitLabCatalogCacheTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		page, err := store.ListGitLabProjects("corp", "", 1, 20)
		if err != nil || len(page.Items) != 1 || page.NextPage != 2 {
			t.Fatalf("unexpected catalog page: %#v err=%v", page, err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("provider calls=%d", calls.Load())
	}
	readiness := store.decorateGitLabReadiness(store.checkGitLabProviderReadiness(t.Context(), time.Now()), time.Now())
	if readiness.CatalogCacheHits != 1 || readiness.CatalogCacheMisses != 1 {
		t.Fatalf("unexpected cache metrics: %#v", readiness)
	}
}

func TestGitLabCatalogCacheHasBoundedCardinality(t *testing.T) {
	cache := newGitLabCatalogCache(time.Minute)
	now := time.Now()
	for index := range 300 {
		cache.set(strconv.Itoa(index), []byte(`[]`), http.Header{}, now.Add(time.Duration(index)*time.Millisecond))
	}
	cache.mu.Lock()
	size := len(cache.entries)
	cache.mu.Unlock()
	if size != cache.maxSize {
		t.Fatalf("cache size=%d max=%d", size, cache.maxSize)
	}
}

func TestGitLabAutomationInvalidatesCatalogCache(t *testing.T) {
	var projectListCalls atomic.Int32
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects":
			projectListCalls.Add(1)
			_, _ = w.Write([]byte(`[{"id":42,"name":"Workloads","path":"workloads","path_with_namespace":"platform/workloads"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/projects/42":
			_, _ = w.Write([]byte(`{"id":42,"name":"Workloads","path":"workloads","path_with_namespace":"platform/workloads"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v4/projects/42/pipeline":
			_, _ = w.Write([]byte(`{"id":700,"project_id":42,"sha":"abc","ref":"main","status":"created"}`))
		default:
			t.Fatalf("unexpected GitLab request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer gitlab.Close()
	store, err := NewStore(config.Config{
		DataDir: t.TempDir(), ArtifactStore: "local", GitLabPackageBaseURL: gitlab.URL,
		GitLabProviderID: "corp", GitLabCatalogCacheTTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := store.ListGitLabProjects("corp", "", 1, 20); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.TriggerGitLabPipeline("corp", "42", "main", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListGitLabProjects("corp", "", 1, 20); err != nil {
		t.Fatal(err)
	}
	if projectListCalls.Load() != 2 {
		t.Fatalf("catalog cache was not invalidated: calls=%d", projectListCalls.Load())
	}
}
