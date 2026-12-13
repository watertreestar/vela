package store

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

var (
	reCreateTable = regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?([a-z0-9_]+)`)
	reCreateIndex = regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\s+(?:if\s+not\s+exists\s+)?([a-z0-9_]+)`)
	reRawCreate   = regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?(?:table|index)\s+(?:if\s+not\s+exists\s+)?[a-z0-9_]+`)
	reUploadsDef  = regexp.MustCompile(`(?is)create\s+table\s+if\s+not\s+exists\s+uploads\s*\((.*?)\);`)
)

func extractDDLNames(sqlText string, pattern *regexp.Regexp) []string {
	matches := pattern.FindAllStringSubmatch(sqlText, -1)
	seen := make(map[string]struct{}, len(matches))
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		name := strings.ToLower(strings.TrimSpace(match[1]))
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func TestPostgresInitSQLMatchesMigrateParity(t *testing.T) {
	initPath := filepath.Join("..", "..", "..", "infra", "postgres", "001_init.sql")
	raw, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatalf("read %s: %v", initPath, err)
	}
	initSQL := string(raw)
	migrateSQL := postgresMigrationDDL()

	// Every CREATE TABLE / CREATE [UNIQUE] INDEX statement in 001_init.sql must be idempotent.
	for _, stmt := range reRawCreate.FindAllString(initSQL, -1) {
		if !strings.Contains(strings.ToLower(stmt), "if not exists") {
			t.Errorf("001_init.sql statement missing 'if not exists': %q", stmt)
		}
	}

	migrateTables := extractDDLNames(migrateSQL, reCreateTable)
	initTables := extractDDLNames(initSQL, reCreateTable)
	if len(migrateTables) != 17 {
		t.Fatalf("expected 17 tables in migrate(), got %d: %v", len(migrateTables), migrateTables)
	}
	if !reflect.DeepEqual(initTables, migrateTables) {
		t.Fatalf("table parity mismatch:\n  001_init.sql (%d): %v\n  migrate()    (%d): %v", len(initTables), initTables, len(migrateTables), migrateTables)
	}

	migrateIndexes := extractDDLNames(migrateSQL, reCreateIndex)
	initIndexes := extractDDLNames(initSQL, reCreateIndex)
	if len(migrateIndexes) != 27 {
		t.Fatalf("expected 27 indexes in migrate(), got %d: %v", len(migrateIndexes), migrateIndexes)
	}
	if !reflect.DeepEqual(initIndexes, migrateIndexes) {
		t.Fatalf("index parity mismatch:\n  001_init.sql (%d): %v\n  migrate()    (%d): %v", len(initIndexes), initIndexes, len(migrateIndexes), migrateIndexes)
	}

	uploadsMatch := reUploadsDef.FindStringSubmatch(initSQL)
	if len(uploadsMatch) < 2 {
		t.Fatal("001_init.sql is missing create table if not exists uploads definition")
	}
	uploadsBody := strings.ToLower(uploadsMatch[1])
	for _, col := range []string{"build_id", "attempt", "kind", "parent_upload_id", "runner_id"} {
		if !strings.Contains(uploadsBody, col) {
			t.Errorf("001_init.sql uploads table missing column %q", col)
		}
	}
}

func TestJSONStorePruneAuthSessionsBefore(t *testing.T) {
	st, err := NewJSONStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-24 * time.Hour)
	revokedOld := cutoff.Add(-1 * time.Hour)
	revokedRecent := cutoff.Add(1 * time.Hour)

	sessions := []domain.AuthSession{
		{
			ID:        "sess-active",
			Subject:   "alice",
			Role:      "admin",
			IssuedAt:  now.Add(-2 * time.Hour),
			ExpiresAt: now.Add(2 * time.Hour),
		},
		{
			ID:        "sess-expired-within-grace",
			Subject:   "bob",
			Role:      "operator",
			IssuedAt:  now.Add(-10 * time.Hour),
			ExpiresAt: cutoff.Add(30 * time.Minute),
		},
		{
			ID:        "sess-expired-old-1",
			Subject:   "carol",
			Role:      "viewer",
			IssuedAt:  cutoff.Add(-5 * time.Hour),
			ExpiresAt: cutoff.Add(-2 * time.Hour),
		},
		{
			ID:        "sess-expired-old-2",
			Subject:   "dave",
			Role:      "viewer",
			IssuedAt:  cutoff.Add(-6 * time.Hour),
			ExpiresAt: cutoff.Add(-3 * time.Hour),
		},
		{
			ID:        "sess-revoked-old",
			Subject:   "eve",
			Role:      "qa",
			IssuedAt:  cutoff.Add(-4 * time.Hour),
			ExpiresAt: now.Add(48 * time.Hour),
			RevokedAt: &revokedOld,
		},
		{
			ID:        "sess-revoked-within-grace",
			Subject:   "frank",
			Role:      "qa",
			IssuedAt:  cutoff.Add(-4 * time.Hour),
			ExpiresAt: now.Add(48 * time.Hour),
			RevokedAt: &revokedRecent,
		},
	}
	for _, s := range sessions {
		if err := st.SaveAuthSession(s); err != nil {
			t.Fatal(err)
		}
	}

	// First pass with limit=2 should prune only 2 of the 3 eligible sessions.
	pruned, err := st.PruneAuthSessionsBefore(cutoff, 2)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 2 {
		t.Fatalf("expected 2 pruned in first batch, got %d", pruned)
	}

	// Second pass with default limit (0 -> 500) should prune the remaining 1 eligible session.
	pruned, err = st.PruneAuthSessionsBefore(cutoff, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned in second batch, got %d", pruned)
	}

	// Third pass should be a no-op.
	pruned, err = st.PruneAuthSessionsBefore(cutoff, 100)
	if err != nil {
		t.Fatal(err)
	}
	if pruned != 0 {
		t.Fatalf("expected 0 pruned in third batch, got %d", pruned)
	}

	// Active and within-grace sessions must remain intact.
	for _, id := range []string{"sess-active", "sess-expired-within-grace", "sess-revoked-within-grace"} {
		if _, err := st.ReadAuthSession(id); err != nil {
			t.Errorf("expected session %q to be preserved, got error: %v", id, err)
		}
	}
	// Old expired and old revoked sessions must be gone.
	for _, id := range []string{"sess-expired-old-1", "sess-expired-old-2", "sess-revoked-old"} {
		if _, err := st.ReadAuthSession(id); err == nil {
			t.Errorf("expected session %q to be pruned", id)
		}
	}
}
