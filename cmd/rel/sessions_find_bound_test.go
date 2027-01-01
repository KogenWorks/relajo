package main

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func runSessionsFindCLI(t *testing.T, args ...string) (string, error) {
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

func TestSessionsFindDefaultsToBoundedOutputAndSupportsLimitAndFull(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	longSummary := "needle summary " + strings.Repeat("s", 3200) + " TAIL-SUMMARY"
	longPrompt := "needle prompt " + strings.Repeat("p", 3200) + " TAIL-PROMPT"
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("find-sess-%02d", i)
		sess := runner.Session{
			ID:        id,
			Harness:   "claude",
			Namespace: runner.DefaultNamespace,
			Host:      "local",
			State:     "idle",
			StartedAt: int64(1700000000 + i),
		}
		switch {
		case i == 1:
			sess.Summary = "needle short summary"
		case i%2 == 0:
			sess.FirstPrompt = longPrompt
		default:
			sess.Summary = longSummary
		}
		if err := store.UpsertSession(ctx, sess); err != nil {
			_ = store.Close()
			t.Fatal(err)
		}
	}
	_ = store.Close()

	defaultOut, err := runSessionsFindCLI(t, "--db", dbPath, "sessions", "find", "needle")
	if err != nil {
		t.Fatalf("sessions find error = %v, out=%s", err, defaultOut)
	}
	defaultRows := strings.Count(defaultOut, ":0:0: note: ")
	if defaultRows != runner.DefaultListLimit {
		t.Fatalf("default rows got %d, want %d", defaultRows, runner.DefaultListLimit)
	}
	if !strings.Contains(defaultOut, "showing 20 of 25 sessions") {
		t.Fatalf("default output got %q, want truncation warning for 20 of 25 sessions", defaultOut)
	}
	if len(defaultOut) >= 16*1024 {
		t.Fatalf("default output bytes got %d, want < %d", len(defaultOut), 16*1024)
	}
	if strings.Contains(defaultOut, "TAIL-SUMMARY") || strings.Contains(defaultOut, "TAIL-PROMPT") {
		t.Fatalf("default output contained untruncated snippet tail")
	}
	if !strings.Contains(defaultOut, "summary_truncated=true") || !strings.Contains(defaultOut, "first_prompt_truncated=true") {
		t.Fatalf("default output missing truncation markers: %q", defaultOut)
	}

	limitOut, err := runSessionsFindCLI(t, "--db", dbPath, "sessions", "find", "needle", "--limit", "5")
	if err != nil {
		t.Fatalf("sessions find --limit 5 error = %v, out=%s", err, limitOut)
	}
	limitRows := strings.Count(limitOut, ":0:0: note: ")
	if limitRows != 5 {
		t.Fatalf("--limit 5 rows got %d, want 5", limitRows)
	}
	if !strings.Contains(limitOut, "showing 5 of 25 sessions") {
		t.Fatalf("--limit 5 output got %q, want truncation warning for 5 of 25 sessions", limitOut)
	}

	fullOut, err := runSessionsFindCLI(t, "--db", dbPath, "sessions", "find", "needle", "--full")
	if err != nil {
		t.Fatalf("sessions find --full error = %v, out=%s", err, fullOut)
	}
	fullRows := strings.Count(fullOut, ":0:0: note: ")
	if fullRows != 25 {
		t.Fatalf("--full rows got %d, want 25", fullRows)
	}
	if strings.Contains(fullOut, "truncated:0:0: warning:") {
		t.Fatalf("--full output unexpectedly warned about truncation: %q", fullOut)
	}
	if !strings.Contains(fullOut, "TAIL-SUMMARY") || !strings.Contains(fullOut, "TAIL-PROMPT") {
		t.Fatalf("--full output missing full snippet tails")
	}
	if !strings.Contains(fullOut, `summary="needle short summary"`) {
		t.Fatalf("--full output missing short summary")
	}
	if strings.Contains(fullOut, "summary_truncated=true") || strings.Contains(fullOut, "first_prompt_truncated=true") {
		t.Fatalf("--full output unexpectedly contained truncation markers")
	}
}

func TestSessionsFindShortSnippetNotTruncated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(context.Background(), runner.Session{
		ID:        "find-short-1",
		Harness:   "claude",
		Namespace: runner.DefaultNamespace,
		Host:      "local",
		State:     "idle",
		Summary:   "briefneedle result",
		StartedAt: 1700000001,
	}); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	_ = store.Close()

	out, err := runSessionsFindCLI(t, "--db", dbPath, "sessions", "find", "briefneedle")
	if err != nil {
		t.Fatalf("sessions find error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, `summary="briefneedle result"`) {
		t.Fatalf("got %q, want intact summary", out)
	}
	if strings.Contains(out, "summary_truncated=true") || strings.Contains(out, "truncated:0:0: warning:") {
		t.Fatalf("got unexpected truncation marker in %q", out)
	}
}
