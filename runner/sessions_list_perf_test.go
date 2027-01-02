package runner

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func seedCatalogSessions(t *testing.T, store *Store, count int, baseUnix int64) {
	t.Helper()
	tx, err := store.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO sessions (
			id, namespace, harness, host, state, cwd, first_prompt,
			started_at, last_entry_at, last_activity_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		ts := baseUnix + int64(i)
		activity := ts
		if i%5 == 0 {
			activity = baseUnix + int64(count) + int64(i)
		}
		if _, err := stmt.Exec(
			fmt.Sprintf("sess-%05d", i),
			DefaultNamespace,
			HarnessClaude,
			"local",
			StateIdle,
			"/work",
			fmt.Sprintf("prompt %d", i),
			ts,
			ts,
			activity,
			ts,
			activity,
		); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := stmt.Close(); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func explainPlan(t *testing.T, store *Store, query string, args ...any) string {
	t.Helper()
	rows, err := store.DB.Query(`EXPLAIN QUERY PLAN `+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestSessionsListUsesIndexesAndPreservesOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	const totalSessions = 100
	baseUnix := int64(1700000000)
	seedCatalogSessions(t, store, totalSessions, baseUnix)

	if err := store.UpsertSession(ctx, Session{
		ID:             "tie-a",
		Harness:        HarnessClaude,
		Host:           "local",
		State:          StateIdle,
		StartedAt:      baseUnix + 50000,
		LastActivityAt: baseUnix + 50000,
		CreatedAt:      baseUnix + 100,
		UpdatedAt:      baseUnix + 50000,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, Session{
		ID:             "tie-b",
		Harness:        HarnessClaude,
		Host:           "local",
		State:          StateIdle,
		StartedAt:      baseUnix + 50000,
		LastActivityAt: baseUnix + 50000,
		CreatedAt:      baseUnix + 200,
		UpdatedAt:      baseUnix + 50000,
	}); err != nil {
		t.Fatal(err)
	}

	recentPlan := explainPlan(t, store, `
		SELECT `+sessionColumns+` FROM sessions
		ORDER BY MAX(last_activity_at, last_entry_at, started_at, created_at) DESC, created_at ASC, rowid ASC
		LIMIT ?`, DefaultListLimit)
	if !strings.Contains(recentPlan, "USING INDEX idx_sessions_last_seen") || strings.Contains(recentPlan, "TEMP B-TREE") {
		t.Fatalf("got recent plan %q, want idx_sessions_last_seen without temp b-tree", recentPlan)
	}

	listPlan := explainPlan(t, store, `
		SELECT `+sessionColumns+` FROM sessions
		ORDER BY created_at ASC, rowid ASC
		LIMIT ?`, DefaultListLimit+1)
	if !strings.Contains(listPlan, "USING INDEX idx_sessions_created_at") || strings.Contains(listPlan, "TEMP B-TREE") {
		t.Fatalf("got list plan %q, want idx_sessions_created_at without temp b-tree", listPlan)
	}

	all, err := store.ListSessions(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	wantRecent := slices.Clone(all)
	slices.SortStableFunc(wantRecent, func(a, b Session) int { return cmp.Compare(lastSeen(b), lastSeen(a)) })
	wantRecent = wantRecent[:DefaultListLimit]

	gotRecent, err := store.ListRecentSessions(ctx, DefaultListLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotRecent) != len(wantRecent) {
		t.Fatalf("got %d recent sessions, want %d", len(gotRecent), len(wantRecent))
	}
	for i := range wantRecent {
		if gotRecent[i].ID != wantRecent[i].ID {
			t.Fatalf("recent[%d].ID = %q, want %q", i, gotRecent[i].ID, wantRecent[i].ID)
		}
	}

	cfg := Config{}
	now := time.Unix(baseUnix+60000, 0)
	start := time.Now()
	gotBounded, gotTotal, err := store.ListSessionsFilteredBounded(ctx, SessionFilter{}, cfg, now, DefaultListLimit, false)
	listElapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if gotTotal != totalSessions+2 {
		t.Fatalf("got total %d, want %d", gotTotal, totalSessions+2)
	}
	if len(gotBounded) != DefaultListLimit {
		t.Fatalf("got %d bounded sessions, want %d", len(gotBounded), DefaultListLimit)
	}
	for i := range gotBounded {
		if gotBounded[i].ID != all[i].ID {
			t.Fatalf("bounded[%d].ID = %q, want %q", i, gotBounded[i].ID, all[i].ID)
		}
	}

	startRecent := time.Now()
	if _, err := store.ListRecentSessions(ctx, DefaultListLimit); err != nil {
		t.Fatal(err)
	}
	recentElapsed := time.Since(startRecent)

	t.Logf("%d sessions: ListSessionsFilteredBounded=%s ListRecentSessions=%s", totalSessions, listElapsed, recentElapsed)

	gotDerived, gotDerivedTotal, err := store.ListSessionsFilteredBounded(ctx, SessionFilter{RuntimeState: RuntimeIdle}, cfg, now, 5, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotDerived) != 5 {
		t.Fatalf("got %d derived sessions, want 5", len(gotDerived))
	}
	if gotDerivedTotal != totalSessions+2 {
		t.Fatalf("got derived total %d, want %d", gotDerivedTotal, totalSessions+2)
	}
}
