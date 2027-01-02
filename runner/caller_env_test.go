package runner

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCallerSessionFromEnv(t *testing.T) {
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	if err := store.EnsureCapability(ctx, DefaultLocalCapability); err != nil {
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, AddJobParams{Capability: DefaultLocalCapability, Command: []string{"true"}, ParentSessionID: "outer"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "no session"},
		{name: "claude", env: map[string]string{"CLAUDE_CODE_SESSION_ID": "claude"}, want: "claude"},
		{name: "codex", env: map[string]string{"CODEX_THREAD_ID": "codex"}, want: "codex"},
		{name: "antigravity inside claude", env: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": "agy", "CLAUDE_CODE_SESSION_ID": "claude"}, want: "agy"},
		{name: "chosen session", env: map[string]string{"RELAJO_SESSION": "chosen", "CODEX_THREAD_ID": "codex"}, want: "chosen"},
		{name: "worker", env: map[string]string{"RELAJO_SESSION": "outer", "RELAJO_JOB": job.ID, "CODEX_THREAD_ID": "worker"}, want: "worker"},
		{name: "job without harness", env: map[string]string{"RELAJO_SESSION": "outer", "RELAJO_JOB": job.ID}, want: "outer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CallerSessionFromEnv(ctx, store, func(key string) (string, bool) {
				value, ok := tc.env[key]
				return value, ok
			})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("CallerSessionFromEnv() = %q, expected %q", got, tc.want)
			}
		})
	}
}
