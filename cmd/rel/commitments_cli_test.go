package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestCommitmentCLIExtractListCloseAndRemind(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "rel.db")
	transcript := filepath.Join(tmp, "t.jsonl")
	lines := strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-30T10:00:00Z","message":{"content":"Please add CSV export for sessions."}}`,
		`{"type":"user","timestamp":"2026-12-30T10:01:00Z","message":{"content":"Never change existing JSON fields."}}`,
		`{"type":"user","timestamp":"2026-12-30T10:02:00Z","message":{"content":"Actually, cancel CSV export for sessions."}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(transcript, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "cli-commit-1",
		Harness:    runner.HarnessClaude,
		Transcript: transcript,
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	out, err := runSessionsCLI(t, "--db", dbPath, "commitment", "extract", "cli-commit-1")
	if err != nil {
		t.Fatalf("commitment extract error = %v, out=%s", err, out)
	}
	if !strings.Contains(out, "extracted=3") {
		t.Fatalf("extract output = %q, want extracted=3", out)
	}

	activeOut, err := runSessionsCLI(t, "--db", dbPath, "commitment", "list", "--session", "cli-commit-1")
	if err != nil {
		t.Fatalf("commitment list error = %v, out=%s", err, activeOut)
	}
	if strings.Contains(activeOut, "Please add CSV export for sessions.") {
		t.Fatalf("superseded ask appeared in active list: %q", activeOut)
	}
	if !strings.Contains(activeOut, "Never change existing JSON fields.") {
		t.Fatalf("active list missing constraint: %q", activeOut)
	}

	allOut, err := runSessionsCLI(t, "--db", dbPath, "commitment", "list", "--session", "cli-commit-1", "--all")
	if err != nil {
		t.Fatalf("commitment list --all error = %v, out=%s", err, allOut)
	}
	if !strings.Contains(allOut, "status=superseded") {
		t.Fatalf("list --all missing superseded status: %q", allOut)
	}

	store, err = runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	active, err := store.ListActiveCommitments(ctx, "cli-commit-1")
	_ = store.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(active) == 0 {
		t.Fatal("expected at least one active commitment")
	}
	targetID := active[0].ID

	failOut, err := runSessionsCLI(t, "--db", dbPath, "commitment", "close", targetID, "--status", "verified_done")
	if err == nil {
		t.Fatalf("expected error closing without proof, got out=%s", failOut)
	}
	if !strings.Contains(failOut, "proof") {
		t.Fatalf("expected proof error message, got %q", failOut)
	}

	okOut, err := runSessionsCLI(t, "--db", dbPath, "commitment", "close", targetID, "--status", "verified_done", "--proof-type", "commit", "--proof-ref", "deadbeef")
	if err != nil {
		t.Fatalf("commitment close with proof error = %v, out=%s", err, okOut)
	}
	if !strings.Contains(okOut, "status=verified_done") || !strings.Contains(okOut, "proof_type=commit") {
		t.Fatalf("close output = %q, want verified_done with commit proof", okOut)
	}

	remindOut, err := runSessionsCLI(t, "--db", dbPath, "commitment", "remind", "cli-commit-1")
	if err != nil {
		t.Fatalf("commitment remind error = %v, out=%s", err, remindOut)
	}
	if len(remindOut) > runner.MaxCommitmentReminderChars {
		t.Fatalf("remind len = %d, want <= %d", len(remindOut), runner.MaxCommitmentReminderChars)
	}
	if !strings.HasPrefix(remindOut, "<commitments_data>\n") || !strings.HasSuffix(remindOut, "</commitments_data>") {
		t.Fatalf("remind output not framed as data: %q", remindOut)
	}
}
