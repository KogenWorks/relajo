package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestHostAndCapabilityListsDoNotReadSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbPath := filepath.Join(home, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.AddCapability(t.Context(), "builder", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.ExecContext(t.Context(), `INSERT INTO sessions (id, harness, created_at, updated_at) VALUES ('unreadable', 'claude', 'not-a-time', 1)`); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "host list", args: []string{"host", "list"}, want: "capabilities=builder"},
		{name: "capability list", args: []string{"capability", "list"}, want: "used=0 max=2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(append([]string{"--db", dbPath}, tc.args...), &out, &errOut); code != 0 {
				t.Fatalf("exit got %d, want 0, out=%q err=%q", code, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("got %q, want %q", out.String(), tc.want)
			}
		})
	}
}
