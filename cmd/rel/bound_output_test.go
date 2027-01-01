package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func runBoundCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opts := &appOpts{
		out:    &stdout,
		errOut: &stderr,
	}
	root := command(opts)
	root.SetArgs(args)
	err := root.Execute()
	return stdout.String(), err
}

func TestBoundJobResultTruncationAndFullFlag(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        dir,
	})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	longResult := "START-" + strings.Repeat("a", 900) + "-END"
	if _, err := store.DB.ExecContext(ctx, `UPDATE jobs SET status = ?, exit_code = ?, result = ? WHERE id = ?`, runner.JobStatusFinished, 0, longResult, job.ID); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	shortJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        dir,
	})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if _, err := store.DB.ExecContext(ctx, `UPDATE jobs SET status = ?, exit_code = ?, result = ? WHERE id = ?`, runner.JobStatusFinished, 0, "short-ok", shortJob.ID); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	_ = store.Close()

	out, err := runBoundCLI(t, "--db", dbPath, "job", "list")
	if err != nil {
		t.Fatalf("job list error = %v, out=%s", err, out)
	}
	if strings.Contains(out, longResult) {
		t.Fatalf("job list returned full long result inline: %s", out)
	}
	if !strings.Contains(out, "result_truncated=true") || !strings.Contains(out, "short-ok") {
		t.Fatalf("got job list output %q, want truncated long result and intact short result", out)
	}
	expectedPath := runner.JobResultPath(dbPath, job.ID)
	data, err := os.ReadFile(expectedPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", expectedPath, err)
	}
	if string(data) != longResult {
		t.Fatalf("saved result length = %d, want %d", len(data), len(longResult))
	}

	fullOut, err := runBoundCLI(t, "--db", dbPath, "job", "list", "--full")
	if err != nil {
		t.Fatalf("job list --full error = %v, out=%s", err, fullOut)
	}
	if !strings.Contains(fullOut, longResult) || strings.Contains(fullOut, "result_truncated=true") {
		t.Fatalf("got job list --full output %q, want full inline result", fullOut)
	}

	waitOut, err := runBoundCLI(t, "--db", dbPath, "job", "wait", job.ID, "--timeout", "1s")
	if err != nil {
		t.Fatalf("job wait error = %v, out=%s", err, waitOut)
	}
	if strings.Contains(waitOut, longResult) || !strings.Contains(waitOut, "result_path="+expectedPath) {
		t.Fatalf("got job wait output %q, want truncated result with result_path=%s", waitOut, expectedPath)
	}

	waitFullOut, err := runBoundCLI(t, "--db", dbPath, "job", "wait", job.ID, "--timeout", "1s", "--full")
	if err != nil {
		t.Fatalf("job wait --full error = %v, out=%s", err, waitFullOut)
	}
	if !strings.Contains(waitFullOut, longResult) || strings.Contains(waitFullOut, "result_truncated=true") {
		t.Fatalf("got job wait --full output %q, want full inline result", waitFullOut)
	}
}

func TestBoundSessionsLimitValidation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "sessions list negative", args: []string{"--db", dbPath, "sessions", "list", "--limit", "-1"}},
		{name: "sessions find negative", args: []string{"--db", dbPath, "sessions", "find", "foo", "--limit", "-1"}},
		{name: "job list negative", args: []string{"--db", dbPath, "job", "list", "--limit", "-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runBoundCLI(t, tc.args...); err == nil {
				t.Fatalf("expected error for %v, got nil", tc.args)
			}
		})
	}
}
