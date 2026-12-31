package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupReviewFixture(t *testing.T) (string, string, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "relajo.db")
	workDir := t.TempDir()
	marker := "UNIQUE_TRANSCRIPT_MARKER_9F3A7C"
	transcript := filepath.Join(t.TempDir(), "worker.jsonl")
	ts := time.Now().UTC().Format(time.RFC3339)
	line := `{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"text","text":"` + marker + `"}]}}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "capability", "add", "build", "--max", "1"}, &out, &errOut); code != 0 {
		t.Fatalf("capability add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "add", "--capability", "build", "--cwd", workDir, "--", "echo", "ok"}, &out, &errOut); code != 0 {
		t.Fatalf("job add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	jobID := strings.TrimSpace(out.String())
	if jobID == "" {
		t.Fatal("job add returned empty job id")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", transcript, "--harness", "claude", "--id", "sess-worker-1", "--job", jobID}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", jobID, "SECRET_MESSAGE_BODY_88"}, &out, &errOut); code != 0 {
		t.Fatalf("message send exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "add", jobID, "handler returns 200 on valid request"}, &out, &errOut); code != 0 {
		t.Fatalf("commitment add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	diffPath := filepath.Join(workDir, "change.diff")
	if err := os.WriteFile(diffPath, []byte("+ return 200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "artifact", jobID, diffPath}, &out, &errOut); code != 0 {
		t.Fatalf("job artifact exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	return dbPath, jobID, transcript, marker
}

func TestCLIReviewPrintIsBlindAndIncludesPromisesAndArtifacts(t *testing.T) {
	dbPath, jobID, transcript, marker := setupReviewFixture(t)

	var out, errOut bytes.Buffer
	code := run([]string{"--db", dbPath, "review", "--job", jobID, "--harness", "codex", "--print"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("review --print exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	prompt := out.String()
	for _, want := range []string{
		"Try to prove this work wrong",
		"handler returns 200 on valid request",
		"change.diff",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt got %q, want substring %q", prompt, want)
		}
	}
	for _, forbidden := range []string{
		marker,
		dbPath,
		transcript,
		"SECRET_MESSAGE_BODY_88",
		"sess-worker-1",
		jobID,
	} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("prompt leaked %q in %q", forbidden, prompt)
		}
	}
}

func TestCLIReviewRefusesSameFamily(t *testing.T) {
	dbPath, jobID, transcript, _ := setupReviewFixture(t)

	var out, errOut bytes.Buffer
	code := run([]string{"--db", dbPath, "review", "--job", jobID, "--harness", "claude", "--print"}, &out, &errOut)
	if code == 0 {
		t.Fatalf("review with same family exit = 0, want refusal; out=%q", out.String())
	}
	if !strings.Contains(out.String(), "anthropic") || !strings.Contains(out.String(), "sess-worker-1") {
		t.Fatalf("refusal got %q, want both family and session named", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", transcript, "--harness", "codex", "--id", "sess-worker-2", "--job", jobID, "--family", "google"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add override exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"--db", dbPath, "review", "--job", jobID, "--harness", "agy", "--print"}, &out, &errOut)
	if code == 0 {
		t.Fatalf("review with explicit family conflict exit = 0, want refusal; out=%q", out.String())
	}
	if !strings.Contains(out.String(), "google") || !strings.Contains(out.String(), "sess-worker-2") {
		t.Fatalf("explicit family refusal got %q, want google and sess-worker-2", out.String())
	}
}

func TestCLIReviewRefusesMissingPrerequisites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "capability", "add", "build", "--max", "1"}, &out, &errOut); code != 0 {
		t.Fatalf("capability add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "add", "--capability", "build", "--", "echo", "ok"}, &out, &errOut); code != 0 {
		t.Fatalf("job add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	jobID := strings.TrimSpace(out.String())

	out.Reset()
	errOut.Reset()
	code := run([]string{"--db", dbPath, "review", "--job", jobID, "--harness", "codex"}, &out, &errOut)
	if code == 0 {
		t.Fatalf("review without prerequisites exit = 0, want refusal")
	}
	for _, want := range []string{"worker session", "artifact", "commitment"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("refusal got %q, want missing %q", out.String(), want)
		}
	}
}

func TestCLIReviewStartsReviewerInDirectoryWithOnlyArtifacts(t *testing.T) {
	dbPath, jobID, _, marker := setupReviewFixture(t)
	binDir := t.TempDir()
	captureDir := t.TempDir()
	entriesFile := filepath.Join(captureDir, "entries.txt")
	argsFile := filepath.Join(captureDir, "args.txt")
	envFile := filepath.Join(captureDir, "env.txt")

	shim := "#!/bin/sh\n" +
		"ls -A > " + entriesFile + "\n" +
		"printf '%s\\n' \"$@\" > " + argsFile + "\n" +
		"env > " + envFile + "\n"
	shimPath := filepath.Join(binDir, "codex")
	if err := os.WriteFile(shimPath, []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RELAJO_SESSION", "leak-session-id")
	t.Setenv("RELAJO_DB", dbPath)

	var out, errOut bytes.Buffer
	code := run([]string{"--db", dbPath, "review", "--job", jobID, "--harness", "codex", "--model", "m1"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("review exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	entriesData, err := os.ReadFile(entriesFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(entriesData)); got != "change.diff" {
		t.Fatalf("reviewer dir entries got %q, want %q", got, "change.diff")
	}

	argsData, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(argsData), marker) {
		t.Fatalf("reviewer args leaked transcript marker %q", marker)
	}
	if !strings.Contains(string(argsData), "handler returns 200 on valid request") {
		t.Fatalf("reviewer args missing promise text: %q", string(argsData))
	}

	envData, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	envText := string(envData)
	for _, forbidden := range []string{"RELAJO_SESSION=", "RELAJO_DB="} {
		if strings.Contains(envText, forbidden) {
			t.Fatalf("reviewer env leaked %q", forbidden)
		}
	}
}
