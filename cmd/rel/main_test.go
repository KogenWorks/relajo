package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

const subprocessHangGuard = time.Minute

func TestRun(t *testing.T) {
	var out bytes.Buffer
	if code := run(nil, &out, &out); code != 0 || !strings.Contains(out.String(), "rel") {
		t.Fatalf("run() = %d, output %q", code, out.String())
	}
	if code := run([]string{"unknown"}, &out, &out); code == 0 {
		t.Fatal("run(unknown) = 0, want failure")
	}
}

func TestVersionOutput(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"version"}, &out, &out); code != 0 {
		t.Fatalf("version exit = %d, out=%q", code, out.String())
	}
	want := "rel:0:0: note: version dev\n0 errors, 0 warnings, 1 notes\n"
	if out.String() != want {
		t.Fatalf("version output = %q, want %q", out.String(), want)
	}

	out.Reset()
	if code := run([]string{"version", "--jsonl"}, &out, &out); code != 0 {
		t.Fatalf("version --jsonl exit = %d, out=%q", code, out.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("version --jsonl lines = %d, want 2: %q", len(lines), out.String())
	}
	var finding map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &finding); err != nil {
		t.Fatalf("finding json error = %v", err)
	}
	if finding["path"] != "rel" || finding["level"] != "note" || finding["message"] != "version dev" {
		t.Fatalf("unexpected finding: %+v", finding)
	}
	var counts map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &counts); err != nil {
		t.Fatalf("counts json error = %v", err)
	}
	if counts["notes"] != float64(1) {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}

