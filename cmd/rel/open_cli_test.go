package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsOpenModeDefaultsToOrchestrator(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no mode", nil, "RELAJO_ROLE=orchestrator "},
		{"explicit direct", []string{"--mode", "direct"}, "RELAJO_ROLE=direct "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--db", filepath.Join(t.TempDir(), "relajo.db"), "sessions", "open", "codex", "--print"}, tc.args...)
			if code := run(args, &out, &errOut); code != 0 {
				t.Fatalf("exit: got %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
			}
			if !strings.HasPrefix(out.String(), tc.want) {
				t.Fatalf("preview: got %q, want prefix %q", out.String(), tc.want)
			}
		})
	}
}

func TestSessionsStartWithoutPromptPointsToOpen(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"harness only", []string{"claude"}, "rel sessions open claude"},
		{"no arguments", nil, "rel sessions open <claude|codex|agy>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--db", filepath.Join(t.TempDir(), "relajo.db"), "sessions", "start"}, tc.args...)
			if code := run(args, &out, &errOut); code != 1 {
				t.Fatalf("exit: got %d, want 1; out=%q err=%q", code, out.String(), errOut.String())
			}
			got := out.String() + errOut.String()
			for _, want := range []string{"a prompt is required", tc.want} {
				if !strings.Contains(got, want) {
					t.Fatalf("output: got %q, want %q", got, want)
				}
			}
		})
	}
}

func TestRootHelpQuickstartShowsSessionsOpen(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"--help"}, &out, &errOut); code != 0 {
		t.Fatalf("exit: got %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
	}
	_, quickstart, found := strings.Cut(out.String(), "Quickstart:")
	quickstart, _, _ = strings.Cut(quickstart, "\nUsage:")
	if !found || !strings.Contains(quickstart, "rel sessions open claude") {
		t.Fatalf("help: got %q, want a quickstart showing rel sessions open claude", out.String())
	}
}

func TestSessionsOpenAgyAliasBindsOnFirstPreInvocationHook(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "sessions", "open", "agy", "--alias", "outreach", "--print"}, &out, &errOut); code != 0 {
		t.Fatalf("exit: got %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
	}
	_, rest, found := strings.Cut(out.String(), "RELAJO_ALIAS_LAUNCH=")
	if !found {
		t.Fatalf("preview: got %q, want a launch marker", out.String())
	}
	marker, _, _ := strings.Cut(rest, " ")
	t.Setenv("RELAJO_ALIAS_LAUNCH", strings.Trim(marker, "'"))
	t.Setenv("RELAJO_SESSION", "")
	code, stdout, stderr := runWithStdin(t, `{"conversationId":"conv-one"}`, []string{"--db", dbPath, "hook", "run", "pre-invocation"})
	if code != 0 {
		t.Fatalf("hook exit: got %d, want 0; out=%q err=%q", code, stdout, stderr)
	}
	out.Reset()
	if code := run([]string{"--db", dbPath, "sessions", "alias", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("list exit: got %d, want 0; out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "outreach") || !strings.Contains(out.String(), "session=conv-one ") {
		t.Fatalf("aliases: got %q, want outreach on conv-one", out.String())
	}
}

func TestSessionsOpenCodexRefusesAlias(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out, errOut bytes.Buffer
	args := []string{"--db", filepath.Join(t.TempDir(), "relajo.db"), "sessions", "open", "codex", "--alias", "outreach", "--print"}
	if code := run(args, &out, &errOut); code != 1 {
		t.Fatalf("exit: got %d, want 1; out=%q err=%q", code, out.String(), errOut.String())
	}
}
