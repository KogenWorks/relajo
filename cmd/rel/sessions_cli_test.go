package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func runSessionsCLI(t *testing.T, args ...string) (string, error) {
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

func TestSessionsCLIScanFindListRetryAndShow(t *testing.T) {
	setCheapClaudeHome(t)
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "rel.db")
	home := filepath.Join(tmp, "home")
	claudeDir := filepath.Join(home, ".claude", "projects", "repo")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(claudeDir, "cli-sess-1.jsonl")
	lines := strings.Join([]string{
		`{"type":"user","timestamp":"2026-01-01T00:00:00Z","message":{"content":"Fix auth.ts and foo-bar:baz"}}`,
		`{"type":"user","timestamp":"2026-01-01T00:00:05Z","message":{"content":"Run tests now"}}`,
		`{"type":"assistant","timestamp":"2026-01-01T00:00:10Z","message":{"content":[{"type":"text","text":"Fixed auth.ts"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(transcript, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := runSessionsCLI(t, "--db", dbPath, "sessions", "scan", "--home", home)
	if err != nil {
		t.Fatalf("sessions scan error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "indexed=1") {
		t.Fatalf("sessions scan output = %q, want indexed=1", out)
	}

	out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "summarize", "cli-sess-1")
	if err != nil {
		t.Fatalf("sessions summarize error = %v, out=%s", err, out)
	}

	for _, q := range []string{"auth.ts", "foo-bar:baz"} {
		out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "find", q)
		if err != nil {
			t.Fatalf("sessions find %q error = %v, out=%s", q, err, out)
		}
		if !strings.Contains(out, "cli-sess-1") {
			t.Fatalf("sessions find %q output = %q, want cli-sess-1", q, out)
		}
	}

	out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "list", "--harness", "claude")
	if err != nil {
		t.Fatalf("sessions list error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "cli-sess-1") {
		t.Fatalf("sessions list output = %q, want cli-sess-1", out)
	}

	out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "show", "cli-sess-1")
	if err != nil {
		t.Fatalf("sessions show error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "cache_state") || !strings.Contains(out, "live_runtime_state") {
		t.Fatalf("sessions show output missing derived states: %s", out)
	}

	out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "retry", "cli-sess-1", "--print", "--message", "follow up")
	if err != nil {
		t.Fatalf("sessions retry error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "mode=fresh-with-summary") {
		t.Fatalf("sessions retry output = %q, want mode=fresh-with-summary for old session", out)
	}

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:             "cli-sess-1",
		Harness:        runner.HarnessClaude,
		CacheMode:      runner.CacheModeExplicit,
		RuntimeState:   runner.RuntimeIdle,
		LastTurnStopAt: time.Now().Unix(),
		ContextTokens:  1000,
	}); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	_ = store.Close()

	out, err = runSessionsCLI(t, "--db", dbPath, "sessions", "retry", "cli-sess-1", "--print", "--message", "follow up")
	if err != nil {
		t.Fatalf("sessions retry warm error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "mode=resume") {
		t.Fatalf("sessions retry warm output = %q, want mode=resume", out)
	}
}
