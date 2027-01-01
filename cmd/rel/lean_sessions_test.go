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

func runWithStdin(t *testing.T, stdin string, args []string) (int, string, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	writeErr := make(chan error, 1)
	go func() {
		_, werr := w.WriteString(stdin)
		_ = w.Close()
		writeErr <- werr
	}()
	origStdin := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = origStdin
		_ = r.Close()
	}()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	if werr := <-writeErr; werr != nil {
		t.Fatal(werr)
	}
	return code, out.String(), errOut.String()
}

func TestCLIHookInstallAndPreToolUse(t *testing.T) {
	projectDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	claudeDir := filepath.Join(projectDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(claudeDir, "settings.local.json")
	if err := os.WriteFile(settingsPath, []byte(`{"existing":true}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"hook", "install", "claude"}, &out, &errOut); code != 0 {
		t.Fatalf("hook install claude exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"existing": true`) || !strings.Contains(string(data), "hook run pre-tool-use") {
		t.Fatalf("unexpected settings.local.json: %s", string(data))
	}

	t.Setenv("RELAJO_ROLE", "coordinator")
	code, stdout, stderr := runWithStdin(t, `{"tool_name":"Bash","tool_input":{"command":"make deploy"}}`, []string{"hook", "run", "pre-tool-use"})
	if code != 0 || !strings.Contains(stdout, `"deny"`) {
		t.Fatalf("coordinator without tag: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runWithStdin(t, `{"tool_name":"Bash","tool_input":{"command":"ls # direct"}}`, []string{"hook", "run", "pre-tool-use"})
	if code != 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("coordinator with tag: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runWithStdin(t, `{"tool_name":"Bash","tool_input":{"command":"claude -p hi # direct"}}`, []string{"hook", "run", "pre-tool-use"})
	if code != 0 || !strings.Contains(stdout, `"deny"`) || !strings.Contains(stdout, "relajo_spawn") {
		t.Fatalf("coordinator claude -p: code=%d out=%q err=%q", code, stdout, stderr)
	}

	t.Setenv("RELAJO_ROLE", "worker")
	code, stdout, stderr = runWithStdin(t, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`, []string{"hook", "run", "pre-tool-use"})
	if code != 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("worker normal command: code=%d out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runWithStdin(t, `{"tool_name":"Bash","tool_input":{"command":"claude -p hi"}}`, []string{"hook", "run", "pre-tool-use"})
	if code != 0 || !strings.Contains(stdout, `"deny"`) || !strings.Contains(stdout, "relajo_spawn") {
		t.Fatalf("worker claude -p: code=%d out=%q err=%q", code, stdout, stderr)
	}
}

func TestCLIPostToolUseSpool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	smallPayload, _ := json.Marshal(map[string]any{
		"tool_name":     "Bash",
		"tool_response": strings.Repeat("a", 100_000),
	})
	code, stdout, stderr := runWithStdin(t, string(smallPayload), []string{"hook", "run", "post-tool-use"})
	if code != 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("small post-tool-use: code=%d out=%q err=%q", code, stdout, stderr)
	}

	largeText := strings.Repeat("b", 2_000_000)
	largePayload, _ := json.Marshal(map[string]any{
		"tool_name":     "Bash",
		"tool_response": largeText,
	})
	code, stdout, stderr = runWithStdin(t, string(largePayload), []string{"hook", "run", "post-tool-use"})
	if code != 0 {
		t.Fatalf("large post-tool-use: code=%d out=%q err=%q", code, stdout, stderr)
	}
	spoolDir := filepath.Join(home, ".local", "share", "relajo", "spool")
	entries, err := os.ReadDir(spoolDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("spool entries = %d, want 1", len(entries))
	}
	spoolPath := filepath.Join(spoolDir, entries[0].Name())
	saved, err := os.ReadFile(spoolPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != largeText {
		t.Fatalf("spooled file len=%d, want %d", len(saved), len(largeText))
	}
	if !strings.Contains(stdout, spoolPath) {
		t.Fatalf("post-tool-use reply missing path %q: %q", spoolPath, stdout)
	}
}

func TestCLIPromisesAndChecks(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	cwd := t.TempDir()
	var out, errOut bytes.Buffer

	if code := run([]string{"--db", dbPath, "capability", "add", "dev", "--max", "1"}, &out, &errOut); code != 0 {
		t.Fatalf("capability add exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "add", "--capability", "dev", "--session", "s-fail", "--cwd", cwd, "--check", "exit 1", "--", "true"}, &out, &errOut); code != 0 {
		t.Fatalf("job add fail exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	failJobID := strings.TrimSpace(out.String())

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "add", "--capability", "dev", "--session", "s-pass", "--cwd", cwd, "--check", "true", "--", "true"}, &out, &errOut); code != 0 {
		t.Fatalf("job add pass exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	passJobID := strings.TrimSpace(out.String())

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("job list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), failJobID+":") || strings.Contains(out.String(), "check=") {
		t.Fatalf("got %s, want the job listed without a default check field before the stop hook", out.String())
	}

	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	ts := time.Now().UTC().Format(time.RFC3339)
	if err := os.WriteFile(transcript, []byte(`{"type":"assistant","timestamp":"`+ts+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", transcript, "--harness", "claude", "--id", "s-fail", "--job", failJobID}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	t.Setenv("RELAJO_ROLE", "worker")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "add", failJobID, "should be refused"}, &out, &errOut); code == 0 {
		t.Fatalf("commitment add inside worker succeeded, want refusal: %q", out.String())
	}

	t.Setenv("RELAJO_ROLE", "")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "add", failJobID, "Keep CLI flags unchanged"}, &out, &errOut); code != 0 {
		t.Fatalf("commitment add 1 exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "add", failJobID, "Include unit tests"}, &out, &errOut); code != 0 {
		t.Fatalf("commitment add 2 exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "add", failJobID, "Already closed promise"}, &out, &errOut); code != 0 {
		t.Fatalf("commitment add 3 exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	doneID := strings.TrimSpace(out.String())
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "commitment", "done", doneID}, &out, &errOut); code != 0 {
		t.Fatalf("commitment done exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	code, stdout, stderr := runWithStdin(t, `{"session_id":"s-fail"}`, []string{"--db", dbPath, "hook", "run", "pre-compact"})
	if code != 0 {
		t.Fatalf("pre-compact exit=%d out=%q err=%q", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "Keep CLI flags unchanged") || !strings.Contains(stdout, "Include unit tests") {
		t.Fatalf("pre-compact missing open promises: %q", stdout)
	}
	if strings.Contains(stdout, "Already closed promise") {
		t.Fatalf("pre-compact included done promise: %q", stdout)
	}

	failStopPayload, _ := json.Marshal(map[string]any{"session_id": "s-fail", "cwd": cwd})
	if code, stdout, stderr := runWithStdin(t, string(failStopPayload), []string{"--db", dbPath, "hook", "run", "stop"}); code != 0 {
		t.Fatalf("stop fail exit=%d out=%q err=%q", code, stdout, stderr)
	}
	passStopPayload, _ := json.Marshal(map[string]any{"session_id": "s-pass", "cwd": cwd})
	if code, stdout, stderr := runWithStdin(t, string(passStopPayload), []string{"--db", dbPath, "hook", "run", "stop"}); code != 0 {
		t.Fatalf("stop pass exit=%d out=%q err=%q", code, stdout, stderr)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("job list after stop exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	listed := out.String()
	for _, line := range strings.Split(listed, "\n") {
		if strings.HasPrefix(line, failJobID+":") && !strings.Contains(line, "check=fail") {
			t.Fatalf("fail job line = %q, want check=fail", line)
		}
		if strings.HasPrefix(line, passJobID+":") && !strings.Contains(line, "check=pass") {
			t.Fatalf("pass job line = %q, want check=pass", line)
		}
	}
}

func TestCLISessionBaseAndFork(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	binDir := t.TempDir()
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	claudeStub := "#!/bin/sh\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(claudeStub), 0o755); err != nil {
		t.Fatal(err)
	}

	ts := time.Now().UTC().Format(time.RFC3339)
	noReadTranscript := filepath.Join(t.TempDir(), "noread.jsonl")
	if err := os.WriteFile(noReadTranscript, []byte(`{"type":"assistant","timestamp":"`+ts+`"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readTranscript := filepath.Join(t.TempDir(), "read.jsonl")
	readLines := strings.Join([]string{
		`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"r1","name":"Read","input":{"file_path":"README.md"}}]}}`,
		`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"r1","content":"hello"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(readTranscript, []byte(readLines), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "sessions", "add", noReadTranscript, "--harness", "claude", "--id", "no-read"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add no-read exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "base", "no-read"}, &out, &errOut); code == 0 {
		t.Fatalf("sessions base on no-read succeeded, want refusal: %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", readTranscript, "--harness", "claude", "--id", "base-c"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add base-c exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "fork", "base-c", "--print"}, &out, &errOut); code == 0 {
		t.Fatalf("sessions fork before base succeeded, want refusal: %q", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "base", "base-c"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions base base-c exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "fork", "base-c", "--print"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions fork --print exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "claude --resume base-c --fork-session --session-id ") {
		t.Fatalf("fork --print output = %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "fork", "base-c"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions fork base-c exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "forked_from=base-c") {
		t.Fatalf("sessions list missing forked_from=base-c:\n%s", out.String())
	}

	agyReadTranscript := filepath.Join(t.TempDir(), "agy.jsonl")
	if err := os.WriteFile(agyReadTranscript, []byte(`{"type":"tool","status":"completed","created_at":"`+ts+`","tool_calls":[{"name":"view_file","arguments":{"path":"a.go"}}]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "add", agyReadTranscript, "--harness", "agy", "--id", "base-a"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions add base-a exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "base", "base-a"}, &out, &errOut); code != 0 {
		t.Fatalf("sessions base base-a exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "fork", "base-a", "--print"}, &out, &errOut); code == 0 {
		t.Fatalf("agy fork succeeded, want refusal: %q", out.String())
	}
	if !strings.Contains(out.String(), "agy cannot fork") {
		t.Fatalf("agy fork refusal = %q, want 'agy cannot fork'", out.String())
	}
}
