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

func newBulkyMessageDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	transcript := filepath.Join(t.TempDir(), "claude.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"user","timestamp":"2026-01-01T00:00:00Z","message":{"content":"hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runBoundCLI(t, "--db", dbPath, "sessions", "add", transcript, "--harness", "claude", "--id", "rcv"); err != nil {
		t.Fatal(err)
	}
	return dbPath
}

func sizedMessage(size int) string {
	return "head " + strings.Repeat("x", size-len("head  tail")) + " tail"
}

func requireSpillFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got spill file of %d bytes, want the %d byte message", len(got), len(want))
	}
}

func TestCLIMessageSendSpillsBulkyBody(t *testing.T) {
	dbPath := newBulkyMessageDB(t)
	body := sizedMessage(1501)
	if _, err := runBoundCLI(t, "--db", dbPath, "message", "send", "rcv", "--message-id", "msg-bulky", body); err != nil {
		t.Fatal(err)
	}
	requireSpillFile(t, filepath.Join(filepath.Dir(dbPath), "spilled-messages", "msg-bulky.txt"), body)
}

func TestCLIMessageReadsReferToSpillFile(t *testing.T) {
	cases := []struct {
		name      string
		sendFlags []string
		args      []string
		size      int
		spilled   bool
	}{
		{name: "full bulky", args: []string{"message", "list", "--full"}, size: 1501, spilled: true},
		{name: "full at limit", args: []string{"message", "list", "--full"}, size: 1500},
		{name: "limit bulky", args: []string{"message", "list", "--limit", "1"}, size: 1501, spilled: true},
		{name: "limit at limit", args: []string{"message", "list", "--limit", "1"}, size: 1500},
		{name: "inbox bulky", args: []string{"message", "inbox"}, size: 1501, spilled: true},
		{name: "owner inbox bulky", sendFlags: []string{"--needs-owner"}, args: []string{"message", "inbox", "--owner"}, size: 1501, spilled: true},
		{name: "owner inbox at limit", sendFlags: []string{"--needs-owner"}, args: []string{"message", "inbox", "--owner"}, size: 1500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := newBulkyMessageDB(t)
			body := sizedMessage(tc.size)
			send := append([]string{"--db", dbPath, "message", "send", "rcv", "--message-id", "msg-read", body}, tc.sendFlags...)
			if _, err := runBoundCLI(t, send...); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(filepath.Dir(dbPath), "spilled-messages", "msg-read.txt")
			if tc.spilled {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			out, err := runBoundCLI(t, append([]string{"--db", dbPath}, tc.args...)...)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.spilled {
				if !strings.Contains(out, body) {
					t.Fatalf("got %q, want the whole %d byte message", out, tc.size)
				}
				return
			}
			if strings.Contains(out, " tail") || !strings.Contains(out, path) {
				t.Fatalf("got %q, want a preview naming %s", out, path)
			}
			requireSpillFile(t, path, body)
		})
	}
}

func TestCLIMessageSendFailsWhenSpillCannotBeWritten(t *testing.T) {
	dbPath := newBulkyMessageDB(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(dbPath), "spilled-messages"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runBoundCLI(t, "--db", dbPath, "message", "send", "rcv", sizedMessage(1501)); err == nil {
		t.Fatalf("got success with %q, want an error", out)
	}
	out, err := runBoundCLI(t, "--db", dbPath, "message", "list", "--full")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "head ") {
		t.Fatalf("got %q, want no stored message", out)
	}
}
