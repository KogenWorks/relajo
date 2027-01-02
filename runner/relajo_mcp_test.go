package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func writeExecutable(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestUnrequestedAgyWorkerHasLeanAgentBeforeItRuns(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	seen := filepath.Join(home, "seen")
	writeExecutable(t, filepath.Join(bin, "agy"), "#!/bin/sh\ncat \"$HOME/.gemini/config/agents/relajo-worker.md\" > \"$HOME/seen\"\n")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	hc, err := runner.BuildStartCommand(runner.HarnessAgy, "", "", "hi", "", runner.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hc.Format(), "--agent relajo-worker") {
		t.Fatalf("got %q, want --agent relajo-worker", hc.Format())
	}
	if err := (runner.ExecResumeRunner{}).RunResume(context.Background(), hc); err != nil {
		t.Fatal(err)
	}
	if lines := readLines(t, seen); !slices.Contains(lines, "inheritMcp: false") || !slices.Contains(lines, "  - run_command") {
		t.Fatalf("got agent file %q, want inheritMcp: false and run_command", lines)
	}
}

func TestPoolDispatchKeepsRelajoMCPRequest(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.toml")
	config := "[tiers.cheap]\n[[tiers.cheap.candidates]]\nharness = \"codex\"\nmodel = \"stand-in-model\"\n"
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := runner.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	record := filepath.Join(dir, "argv")
	relBinary := filepath.Join(dir, "rel")
	writeExecutable(t, relBinary, "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+record+"'\n")

	spawner := runner.Spawner{Store: store, Config: cfg, RelBinary: relBinary}
	pool := runner.PoolRequest{Tier: cfg.Tiers["cheap"]}
	routed, err := spawner.RoutePool(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	request := routed.SpawnRequest(pool, runner.SpawnRequest{Task: "stand-in task", Tier: "cheap", Cwd: dir, MCP: true})
	spawned, err := spawner.Spawn(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	server := &runner.Server{Store: store, Config: cfg}
	if err := server.RunQueuedJob(ctx, dbPath, spawned.JobID, func(err error) { t.Error(err) }); err != nil {
		t.Fatal(err)
	}

	argv := readLines(t, record)
	want := []string{"sessions", "start", "codex", "--effort", "low", "--model", "stand-in-model", "--mcp", "--", "stand-in task"}
	if start := slices.Index(argv, "sessions"); start < 0 || !slices.Equal(argv[start:], want) {
		t.Fatalf("got %q, want it to end with %q", argv, want)
	}
}
