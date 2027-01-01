package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

const (
	defaultReadByteBudget = 1500
)

func TestAllowedPreToolUseHookWritesNothing(t *testing.T) {
	cases := []struct {
		name  string
		role  string
		input string
	}{
		{"worker shell call", "worker", `{"session_id":"s1","tool_name":"Bash","tool_input":{"command":"ls"}}`},
		{"coordinator routine read", "coordinator", `{"tool_name":"Bash","tool_input":{"command":"ls -la"}}`},
		{"orchestrator other tool", "orchestrator", `{"tool_name":"Read","tool_input":{"file_path":"a"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RELAJO_ROLE", tc.role)
			dbPath := filepath.Join(t.TempDir(), "rel.db")

			code, stdout, stderr := runWithStdin(t, tc.input, []string{"--db", dbPath, "hook", "run", "pre-tool-use"})
			if code != 0 || len(stdout) != 0 {
				t.Errorf("budget: pre-tool-use got exit %d and stdout %q (stderr %q), want exit 0 and 0 bytes", code, stdout, stderr)
			}
		})
	}
}

func seedLongSessionsAndJobs(t *testing.T, dbPath string, count int) {
	t.Helper()
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	}()
	ctx := context.Background()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability: got %v, want nil", err)
	}
	long := strings.Repeat("long text ", 300)
	for i := range count {
		session := runner.Session{
			ID:          fmt.Sprintf("sess-%03d", i),
			Harness:     runner.HarnessClaude,
			Cwd:         "/work",
			FirstPrompt: long,
			Summary:     long,
		}
		if err := store.UpsertSession(ctx, session); err != nil {
			t.Fatalf("UpsertSession: got %v, want nil", err)
		}
		job, err := store.AddJob(ctx, runner.AddJobParams{
			Namespace:  runner.DefaultNamespace,
			Capability: "default",
			Command:    []string{"echo", long},
			Cwd:        "/work",
		})
		if err != nil {
			t.Fatalf("AddJob: got %v, want nil", err)
		}
		if _, err := store.DB.ExecContext(ctx, `UPDATE jobs SET status = ?, result = ? WHERE id = ?`, runner.JobStatusQueued, long, job.ID); err != nil {
			t.Fatalf("set job result: got %v, want nil", err)
		}
	}
}

func TestDefaultListsStayWithinByteBudgets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	seedLongSessionsAndJobs(t, dbPath, 100)
	cases := []struct {
		surface string
		args    []string
		shows   string
	}{
		{"sessions list", []string{"sessions", "list"}, "of 100 "},
		{"job list", []string{"job", "list"}, "of 100 "},
		{"fleet", []string{"fleet"}, "tiers:"},
	}
	for _, tc := range cases {
		t.Run(tc.surface, func(t *testing.T) {
			out, err := runBoundCLI(t, append([]string{"--db", dbPath}, tc.args...)...)
			if err != nil || !strings.Contains(out, tc.shows) {
				t.Fatalf("got error %v and output %q, want output containing %q", err, out, tc.shows)
			}
			if got := len(out); got > defaultReadByteBudget {
				t.Errorf("budget: %s got %d bytes, want at most %d", tc.surface, got, defaultReadByteBudget)
			}
		})
	}
}
