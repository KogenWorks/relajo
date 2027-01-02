package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSessionResumeRunsHarnessWithBypassEnvironment(t *testing.T) {
	const flag = "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS"
	cases := []struct {
		name   string
		config string
		want   string
	}{
		{"allowed", "allow_bypass = true\n", "1 --permission-mode bypassPermissions --resume s1 --disallowedTools Agent"},
		{"refused", "allow_bypass = false\n", "unset --resume s1 --disallowedTools Agent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			bin := t.TempDir()
			seen := filepath.Join(t.TempDir(), "seen")
			t.Setenv("HOME", home)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv(flag, "")
			if err := os.Unsetenv(flag); err != nil {
				t.Fatal(err)
			}
			cfgDir := filepath.Join(home, ".config", "relajo")
			if err := os.MkdirAll(cfgDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(tc.config), 0o644); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\nprintf '%s %s' \"${" + flag + "-unset}\" \"$*\" > " + seen + "\n"
			if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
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
			if err := store.UpsertSession(t.Context(), runner.Session{ID: "s1", Harness: runner.HarnessClaude}); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			if code := run([]string{"--db", dbPath, "sessions", "resume", "s1", "--force"}, &out, &errOut); code != 0 {
				t.Fatalf("exit: got %d (%s%s), want 0", code, out.String(), errOut.String())
			}
			got, err := os.ReadFile(seen)
			if err != nil {
				t.Fatalf("claude was not run: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("claude saw: got %q, want %q", got, tc.want)
			}
		})
	}
}
