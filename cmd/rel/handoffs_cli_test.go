package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLIHandoffContinuationAndOwnerInbox(t *testing.T) {
	setCheapClaudeHome(t)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "claude.log")
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	stub := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logPath + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	ts := time.Now().Add(-5 * time.Minute).UTC().Format(time.RFC3339)
	mkTranscript := func(name string) string {
		p := filepath.Join(t.TempDir(), name+".jsonl")
		if err := os.WriteFile(p, []byte(`{"type":"user","timestamp":"`+ts+`","message":{"content":"hi"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	var out, errOut bytes.Buffer
	for _, args := range [][]string{
		{"--db", dbPath, "sessions", "add", mkTranscript("a"), "--harness", "claude", "--id", "sess-a"},
		{"--db", dbPath, "sessions", "add", mkTranscript("b-old"), "--harness", "claude", "--id", "sess-b-old", "--superseded-by", "sess-b"},
		{"--db", dbPath, "sessions", "add", mkTranscript("b"), "--harness", "claude", "--id", "sess-b"},
		{"--db", dbPath, "sessions", "add", mkTranscript("c"), "--harness", "claude", "--id", "sess-c"},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v exit=%d out=%q err=%q", args, code, out.String(), errOut.String())
		}
	}

	samplePath := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(samplePath, []byte("artifact body"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RELAJO_SESSION", "sess-a")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "sess-b-old", "--attach", samplePath, "--then-notify", "sess-c", "Status: ready"}, &out, &errOut); code != 0 {
		t.Fatalf("message send exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	msgID := strings.TrimSpace(out.String())
	if !strings.HasPrefix(msgID, "msg-") {
		t.Fatalf("unexpected msg id %q", msgID)
	}
	var handoffID string
	for _, line := range strings.Split(strings.TrimSpace(errOut.String()), "\n") {
		if strings.HasPrefix(line, "handoff=") {
			handoffID = strings.TrimPrefix(line, "handoff=")
		}
	}
	if !strings.HasPrefix(handoffID, "handoff-") {
		t.Fatalf("missing handoff id on stderr: %q", errOut.String())
	}

	attachCopy := filepath.Join(filepath.Dir(dbPath), "attachments", msgID, "sample.txt")
	data, err := os.ReadFile(attachCopy)
	if err != nil {
		t.Fatalf("attachment missing at %s: %v", attachCopy, err)
	}
	if string(data) != "artifact body" {
		t.Fatalf("attachment content = %q, want %q", string(data), "artifact body")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "list", "--session", "sess-b"}, &out, &errOut); code != 0 {
		t.Fatalf("message list sess-b exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), msgID) || !strings.Contains(out.String(), "receiver=sess-b") {
		t.Fatalf("expected message routed to continuation sess-b, got %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "handoff", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("handoff list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), handoffID) || !strings.Contains(out.String(), "status=open") {
		t.Fatalf("unexpected handoff list: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "handoff", "done", handoffID, "--proof", "sha256:abc"}, &out, &errOut); code != 0 {
		t.Fatalf("handoff done exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "status=done") || !strings.Contains(out.String(), "notify=sess-c") || !strings.Contains(out.String(), "sha256:abc") {
		t.Fatalf("unexpected handoff done output: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "list", "--session", "sess-c", "--full"}, &out, &errOut); code != 0 {
		t.Fatalf("message list sess-c exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "sha256:abc") || !strings.Contains(out.String(), handoffID) {
		t.Fatalf("expected completion envelope for sess-c, got %s", out.String())
	}
	wakeLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected wake log for sess-c: %v", err)
	}
	if !strings.Contains(string(wakeLog), "--resume sess-c") || !strings.Contains(string(wakeLog), "sha256:abc") {
		t.Fatalf("unexpected wake log: %q", string(wakeLog))
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "sess-c", "--needs-owner", "approve production push"}, &out, &errOut); code != 0 {
		t.Fatalf("owner-gated send exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	ownerMsgID := strings.TrimSpace(out.String())

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "inbox", "--owner"}, &out, &errOut); code != 0 {
		t.Fatalf("inbox --owner exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), ownerMsgID) || !strings.Contains(out.String(), "status=awaiting_owner") || !strings.Contains(out.String(), "approve production push") {
		t.Fatalf("unexpected inbox --owner output: %s", out.String())
	}

	code, stdout, stderr := runWithStdin(t, `{"session_id":"sess-c"}`, []string{"--db", dbPath, "hook", "run", "user-prompt-submit"})
	if code != 0 || strings.Contains(stdout, "approve production push") {
		t.Fatalf("owner-gated message must not auto-deliver to hook: code=%d out=%q err=%q", code, stdout, stderr)
	}
}
