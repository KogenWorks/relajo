package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestVersionFlagMatchesSubcommand(t *testing.T) {
	cases := []struct {
		name  string
		extra []string
	}{
		{name: "text"},
		{name: "jsonl", extra: []string{"--jsonl"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var subOut, flagOut bytes.Buffer
			subArgs := append([]string{"version"}, tc.extra...)
			flagArgs := append([]string{"--version"}, tc.extra...)

			subCode := run(subArgs, &subOut, &subOut)
			if subCode != 0 {
				t.Fatalf("version exit = %d, want 0; out=%q", subCode, subOut.String())
			}
			flagCode := run(flagArgs, &flagOut, &flagOut)
			if flagCode != 0 {
				t.Fatalf("--version exit = %d, want 0; out=%q", flagCode, flagOut.String())
			}
			if flagOut.String() != subOut.String() {
				t.Fatalf("--version output = %q, want %q", flagOut.String(), subOut.String())
			}
		})
	}
}

func TestJobWaitExitCodes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 3); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}

	finishedJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob finished error = %v", err)
	}
	if _, err := store.ClaimJobForHost(ctx, finishedJob.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost finished error = %v", err)
	}
	if err := store.FinishJob(ctx, finishedJob.ID, 0, "ok-result"); err != nil {
		t.Fatalf("FinishJob error = %v", err)
	}

	failedJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"false"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob failed error = %v", err)
	}
	if _, err := store.ClaimJobForHost(ctx, failedJob.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost failed error = %v", err)
	}
	if err := store.FinishJob(ctx, failedJob.ID, 2, "boom"); err != nil {
		t.Fatalf("FinishJob failed error = %v", err)
	}

	runningJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"sleep", "60"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob running error = %v", err)
	}
	if _, err := store.ClaimJobForHost(ctx, runningJob.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost running error = %v", err)
	}

	cases := []struct {
		name     string
		args     []string
		wantZero bool
		wantText []string
	}{
		{
			name:     "finished job exits 0",
			args:     []string{"--db", dbPath, "job", "wait", finishedJob.ID, "--timeout", "1s"},
			wantZero: true,
			wantText: []string{finishedJob.ID, "status=finished", "ok-result"},
		},
		{
			name:     "failed job exits non-zero",
			args:     []string{"--db", dbPath, "job", "wait", failedJob.ID, "--timeout", "1s"},
			wantZero: false,
			wantText: []string{failedJob.ID, "status=failed", "exit_code=2", "boom"},
		},
		{
			name:     "running job timeout exits non-zero",
			args:     []string{"--db", dbPath, "job", "wait", runningJob.ID, "--timeout", "150ms"},
			wantZero: false,
			wantText: []string{"timed out after 150ms", runningJob.ID, "status=running"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run(tc.args, &out, &errOut)
			if tc.wantZero && code != 0 {
				t.Fatalf("exit = %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
			}
			if !tc.wantZero && code == 0 {
				t.Fatalf("exit = 0, want non-zero; out=%q err=%q", out.String(), errOut.String())
			}
			for _, want := range tc.wantText {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("output = %q, want substring %q", out.String(), want)
				}
			}
		})
	}
}

func TestJSONFlagsOutputValidJSON(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob error = %v", err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:        "sess-json-1",
		Namespace: runner.DefaultNamespace,
		Harness:   runner.HarnessClaude,
		Host:      "local",
	}); err != nil {
		t.Fatalf("UpsertSession error = %v", err)
	}

	t.Run("fleet --json", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"--db", dbPath, "fleet", "--json", "--local"}, &out, &errOut)
		if code != 0 {
			t.Fatalf("exit = %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
			t.Fatalf("invalid json %q: %v", out.String(), err)
		}
		for _, key := range []string{"hosts", "tiers", "nodes"} {
			if _, ok := payload[key]; !ok {
				t.Fatalf("missing key %q in %v", key, payload)
			}
		}
	})

	t.Run("sessions list --json", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"--db", dbPath, "sessions", "list", "--json"}, &out, &errOut)
		if code != 0 {
			t.Fatalf("exit = %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
			t.Fatalf("invalid json %q: %v", out.String(), err)
		}
		if len(rows) != 1 || rows[0]["id"] != "sess-json-1" {
			t.Fatalf("got rows %v, want single sess-json-1", rows)
		}
	})

	t.Run("job list --json", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := run([]string{"--db", dbPath, "job", "list", "--json"}, &out, &errOut)
		if code != 0 {
			t.Fatalf("exit = %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
		}
		var rows []map[string]any
		if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
			t.Fatalf("invalid json %q: %v", out.String(), err)
		}
		if len(rows) != 1 || rows[0]["id"] != job.ID {
			t.Fatalf("got rows %v, want single %s", rows, job.ID)
		}
	})
}
