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
		{"claude", "c-1", "claude --resume c-1"},
		{"codex", "x-1", "codex resume x-1"},
		{"agy", "a-1", "agy --conversation a-1"},
	}
	for _, tc := range cases {
		t.Run(tc.harness, func(t *testing.T) {
			out.Reset()
			errOut.Reset()
			if code := run([]string{"--db", dbPath, "session", "add", transcript, "--harness", tc.harness, "--id", tc.id}, &out, &errOut); code != 0 {
				t.Fatalf("session add exit = %d, out=%q err=%q", code, out.String(), errOut.String())
			}
			out.Reset()
			errOut.Reset()
			if code := run([]string{"--db", dbPath, "session", "resume", tc.id, "--print"}, &out, &errOut); code != 0 {
				t.Fatalf("session resume exit = %d, out=%q err=%q", code, out.String(), errOut.String())
			}
			if got := strings.TrimSpace(out.String()); got != tc.want {
				t.Fatalf("resume --print = %q, want %q", got, tc.want)
			}
		})
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "session", "start", "claude", "--print", "--", "hello"}, &out, &errOut); code != 0 {
		t.Fatalf("session start claude safe exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "--disallowedTools Agent") || !strings.Contains(out.String(), "--permission-mode default") {
		t.Fatalf("unexpected safe start output: %q", out.String())
	}

	for _, bad := range [][]string{
		{"--db", dbPath, "session", "start", "claude", "--bypass", "--", "hi"},
		{"--db", dbPath, "session", "start", "codex", "--dangerously-bypass-approvals-and-sandbox", "--", "hi"},
		{"--db", dbPath, "session", "start", "agy", "--dangerously-skip-permissions", "--", "hi"},
		{"--db", dbPath, "session", "start", "claude", "--permission-mode", "bypassPermissions", "--", "hi"},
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
	if code := run([]string{"--db", dbPath, "session", "start", "claude", "--print", "--", "hi"}, &out, &errOut); code == 0 {
		t.Fatalf("expected refusal with RELAJO_ALLOW_BYPASS, got exit 0 out=%q", out.String())
	}
	if !strings.Contains(out.String(), "config.toml") {
		t.Fatalf("RELAJO_ALLOW_BYPASS refusal did not name config.toml: %q", out.String())
	}
}
