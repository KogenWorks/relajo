package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestCLIInitAndHostProbeAndScopedCapabilities(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dbPath := filepath.Join(t.TempDir(), "relajo.db")

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "init", "--host", "host-init"}, &out, &errOut); code != 0 {
		t.Fatalf("init exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	cfgPath := filepath.Join(home, ".config", "relajo", "config.toml")
	cfgData, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	if strings.Contains(string(cfgData), "capabilities") || strings.Contains(string(cfgData), "[hosts.") {
		t.Fatalf("default config baked in host capabilities: %q", string(cfgData))
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "host", "probe", "--host", "host-init", "--jsonl"}, &out, &errOut); code != 0 {
		t.Fatalf("host probe exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	snaps, err := store.ListHostSnapshots(context.Background())
	if err != nil {
		t.Fatalf("ListHostSnapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("snapshots got %d, want 1", len(snaps))
	}
	if snaps[0].Host != "host-init" {
		t.Fatalf("snapshot host got %q, want %q", snaps[0].Host, "host-init")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "capability", "add", "gpu", "--host", "host-a", "--max", "1"}, &out, &errOut); code != 0 {
		t.Fatalf("capability add host-a exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "capability", "add", "gpu", "--host", "host-b", "--max", "4"}, &out, &errOut); code != 0 {
		t.Fatalf("capability add host-b exit = %d, out=%q err=%q", code, out.String(), errOut.String())
	}

	capA, err := store.GetHostCapability(context.Background(), "host-a", "gpu")
	if err != nil {
		t.Fatalf("GetHostCapability host-a: %v", err)
	}
	capB, err := store.GetHostCapability(context.Background(), "host-b", "gpu")
	if err != nil {
		t.Fatalf("GetHostCapability host-b: %v", err)
	}
	if capA.MaxConcurrent != 1 {
		t.Fatalf("host-a gpu max got %d, want 1", capA.MaxConcurrent)
	}
	if capB.MaxConcurrent != 4 {
		t.Fatalf("host-b gpu max got %d, want 4", capB.MaxConcurrent)
	}
}
