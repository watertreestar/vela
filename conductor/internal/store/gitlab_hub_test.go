package store

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

type hubTestStore interface {
	GitLabHubStore
	ReadNotification(string) (domain.Notification, error)
	ListNotifications(domain.NotificationFilter) ([]domain.Notification, error)
	ListNotificationDeliveries(domain.NotificationDeliveryFilter) ([]domain.NotificationDelivery, error)
}

type hubStoreFixture struct {
	store  hubTestStore
	reopen func() hubTestStore
}

func TestJSONGitLabHubLedger(t *testing.T) {
	runGitLabHubStoreTests(t, func(t *testing.T) hubStoreFixture {
		data, products := t.TempDir(), t.TempDir()
		open := func() hubTestStore {
			st, err := NewJSONStore(data, products)
			if err != nil {
				t.Fatal(err)
			}
			return st
		}
		return hubStoreFixture{store: open(), reopen: open}
	})
}

func runGitLabHubStoreTests(t *testing.T, newFixture func(*testing.T) hubStoreFixture) {
	t.Run("ProjectIdentityAndHistoricalRuns", func(t *testing.T) {
		fixture := newFixture(t)
		st := fixture.store
		project := hubTestProject()
		if err := st.SaveManagedGitLabProject(project, true); err != nil {
			t.Fatal(err)
		}
		duplicate := project
		duplicate.ID = "other"
		if err := st.SaveManagedGitLabProject(duplicate, true); err == nil {
			t.Fatal("duplicate provider/project must be rejected")
		}
		changed := project
		changed.ProjectID = 99
		if err := st.SaveManagedGitLabProject(changed, false); err == nil {
			t.Fatal("project identity must be immutable")
		}
		run := hubTestRun("running", time.Unix(100, 0).UTC())
		if _, err := st.UpsertPipelineRun(run, false); err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteManagedGitLabProject(project.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.reopen().ReadPipelineRun("corp", 42, 7); err != nil {
			t.Fatalf("deletion removed history: %v", err)
		}
	})
	t.Run("AtomicCreate", func(t *testing.T) {
		st := newFixture(t).store
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 12 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := st.SaveManagedGitLabProject(hubTestProject(), true); err == nil {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("create winners=%d", wins.Load())
		}
	})
	t.Run("OutOfOrderAndRetry", func(t *testing.T) {
		st := newFixture(t).store
		now := time.Unix(100, 0).UTC()
		run := hubTestRun("failed", now)
		run.Source = "vela_manual"
		run.TriggeredBy = "qa-user"
		if _, err := st.UpsertPipelineRun(run, false); err != nil {
			t.Fatal(err)
		}
		stale := hubTestRun("running", now.Add(-time.Second))
		if result, err := st.UpsertPipelineRun(stale, false); err != nil || result.Status != "failed" {
			t.Fatalf("stale state won: %#v %v", result, err)
		}
		stale.UpdatedAt = now
		if result, err := st.UpsertPipelineRun(stale, false); err != nil || result.Status != "failed" {
			t.Fatalf("equal-version regression: %#v %v", result, err)
		}
		retry := hubTestRun("pending", now.Add(time.Second))
		retry.Source = "api"
		result, err := st.UpsertPipelineRun(retry, true)
		if err != nil || result.Status != "pending" || result.Source != "vela_manual" || result.TriggeredBy != "qa-user" {
			t.Fatalf("retry lost source/actor: %#v %v", result, err)
		}
		result, err = st.UpsertPipelineRun(hubTestRun("success", now.Add(2*time.Second)), false)
		if err != nil || result.Status != "success" {
			t.Fatalf("new terminal observation failed: %#v %v", result, err)
		}
		foreign := hubTestRun("running", now)
		foreign.ProjectID = 99
		if _, err := st.UpsertPipelineRun(foreign, false); err != nil {
			t.Fatal(err)
		}
		items, err := st.ListPipelineRuns("")
		if err != nil || len(items) != 2 {
			t.Fatalf("provider/project pipeline identity collided: %#v %v", items, err)
		}
	})
	t.Run("ConcurrentDurableTerminalClaimAndRecovery", func(t *testing.T) {
		fixture := newFixture(t)
		st := fixture.store
		now := time.Unix(100, 0).UTC()
		run := hubTestRun("failed", now)
		if _, err := st.UpsertPipelineRun(run, false); err != nil {
			t.Fatal(err)
		}
		event := hubTestEvent(run)
		var wins atomic.Int32
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				claimed, err := st.ClaimGitLabHubTerminal(event)
				if err != nil {
					t.Error(err)
				}
				if claimed {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("terminal winners=%d", wins.Load())
		}
		st = fixture.reopen()
		pending, err := st.ListGitLabHubPendingNotifications()
		if err != nil || len(pending) != 1 {
			t.Fatalf("terminal recovery failed: %#v %v", pending, err)
		}
		wins.Store(0)
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, claimed, err := st.ClaimGitLabHubDispatch(event.ID)
				if err != nil {
					t.Error(err)
				}
				if claimed {
					wins.Add(1)
				}
			}()
		}
		wg.Wait()
		if wins.Load() != 1 {
			t.Fatalf("dispatch winners=%d", wins.Load())
		}
		st = fixture.reopen()
		if _, claimed, err := st.ClaimGitLabHubDispatch(event.ID); err != nil || claimed {
			t.Fatalf("restart repeated send: %v %v", claimed, err)
		}
		notices, err := st.ListNotifications(domain.NotificationFilter{})
		if err != nil || len(notices) != 1 {
			t.Fatalf("inbox duplicate: %#v %v", notices, err)
		}
		deliveries, err := st.ListNotificationDeliveries(domain.NotificationDeliveryFilter{})
		if err != nil || len(deliveries) != 1 {
			t.Fatalf("outbox duplicate: %#v %v", deliveries, err)
		}
		run, err = st.ReadPipelineRun("corp", 42, 7)
		if err != nil || run.NotifiedTerminalStatus != "failed" {
			t.Fatalf("terminal claim not durable: %#v %v", run, err)
		}
		wrong := event
		wrong.ID = "wrong"
		wrong.Status = "success"
		if claimed, err := st.ClaimGitLabHubTerminal(wrong); err != nil || claimed {
			t.Fatalf("outdated terminal event claimed: %v %v", claimed, err)
		}
	})
}

