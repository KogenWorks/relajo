package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestMeterListKeepsLastKnownValueAfterFailedRefresh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	cfgPath := filepath.Join(home, ".config", "relajo", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("[accounts.seat]\nharness = \"claude\"\nmeter_command = \"exit 3\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(home, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.RecordUsageReading(context.Background(), runner.UsageReading{
		Account:           "seat",
		Harness:           runner.HarnessClaude,
		WindowName:        "five_hour",
		RemainingFraction: 0.70,
		ReadAt:            time.Now().Add(-time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name          string
		args          []string
		wantLastError bool
	}{
		{name: "cached before any failure", args: []string{"meter", "list"}},
		{name: "refresh fails", args: []string{"meter", "list", "--refresh"}, wantLastError: true},
		{name: "cached after failure", args: []string{"meter", "list"}, wantLastError: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(append([]string{"--db", dbPath}, tc.args...), &out, &errOut); code != 0 {
				t.Fatalf("exit got %d, want 0, out=%q err=%q", code, out.String(), errOut.String())
			}
			got := out.String()
			if want := "remaining=0.70"; !strings.Contains(got, want) || !strings.Contains(got, "stale=true") {
				t.Fatalf("got %q, want %q and stale=true", got, want)
			}
			if strings.Contains(got, "last_error=") != tc.wantLastError {
				t.Fatalf("got %q, want last_error present=%t", got, tc.wantLastError)
			}
		})
	}
}
