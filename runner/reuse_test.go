package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDecideReuseResumesOnlyACompatibleIdleSession(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	work := t.TempDir()
	cases := []struct {
		name    string
		request ReuseRequest
		want    string
	}{
		{"same harness, model and directory", ReuseRequest{Harness: HarnessClaude, Model: "claude-haiku-4-5", Cwd: work}, ReuseWarm},
		{"no model named", ReuseRequest{Harness: HarnessClaude, Cwd: work}, ReuseWarm},
		{"another harness", ReuseRequest{Harness: HarnessCodex, Cwd: work}, ReuseCold},
		{"another model", ReuseRequest{Harness: HarnessClaude, Model: "claude-opus-4-1", Cwd: work}, ReuseCold},
		{"another directory", ReuseRequest{Harness: HarnessClaude, Cwd: t.TempDir()}, ReuseCold},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := reuseStore(t, Session{ID: id, Harness: HarnessClaude, Model: "claude-haiku-4-5", Cwd: work})
			tc.request.Alias, tc.request.Task = "ledger", "next"

			got, err := store.DecideReuse(context.Background(), Config{}, tc.request)
			if err != nil || got.Decision != tc.want {
				t.Fatalf("DecideReuse: got %q (%s), %v, want %q", got.Decision, got.Reason, err, tc.want)
			}
		})
	}
}

func TestDecideReuseGivesASessionToOneCaller(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	store := reuseStore(t, Session{ID: id, Harness: HarnessClaude})
	request := ReuseRequest{Alias: "ledger", Harness: HarnessClaude, Task: "next"}

	var got []string
	for range 2 {
		decided, err := store.DecideReuse(context.Background(), Config{}, request)
		if err != nil {
			t.Fatalf("DecideReuse: got %v, want nil", err)
		}
		got = append(got, decided.Decision)
	}
	if got[0] != ReuseWarm || got[1] != ReuseCold {
		t.Fatalf("decisions: got %v, want [warm cold]", got)
	}
}

func reuseStore(t *testing.T, sess Session) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	host, err := os.Hostname()
	if err != nil {
		t.Fatalf("Hostname: got %v, want nil", err)
	}
	sess.Host, sess.LastEntryAt = host, store.nowUnix()
	if err := store.UpsertSession(context.Background(), sess); err != nil {
		t.Fatalf("UpsertSession: got %v, want nil", err)
	}
	if err := store.SetAlias(context.Background(), "ledger", sess.ID); err != nil {
		t.Fatalf("SetAlias: got %v, want nil", err)
	}
	return store
}
