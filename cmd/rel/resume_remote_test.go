package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSessionResumePrintTargetsOwningHost(t *testing.T) {
	localHost, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfgDir := filepath.Join(home, ".config", "relajo")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("[hosts.studio]\nssh = \"studio-ssh\"\n"), 0o644); err != nil {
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

	const remoteConnection = `ssh -t -o ServerAliveInterval=10 -o ServerAliveCountMax=3 studio-ssh 'exec "$SHELL" -lic '`
	cases := []struct {
		name     string
		host     string
		cwd      string
		prefix   string
		contains []string
	}{
		{name: "remote", host: "studio", prefix: remoteConnection, contains: []string{"exec env RELAJO_ROLE=orchestrator agy --conversation remote"}},
		{name: "remote-cwd", host: "studio", cwd: "/srv/app", prefix: remoteConnection, contains: []string{"cd /srv/app && exec /bin/sh -c ", "exec env RELAJO_ROLE=orchestrator agy --conversation remote-cwd"}},
		{name: "local", host: localHost, cwd: "/srv/app", prefix: "RELAJO_ROLE=orchestrator agy --conversation local"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.UpsertSession(t.Context(), runner.Session{ID: tc.name, Harness: runner.HarnessAgy, Host: tc.host, Cwd: tc.cwd}); err != nil {
				t.Fatal(err)
			}
			var out, errOut bytes.Buffer
			if code := run([]string{"--db", dbPath, "sessions", "resume", tc.name, "--print"}, &out, &errOut); code != 0 {
				t.Fatalf("exit: got %d (%s%s), want 0", code, out.String(), errOut.String())
			}
			got := strings.TrimSpace(out.String())
			if !strings.HasPrefix(got, tc.prefix) || len(tc.contains) == 0 && got != tc.prefix {
				t.Fatalf("command: got %q, want %q", got, tc.prefix)
			}
			for _, want := range tc.contains {
				if !strings.Contains(got, want) {
					t.Errorf("command: got %q, want it to contain %q", got, want)
				}
			}
		})
	}
}
