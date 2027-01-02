package runner

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openRecoveryStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	return store
}

func TestFencePreBootJobs(t *testing.T) {
	cases := []struct {
		name       string
		bootID     string
		idempotent bool
		want       string
	}{
		{name: "current boot keeps running", want: JobStatusRunning},
		{name: "previous boot fails", bootID: "previous", want: JobStatusFailed},
		{name: "previous boot idempotent is queued", bootID: "previous", idempotent: true, want: JobStatusQueued},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openRecoveryStore(t)
			if err := store.AddCapability(ctx, "worker", 1); err != nil {
				t.Fatalf("AddCapability: got %v, want nil", err)
			}
			added, err := store.AddJob(ctx, AddJobParams{Capability: "worker", Command: []string{"true"}, Idempotent: tc.idempotent})
			if err != nil {
				t.Fatalf("AddJob: got %v, want nil", err)
			}
			if _, err := store.ClaimNextJob(ctx, time.Hour); err != nil {
				t.Fatalf("ClaimNextJob: got %v, want nil", err)
			}
			if tc.bootID != "" {
				if _, err := store.DB.Exec(`UPDATE jobs SET boot_id = ?`, tc.bootID); err != nil {
					t.Fatalf("set boot id: got %v, want nil", err)
				}
			}
			if _, err := store.FencePreBootJobs(ctx); err != nil {
				t.Fatalf("FencePreBootJobs: got %v, want nil", err)
			}
			got, err := store.GetJob(ctx, added.ID)
			if err != nil {
				t.Fatalf("GetJob: got %v, want nil", err)
			}
			if got.Status != tc.want {
				t.Fatalf("status: got %q, want %q", got.Status, tc.want)
			}
		})
	}
}

func TestResetDeadSessions(t *testing.T) {
	now := time.Now().Unix()
	cases := []struct {
		name        string
		session     Session
		createdAt   int64
		wantState   string
		wantRuntime string
	}{
		{name: "predates boot", session: Session{State: StateWorking, RuntimeState: RuntimeBusy}, createdAt: 1, wantState: StateIdle, wantRuntime: RuntimeDead},
		{name: "process gone", session: Session{State: StateWorking, PID: sql.NullInt64{Int64: 1 << 30, Valid: true}}, createdAt: now, wantState: StateIdle, wantRuntime: RuntimeDead},
		{name: "exited", session: Session{RuntimeState: RuntimeStarting, ExitedAt: sql.NullInt64{Int64: now, Valid: true}}, createdAt: now, wantState: StateIdle, wantRuntime: RuntimeEnded},
		{name: "active since boot", session: Session{State: StateWorking, RuntimeState: RuntimeBusy}, createdAt: now, wantState: StateWorking, wantRuntime: RuntimeBusy},
		{name: "other host", session: Session{Host: "elsewhere", State: StateWorking, RuntimeState: RuntimeBusy}, createdAt: 1, wantState: StateWorking, wantRuntime: RuntimeBusy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openRecoveryStore(t)
			store.Now = func() time.Time { return time.Unix(tc.createdAt, 0) }
			tc.session.ID = "session"
			if err := store.UpsertSession(ctx, tc.session); err != nil {
				t.Fatalf("UpsertSession: got %v, want nil", err)
			}
			if _, err := store.ResetDeadSessions(ctx, "here"); err != nil {
				t.Fatalf("ResetDeadSessions: got %v, want nil", err)
			}
			got, err := store.GetSession(ctx, "session")
			if err != nil {
				t.Fatalf("GetSession: got %v, want nil", err)
			}
			if got.State != tc.wantState || got.RuntimeState != tc.wantRuntime {
				t.Fatalf("state: got %q/%q, want %q/%q", got.State, got.RuntimeState, tc.wantState, tc.wantRuntime)
			}
		})
	}
}
