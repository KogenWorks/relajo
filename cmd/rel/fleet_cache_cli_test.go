package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFleetHostAndCapabilityReadsUseCacheByDefault(t *testing.T) {
	home := t.TempDir()
	binDir := t.TempDir()
	marker := filepath.Join(home, "ssh.ran")
	sshScript := "#!/bin/sh\ntouch '" + marker + "'\necho '{\"type\":\"host\",\"name\":\"farbox\",\"location\":\"remote\",\"reachable\":true,\"capabilities\":[{\"name\":\"ollama\",\"used\":0,\"max\":3}]}'\n"
	if err := os.WriteFile(filepath.Join(binDir, "ssh"), []byte(sshScript), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", home)
	t.Setenv("PATH", binDir+":/usr/bin:/bin")

	cfgPath := filepath.Join(home, ".config", "relajo", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[hosts.farbox]\nssh = \"bot@farbox\"\ncapabilities = [\"ollama\"]\n[hosts.farbox.capability_limits]\nollama = 3\n"
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(home, "rel.db")

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "fleet", "--refresh"}, &out, &errOut); code != 0 {
		t.Fatalf("fleet --refresh exit got %d, want 0, out=%q err=%q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("expected ssh to run on --refresh: %v", err)
	}
	if !strings.Contains(out.String(), "farbox remote reachable") {
		t.Fatalf("fleet --refresh got %q, want farbox remote reachable", out.String())
	}

	cases := []struct {
		name    string
		args    []string
		refresh bool
		want    string
	}{
		{name: "fleet cached", args: []string{"fleet"}, want: "farbox remote reachable"},
		{name: "host list cached", args: []string{"host", "list"}, want: "host:farbox:"},
		{name: "capability list cached", args: []string{"capability", "list"}, want: "capability:farbox:ollama:"},
		{name: "fleet refresh", args: []string{"fleet", "--refresh"}, refresh: true, want: "farbox remote reachable"},
		{name: "host list refresh", args: []string{"host", "list", "--refresh"}, refresh: true, want: "reachable=true"},
		{name: "capability list refresh", args: []string{"capability", "list", "--refresh"}, refresh: true, want: "used=0 max=3"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(marker)
			var buf, errBuf bytes.Buffer
			if code := run(append([]string{"--db", dbPath}, tc.args...), &buf, &errBuf); code != 0 {
				t.Fatalf("exit got %d, want 0, out=%q err=%q", code, buf.String(), errBuf.String())
			}
			_, statErr := os.Stat(marker)
			ran := statErr == nil
			if ran != tc.refresh {
				t.Fatalf("ssh ran got %t, want %t", ran, tc.refresh)
			}
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("got %q, want %q", buf.String(), tc.want)
			}
		})
	}
}