func hubTestProject() domain.ManagedGitLabProject {
	return domain.ManagedGitLabProject{ID: "managed", ProviderID: "corp", ProjectID: 42, ProjectPath: "org/project", Name: "Project", Stack: "go", Enabled: true}
}
func hubTestRun(status string, at time.Time) domain.PipelineRun {
	return domain.PipelineRun{ManagedProjectID: "managed", ProviderID: "corp", ProjectID: 42, PipelineID: 7, ProjectPath: "org/project", Ref: "main", CommitSHA: "abc", Status: status, CreatedAt: at, UpdatedAt: at, ObservedAt: at}
}
func hubTestEvent(run domain.PipelineRun) domain.GitLabHubNotification {
	return domain.GitLabHubNotification{ID: "terminal", ProviderID: run.ProviderID, ProjectID: run.ProjectID, PipelineID: run.PipelineID, Status: run.Status, Notification: domain.Notification{ID: "notice", Type: "gitlab.pipeline.failed", Severity: "error", Title: "Failed", Message: "Failed", CreatedAt: run.UpdatedAt}, Routes: []domain.NotificationRoute{{ID: "ops", Name: "Ops", Kind: "webhook"}}, Deliveries: []domain.NotificationDelivery{{ID: "delivery", NotificationID: "notice", RouteID: "ops", RouteName: "Ops", Kind: "webhook", Status: "queued", CreatedAt: run.UpdatedAt, UpdatedAt: run.UpdatedAt}}}
}
