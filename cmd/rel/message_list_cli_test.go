package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIMessageListBoundsDefaultOutput(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	transcript := filepath.Join(t.TempDir(), "claude.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"user","timestamp":"2026-01-01T00:00:00Z","message":{"content":"hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runBoundCLI(t, "--db", dbPath, "sessions", "add", transcript, "--harness", "claude", "--id", "rcv"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 25; i++ {
		body := fmt.Sprintf("message-%02d %s end-%02d", i, strings.Repeat("x", 300), i)
		if _, err := runBoundCLI(t, "--db", dbPath, "message", "send", "rcv", body); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name     string
		args     []string
		maxBytes int
		want     []string
		absent   []string
	}{
		{name: "default", maxBytes: 1500, want: []string{"message-25", "of 25 messages"}, absent: []string{"end-25", "message-01"}},
		{name: "full", args: []string{"--full"}, want: []string{"end-01", "end-25"}},
		{name: "limit", args: []string{"--limit", "2"}, want: []string{"end-24", "end-25"}, absent: []string{"message-23"}},
		{name: "limit zero", args: []string{"--limit", "0"}, want: []string{"end-01", "end-25"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runBoundCLI(t, append([]string{"--db", dbPath, "message", "list"}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if tc.maxBytes > 0 && len(out) > tc.maxBytes {
				t.Fatalf("got %d bytes, want at most %d", len(out), tc.maxBytes)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Fatalf("got %q, want it to contain %q", out, want)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(out, absent) {
					t.Fatalf("got %q, want it without %q", out, absent)
				}
			}
		})
	}
}
