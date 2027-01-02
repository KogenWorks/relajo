package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSessionResumeAgyModelSelection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.UpsertSession(t.Context(), runner.Session{ID: "a1", Harness: runner.HarnessAgy, Model: "execution-model"}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		flags []string
		want  string
	}{
		{"interactive", nil, "RELAJO_ROLE=orchestrator agy --conversation a1"},
		{"interactive effort", []string{"--effort", "high"}, "RELAJO_ROLE=orchestrator agy --conversation a1 --effort high"},
		{"interactive explicit model", []string{"--model", "requested-model"}, "RELAJO_ROLE=orchestrator agy --conversation a1 --model requested-model"},
		{"headless", []string{"--message", "go"}, "agy --print go --conversation a1 --model execution-model --effort low"},
		{"headless explicit model", []string{"--message", "go", "--model", "requested-model"}, "agy --print go --conversation a1 --model requested-model --effort low"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			args := append([]string{"--db", dbPath, "sessions", "resume", "a1", "--print"}, tc.flags...)
			if code := run(args, &out, &errOut); code != 0 {
				t.Fatalf("exit: got %d (%s%s), want 0", code, out.String(), errOut.String())
			}
			if got := strings.TrimSpace(out.String()); got != tc.want {
				t.Fatalf("command: got %q, want %q", got, tc.want)
			}
		})
	}
}
