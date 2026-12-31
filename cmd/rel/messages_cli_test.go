package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLIMessageDeliveryClaudeAndAgyAndReply(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	projectDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "hook", "install", "claude"}, &out, &errOut); code != 0 {
		t.Fatalf("hook install claude exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	claudeSettings, err := os.ReadFile(filepath.Join(projectDir, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claudeSettings), "UserPromptSubmit") || !strings.Contains(string(claudeSettings), "PostToolUse") {
		t.Fatalf("claude hooks missing UserPromptSubmit/PostToolUse: %s", string(claudeSettings))
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "hook", "install", "agy"}, &out, &errOut); code != 0 {
		t.Fatalf("hook install agy exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	agyHooks, err := os.ReadFile(filepath.Join(projectDir, ".agents", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agyHooks), "PreInvocation") || !strings.Contains(string(agyHooks), "Stop") {
		t.Fatalf("agy hooks missing PreInvocation/Stop: %s", string(agyHooks))
	}

	ts := time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	claudeT := filepath.Join(t.TempDir(), "claude.jsonl")
	agyT := filepath.Join(t.TempDir(), "agy.jsonl")
	codexT := filepath.Join(t.TempDir(), "codex.jsonl")
	if err := os.WriteFile(claudeT, []byte(`{"type":"user","timestamp":"`+ts+`","message":{"content":"claude hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyT, []byte(`{"type":"user","created_at":"`+ts+`","content":"agy hi"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexT, []byte(`{"type":"user","timestamp":"`+ts+`","message":"codex hi"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"--db", dbPath, "sessions", "add", claudeT, "--harness", "claude", "--id", "c-1"},
		{"--db", dbPath, "sessions", "add", agyT, "--harness", "agy", "--id", "a-1"},
		{"--db", dbPath, "sessions", "add", codexT, "--harness", "codex", "--id", "x-1"},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v exit=%d out=%q err=%q", args, code, out.String(), errOut.String())
		}
	}

	t.Setenv("RELAJO_SESSION", "c-1")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "a-1", "ping from claude"}, &out, &errOut); code != 0 {
		t.Fatalf("send to agy exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	msgToAgyID := strings.TrimSpace(out.String())
	if !strings.HasPrefix(msgToAgyID, "msg-") {
		t.Fatalf("unexpected message id %q", msgToAgyID)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "x-1", "hello codex"}, &out, &errOut); code != 0 {
		t.Fatalf("send to codex exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "codex has no message delivery yet") {
		t.Fatalf("expected codex no-delivery notice on stderr, got %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "list", "--session", "a-1"}, &out, &errOut); code != 0 {
		t.Fatalf("list before delivery exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), msgToAgyID) || !strings.Contains(out.String(), "sender=c-1") || !strings.Contains(out.String(), "receiver=a-1") || !strings.Contains(out.String(), "status=undelivered") {
		t.Fatalf("unexpected list output before delivery: %s", out.String())
	}

	code, stdout, stderr := runWithStdin(t, `{"conversation_id":"a-1"}`, []string{"--db", dbPath, "hook", "run", "pre-invocation"})
	if code != 0 || !strings.Contains(stdout, "ping from claude") || !strings.Contains(stdout, "c-1") {
		t.Fatalf("agy pre-invocation delivery: code=%d out=%q err=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runWithStdin(t, `{"conversation_id":"a-1"}`, []string{"--db", dbPath, "hook", "run", "stop"})
	if code != 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("agy second hook should be empty: code=%d out=%q err=%q", code, stdout, stderr)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "list", "--session", "a-1"}, &out, &errOut); code != 0 {
		t.Fatalf("list after delivery exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "status=delivered") {
		t.Fatalf("expected status=delivered after hook: %s", out.String())
	}

	t.Setenv("RELAJO_SESSION", "a-1")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "c-1", "reply from agy"}, &out, &errOut); code != 0 {
		t.Fatalf("reply to claude exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	replyID := strings.TrimSpace(out.String())

	code, stdout, stderr = runWithStdin(t, `{"session_id":"c-1"}`, []string{"--db", dbPath, "hook", "run", "user-prompt-submit"})
	if code != 0 || !strings.Contains(stdout, "reply from agy") || !strings.Contains(stdout, "a-1") {
		t.Fatalf("claude user-prompt-submit delivery: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runWithStdin(t, `{"session_id":"c-1","tool_name":"Bash","tool_response":"ok"}`, []string{"--db", dbPath, "hook", "run", "post-tool-use"})
	if code != 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("claude post-tool-use after delivery should be empty: code=%d out=%q err=%q", code, stdout, stderr)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "list", "--session", "c-1"}, &out, &errOut); code != 0 {
		t.Fatalf("list claude reply exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), replyID) || !strings.Contains(out.String(), "sender=a-1") || !strings.Contains(out.String(), "status=delivered") {
		t.Fatalf("unexpected claude list output: %s", out.String())
	}

	t.Setenv("RELAJO_SESSION", "a-1")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "c-1", "post tool note"}, &out, &errOut); code != 0 {
		t.Fatalf("second send to claude exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	code, stdout, stderr = runWithStdin(t, `{"session_id":"c-1","tool_name":"Bash","tool_response":"ok"}`, []string{"--db", dbPath, "hook", "run", "post-tool-use"})
	if code != 0 || !strings.Contains(stdout, "post tool note") {
		t.Fatalf("claude post-tool-use delivery: code=%d out=%q err=%q", code, stdout, stderr)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("post-tool-use output is not valid json: %v (%s)", err, stdout)
	}
}

func TestCLIMessageWakeAndExpiredFreshStart(t *testing.T) {
	setCheapClaudeHome(t)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	binDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "claude.log")
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	t.Setenv("RELAJO_SESSION", "sender-s")

	stub := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + logPath + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}

	warmTS := time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	warmT := filepath.Join(t.TempDir(), "warm.jsonl")
	if err := os.WriteFile(warmT, []byte(`{"type":"user","timestamp":"`+warmTS+`","message":{"content":"warm prompt"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldDir := t.TempDir()
	oldTS := time.Now().Add(-75 * time.Minute).UTC().Format(time.RFC3339)
	oldT := filepath.Join(oldDir, "old.jsonl")
	if err := os.WriteFile(oldT, []byte(`{"type":"user","timestamp":"`+oldTS+`","message":{"content":"old prompt"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "sessions", "add", warmT, "--harness", "claude", "--id", "warm-s"}, &out, &errOut); code != 0 {
		t.Fatalf("add warm exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", oldT, "--harness", "claude", "--id", "old-s"}, &out, &errOut); code != 0 {
		t.Fatalf("add old exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "warm-s", "no wake msg"}, &out, &errOut); code != 0 {
		t.Fatalf("send without wake exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		data, _ := os.ReadFile(logPath)
		t.Fatalf("message without --wake must not launch claude, got %q", string(data))
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "warm-s", "--wake", "wake now"}, &out, &errOut); code != 0 {
		t.Fatalf("send with wake exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "--resume warm-s wake now") {
		t.Fatalf("expected resume call for warm session, got %q", string(data))
	}

	if err := os.Truncate(logPath, 0); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "message", "send", "old-s", "--wake", "continue here"}, &out, &errOut); code != 0 {
		t.Fatalf("send --wake expired exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	data, err = os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "--resume") {
		t.Fatalf("expired session must not be resumed, got %q", got)
	}
	for _, want := range []string{"old prompt", oldT, "continue here"} {
		if !strings.Contains(got, want) {
			t.Fatalf("fresh session invocation missing %q: %q", want, got)
		}
	}
}