func TestCLISessionResumeAndStartRefusals(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, ".config", "relajo")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeCheapClaudeTier(t, home)

	transcript := filepath.Join(t.TempDir(), "claude.jsonl")
	ts := time.Now().UTC().Format(time.RFC3339)
	if err := os.WriteFile(transcript, []byte(`{"type":"assistant","timestamp":"`+ts+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	cases := []struct {
		harness string
		id      string
		want    string
	}{
		{"claude", "c-1", "RELAJO_ROLE=orchestrator claude --resume c-1 --disallowedTools Agent"},
		{"codex", "x-1", "RELAJO_ROLE=orchestrator codex resume x-1 -c features.multi_agent=false"},
		{"agy", "a-1", "RELAJO_ROLE=orchestrator agy --conversation a-1"},
	}
	for _, tc := range cases {
		t.Run(tc.harness, func(t *testing.T) {
			out.Reset()
			errOut.Reset()
			if code := run([]string{"--db", dbPath, "sessions", "add", transcript, "--harness", tc.harness, "--id", tc.id}, &out, &errOut); code != 0 {
				t.Fatalf("sessions add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
			}
			out.Reset()
			errOut.Reset()
			if code := run([]string{"--db", dbPath, "sessions", "resume", tc.id, "--print"}, &out, &errOut); code != 0 {
				t.Fatalf("sessions resume exit = %d, out=%q err=%q", code, out.String(), errOut.String())
			}
			if got := strings.TrimSpace(out.String()); got != tc.want {
				t.Fatalf("resume --print = %q, want %q", got, tc.want)
			}
		})
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "claude", "--print", "--", "hello"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions start claude safe exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	for _, want := range []string{
		"--tools Bash,Read,Edit,Write",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--system-prompt",
		"--disallowedTools Agent",
		"--permission-mode auto",
		"--effort low",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("unexpected claude safe start output: %q missing %q", out.String(), want)
		}
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "claude", "--model", "claude-haiku-4-5", "--print", "--", "hello"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions start claude haiku exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000") {
		t.Fatalf("claude haiku missing 100000 compact window: %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "codex", "--model", "m1", "--print", "--", "hello"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions start codex exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "--approve-for-me") || !strings.Contains(out.String(), "model_reasoning_effort=low") {
		t.Fatalf("unexpected codex start output: %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "agy", "--model", "m1", "--print", "--", "hello"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions start agy exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "--mode auto") || !strings.Contains(out.String(), "--effort low") {
		t.Fatalf("unexpected agy start output: %q", out.String())
	}

	for _, badEffort := range [][]string{
		{"--db", dbPath, "sessions", "start", "claude", "--effort", "xhigh", "--print", "--", "hi"},
		{"--db", dbPath, "sessions", "start", "codex", "--effort", "max", "--print", "--", "hi"},
		{"--db", dbPath, "sessions", "start", "agy", "--effort", "xhigh", "--print", "--", "hi"},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(badEffort, &out, &errOut); code == 0 {
			t.Fatalf("expected effort refusal for %v, got exit 0 out=%q", badEffort, out.String())
		}
	}

	oldTranscript := filepath.Join(t.TempDir(), "old.jsonl")
	oldTS := time.Now().Add(-65 * time.Minute).UTC().Format(time.RFC3339)
	if err := os.WriteFile(oldTranscript, []byte(`{"type":"assistant","timestamp":"`+oldTS+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", oldTranscript, "--harness", "claude", "--id", "expired-1"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add expired exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "resume", "expired-1", "--print"}, &out, &errOut); code == 0 {
		t.Fatalf("expected refusal resuming expired session, got exit 0 out=%q", out.String())
	}

	for _, bad := range [][]string{
		{"--db", dbPath, "sessions", "start", "claude", "--bypass", "--", "hi"},
		{"--db", dbPath, "sessions", "start", "codex", "--dangerously-bypass-approvals-and-sandbox", "--", "hi"},
		{"--db", dbPath, "sessions", "start", "agy", "--dangerously-skip-permissions", "--", "hi"},
		{"--db", dbPath, "sessions", "start", "claude", "--permission-mode", "bypassPermissions", "--", "hi"},
	} {
		out.Reset()
		errOut.Reset()
		if code := run(bad, &out, &errOut); code == 0 {
			t.Fatalf("expected refusal for %v, got exit 0 out=%q", bad, out.String())
		}
		if !strings.Contains(out.String(), "config.toml") {
			t.Fatalf("refusal for %v did not name config.toml: %q", bad, out.String())
		}
	}

	t.Setenv("RELAJO_ALLOW_BYPASS", "1")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "claude", "--print", "--", "hi"}, &out, &errOut); code == 0 {
		t.Fatalf("expected refusal with RELAJO_ALLOW_BYPASS, got exit 0 out=%q", out.String())
	}
	if !strings.Contains(out.String(), "config.toml") {
		t.Fatalf("RELAJO_ALLOW_BYPASS refusal did not name config.toml: %q", out.String())
	}
}

func TestCLIAutoListAndGaveUpEndedAndStop(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	nowTS := time.Now().UTC().Format(time.RFC3339)

	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "30")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexTranscript := filepath.Join(codexDir, "rollout-thread-abc.jsonl")
	if err := os.WriteFile(codexTranscript, []byte(fmt.Sprintf(`{"timestamp":"%s","type":"function_call_output","payload":{"exit_code":0,"output":"ok"}}`+"\n", nowTS)), 0o644); err != nil {
		t.Fatal(err)
	}
	codexScript := "#!/bin/sh\necho '{\"type\":\"thread.started\",\"thread_id\":\"thread-abc\"}'\n"
	if err := os.WriteFile(filepath.Join(binDir, "codex"), []byte(codexScript), 0o755); err != nil {
		t.Fatal(err)
	}

	agyDir := filepath.Join(home, ".gemini", "antigravity", "brain", "conv-xyz", ".system_generated", "logs")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agyTranscript := filepath.Join(agyDir, "conv-xyz.jsonl")
	if err := os.WriteFile(agyTranscript, []byte(fmt.Sprintf(`{"type":"assistant","status":"DONE","created_at":"%s"}`+"\n", nowTS)), 0o644); err != nil {
		t.Fatal(err)
	}
	agyScript := "#!/bin/sh\necho '{\"conversation_id\":\"conv-xyz\",\"status\":\"DONE\"}'\n"
	if err := os.WriteFile(filepath.Join(binDir, "agy"), []byte(agyScript), 0o755); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "sessions", "start", "codex", "--model", "m1", "--", "run codex"}, &out, &errOut); code != 0 {
		t.Fatalf("start codex exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "start", "agy", "--model", "m1", "--", "run agy"}, &out, &errOut); code != 0 {
		t.Fatalf("start agy exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	listed := out.String()
	for _, want := range []string{"thread-abc", "state=ended", "conv-xyz", "state=gave up", "last_action=", "time="} {
		if !strings.Contains(listed, want) {
			t.Fatalf("sessions list output missing %q:\n%s", want, listed)
		}
	}

	pidFile := filepath.Join(t.TempDir(), "worker.pid")
	sleepScript := fmt.Sprintf("#!/bin/sh\nsleep 60 & echo $! > %s\necho '{\"type\":\"thread.started\",\"thread_id\":\"thread-stop\"}'\nwait\n", pidFile)
	if err := os.WriteFile(filepath.Join(binDir, "codex"), []byte(sleepScript), 0o755); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() {
		var wOut, wErr bytes.Buffer
		done <- run([]string{"--db", dbPath, "sessions", "start", "codex", "--model", "m1", "--", "sleep"}, &wOut, &wErr)
	}()

	var childPID int
	deadline := time.Now().Add(subprocessHangGuard)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil && strings.TrimSpace(string(data)) != "" {
			_, _ = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &childPID)
			if childPID > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatal("worker child pid was not recorded")
	}

	sessionRecorded := false
	deadline = time.Now().Add(subprocessHangGuard)
	for time.Now().Before(deadline) {
		store, err := runner.OpenStore(dbPath)
		if err == nil {
			_, gerr := store.GetSession(context.Background(), "thread-stop")
			_ = store.Close()
			if gerr == nil {
				sessionRecorded = true
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}

	if !sessionRecorded {
		t.Fatal("worker session thread-stop was not recorded")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "stop", "thread-stop"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions stop exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	<-done
	if err := syscall.Kill(childPID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("worker child process %d still alive after sessions stop: err=%v", childPID, err)
	}
}
