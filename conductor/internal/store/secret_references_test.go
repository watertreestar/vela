package store

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

func TestJSONStoreCreateSecretReferenceIsAtomic(t *testing.T) {
	dataStore, err := NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	const workers = 24
	var created atomic.Int32
	var conflicts atomic.Int32
	var wait sync.WaitGroup
	start := make(chan struct{})
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			reference := testSecretReference("shared-id", fmt.Sprintf("secret:path/%d", index), now)
			if err := dataStore.CreateSecretReference(reference); err == nil {
				created.Add(1)
			} else if isAppErrorKind(err, apperr.KindConflict) {
				conflicts.Add(1)
			} else {
				t.Errorf("create returned unexpected error: %v", err)
			}
		}(index)
	}
	close(start)
	wait.Wait()
	if created.Load() != 1 || conflicts.Load() != workers-1 {
		t.Fatalf("created=%d conflicts=%d", created.Load(), conflicts.Load())
	}

	// The same guarantee applies to the independently unique secretRef field.
	created.Store(0)
	conflicts.Store(0)
	start = make(chan struct{})
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			<-start
			reference := testSecretReference(fmt.Sprintf("id-%d", index), "secret:shared/path", now)
			if err := dataStore.CreateSecretReference(reference); err == nil {
				created.Add(1)
			} else if isAppErrorKind(err, apperr.KindConflict) {
				conflicts.Add(1)
			} else {
				t.Errorf("create returned unexpected error: %v", err)
			}
		}(index)
	}
	close(start)
	wait.Wait()
	if created.Load() != 1 || conflicts.Load() != workers-1 {
		t.Fatalf("same-ref created=%d conflicts=%d", created.Load(), conflicts.Load())
	}
}

func TestJSONStoreVerificationCannotOverwriteEditOrRestoreDelete(t *testing.T) {
	dataStore, err := NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	reference := testSecretReference("editing", "secret:editing", now)
	if err := dataStore.CreateSecretReference(reference); err != nil {
		t.Fatal(err)
	}
	stale, err := dataStore.ReadSecretReference(reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	edited := stale
	edited.Owner = "new-owner"
	edited.Status = "disabled"
	edited.UpdatedAt = now.Add(time.Second)
	if err := dataStore.UpdateSecretReference(edited, stale.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	_, err = dataStore.UpdateSecretReferenceVerification(stale.ID, stale.UpdatedAt, SecretReferenceVerification{CheckedAt: now.Add(2 * time.Second), Succeeded: true})
	if !isAppErrorKind(err, apperr.KindConflict) {
		t.Fatalf("stale verification error = %v, want conflict", err)
	}
	current, err := dataStore.ReadSecretReference(reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Owner != "new-owner" || current.Status != "disabled" || current.LastCheckAt != nil {
		t.Fatalf("verification overwrote concurrent edit: %#v", current)
	}

	deleted := testSecretReference("deleted", "secret:deleted", now)
	if err := dataStore.CreateSecretReference(deleted); err != nil {
		t.Fatal(err)
	}
	if err := dataStore.DeleteSecretReference(deleted.ID, deleted.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	_, err = dataStore.UpdateSecretReferenceVerification(deleted.ID, deleted.UpdatedAt, SecretReferenceVerification{CheckedAt: now.Add(time.Second), Succeeded: true})
	if !isAppErrorKind(err, apperr.KindNotFound) {
		t.Fatalf("verification after delete error = %v, want not found", err)
	}
	if _, err := dataStore.ReadSecretReference(deleted.ID); !isAppErrorKind(err, apperr.KindNotFound) {
		t.Fatalf("deleted reference was restored: %v", err)
	}
}

func TestJSONStoreDeleteRejectsConcurrentEdit(t *testing.T) {
	dataStore, err := NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	reference := testSecretReference("delete-race", "secret:delete-race", now)
	if err := dataStore.CreateSecretReference(reference); err != nil {
		t.Fatal(err)
	}
	stale, err := dataStore.ReadSecretReference(reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	edited := stale
	edited.Owner = "new-owner"
	edited.UpdatedAt = now.Add(time.Second)
	if err := dataStore.UpdateSecretReference(edited, stale.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if err := dataStore.DeleteSecretReference(stale.ID, stale.UpdatedAt); !isAppErrorKind(err, apperr.KindConflict) {
		t.Fatalf("stale delete error = %v, want conflict", err)
	}
	current, err := dataStore.ReadSecretReference(reference.ID)
	if err != nil {
		t.Fatalf("concurrently edited reference was deleted: %v", err)
	}
	if current.Owner != "new-owner" {
		t.Fatalf("concurrent edit was lost: %#v", current)
	}
	if err := dataStore.DeleteSecretReference(current.ID, current.UpdatedAt); err != nil {
		t.Fatalf("current delete failed: %v", err)
	}
	if err := dataStore.DeleteSecretReference(current.ID, current.UpdatedAt); !isAppErrorKind(err, apperr.KindNotFound) {
		t.Fatalf("second delete error = %v, want not found", err)
	}
}

func TestPostgresUniqueViolationMapsToSecretReferenceConflict(t *testing.T) {
	err := mapSecretReferenceWriteError(&pgconn.PgError{Code: "23505", ConstraintName: "secret_references_secret_ref_key"})
	if !isAppErrorKind(err, apperr.KindConflict) {
		t.Fatalf("unique violation error = %v, want conflict", err)
	}
	original := errors.New("database unavailable")
	if err := mapSecretReferenceWriteError(original); !errors.Is(err, original) {
		t.Fatalf("non-unique error was replaced: %v", err)
	}
}

func TestSecretReferenceVersionCheckUsedByPostgresDelete(t *testing.T) {
	now := time.Now().UTC()
	if err := ensureSecretReferenceUnchanged(now, now, "changed concurrently"); err != nil {
		t.Fatalf("equal version rejected: %v", err)
	}
	err := ensureSecretReferenceUnchanged(now.Add(time.Second), now, "changed concurrently")
	if !isAppErrorKind(err, apperr.KindConflict) {
		t.Fatalf("stale version error = %v, want conflict", err)
	}
}

func testSecretReference(id string, ref string, timestamp time.Time) domain.SecretReference {
	return domain.SecretReference{ID: id, Name: id, SecretRef: ref, Status: "enabled", CreatedAt: timestamp, UpdatedAt: timestamp}
}

func isAppErrorKind(err error, kind apperr.Kind) bool {
	var appErr *apperr.AppError
	return errors.As(err, &appErr) && appErr.Kind == kind
}
