package runner_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func writeStubBinaryWithMtime(t *testing.T, path string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", path, err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("Chtimes(%s) error = %v", path, err)
	}
}

func writeConfigWithMtime(t *testing.T, path, content string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", path, err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("Chtimes(%s) error = %v", path, err)
	}
}

func newReloadTestMCP(t *testing.T, configPath, relBinary string) (*runner.Store, *runner.MCPServer) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.AddCapability(t.Context(), "claude", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	cfg, err := runner.LoadConfig(configPath)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	srv := &runner.MCPServer{
		Store:       store,
		Config:      cfg,
		DBPath:      dbPath,
		Namespace:   runner.DefaultNamespace,
		RelBinary:   relBinary,
		Version:     "test",
		SSHRunner:   &blockingSSHRunner{},
		ToolTimeout: 5 * time.Second,
	}
	return store, srv
}

func TestMCPConfigReloadOnMtimeChange(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	binPath := filepath.Join(dir, "rel")
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"
`, t0)
	writeStubBinaryWithMtime(t, binPath, t0)

	store, srv := newReloadTestMCP(t, cfgPath, binPath)
	inW, responses, done := startMCPStream(t, srv)

	writeRPC(t, inW, 1, "relajo_spawn", map[string]any{
		"task": "missing tier check",
		"tier": "added",
	})
	missing := readResponse(t, responses, "missing tier before edit")
	if !missing.Result.IsError {
		t.Fatalf("got isError=false, want true before tier is added")
	}

	writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"

[tiers.added]
harness = "claude"
model = "model-b"
effort = "medium"
`, t0.Add(2*time.Second))

	writeRPC(t, inW, 2, "relajo_spawn", map[string]any{
		"task": "spawn with new tier",
		"tier": "added",
		"cwd":  dir,
	})
	spawned := readResponse(t, responses, "spawn after edit")
	if spawned.Result.IsError {
		t.Fatalf("got isError=true content=%+v, want false", spawned.Result.Content)
	}
	if len(spawned.Result.Content) == 0 {
		t.Fatalf("got empty spawn content")
	}
	text := spawned.Result.Content[0].Text
	if strings.Contains(text, "binary was updated") {
		t.Fatalf("got unexpected binary warning in %q", text)
	}
	jobID := strings.Fields(text)[0]
	job, err := store.GetJob(t.Context(), jobID)
	if err != nil {
		t.Fatalf("GetJob(%s) error = %v", jobID, err)
	}
	if job.Tier != "added" {
		t.Fatalf("got job.Tier = %q, want %q", job.Tier, "added")
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}

func TestMCPStaleBinaryWarning(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		replace     func(t *testing.T, binPath string, base time.Time)
		wantWarning bool
	}{
		{
			name:        "unchanged binary emits no warning",
			replace:     func(_ *testing.T, _ string, _ time.Time) {},
			wantWarning: false,
		},
		{
			name: "newer mtime emits one-line warning",
			replace: func(t *testing.T, binPath string, base time.Time) {
				t.Helper()
				writeConfigWithMtime(t, binPath, "v2", base.Add(5*time.Second))
			},
			wantWarning: true,
		},
		{
			name: "atomic rename emits one-line warning",
			replace: func(t *testing.T, binPath string, base time.Time) {
				t.Helper()
				tmp := binPath + ".new"
				writeConfigWithMtime(t, tmp, "v2", base)
				if err := os.Rename(tmp, binPath); err != nil {
					t.Fatalf("Rename error = %v", err)
				}
			},
			wantWarning: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "config.toml")
			binPath := filepath.Join(dir, "rel")
			base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
			writeConfigWithMtime(t, cfgPath, "", base)
			writeConfigWithMtime(t, binPath, "v1", base)

			_, srv := newReloadTestMCP(t, cfgPath, binPath)
			inW, responses, done := startMCPStream(t, srv)

			writeRPC(t, inW, 1, "relajo_sessions", map[string]any{})
			before := readResponse(t, responses, "before replace")
			if before.Result.IsError {
				t.Fatalf("before replace error = %+v", before.Result.Content)
			}
			if before.Result.Content[0].Text != "no sessions found" {
				t.Fatalf("got before text %q, want %q", before.Result.Content[0].Text, "no sessions found")
			}

			tc.replace(t, binPath, base)

			writeRPC(t, inW, 2, "relajo_sessions", map[string]any{})
			after := readResponse(t, responses, "after replace")
			if after.Result.IsError {
				t.Fatalf("after replace error = %+v", after.Result.Content)
			}
			got := after.Result.Content[0].Text
			if !tc.wantWarning {
				if got != "no sessions found" {
					t.Fatalf("got text %q, want %q", got, "no sessions found")
				}
			} else {
				lines := strings.Split(got, "\n")
				if len(lines) != 2 {
					t.Fatalf("got %d lines (%q), want 2", len(lines), got)
				}
				if lines[0] != "no sessions found" {
					t.Fatalf("got first line %q, want %q", lines[0], "no sessions found")
				}
				if !strings.Contains(lines[1], "updated") || !strings.Contains(lines[1], "restart") {
					t.Fatalf("got notice line %q, want binary updated and restart notice", lines[1])
				}
			}

			_ = inW.Close()
			if err := <-done; err != nil {
				t.Fatalf("Serve error = %v", err)
			}
		})
	}
}

func TestMCPConfigReloadInvalidConfigReturnsErrorAndRecovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	binPath := filepath.Join(dir, "rel")
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"
`, base)
	writeConfigWithMtime(t, binPath, "v1", base)

	_, srv := newReloadTestMCP(t, cfgPath, binPath)
	inW, responses, done := startMCPStream(t, srv)

	writeRPC(t, inW, 1, "relajo_sessions", map[string]any{})
	initial := readResponse(t, responses, "initial valid config")
	if initial.Result.IsError {
		t.Fatalf("got isError=true for initial valid config: %+v", initial.Result.Content)
	}

	writeConfigWithMtime(t, cfgPath, "not valid toml\n", base.Add(time.Second))
	writeRPC(t, inW, 2, "relajo_sessions", map[string]any{})
	bad := readResponse(t, responses, "invalid config")
	if !bad.Result.IsError {
		t.Fatalf("got isError=false for invalid config, want true")
	}

	writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"
`, base.Add(2*time.Second))
	writeRPC(t, inW, 3, "relajo_sessions", map[string]any{})
	recovered := readResponse(t, responses, "recovered config")
	if recovered.Result.IsError {
		t.Fatalf("got isError=true after fix: %+v", recovered.Result.Content)
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}

func TestMCPConfigReloadConcurrentRaceFree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	binPath := filepath.Join(dir, "rel")
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"
`, base)
	writeConfigWithMtime(t, binPath, "v1", base)

	_, srv := newReloadTestMCP(t, cfgPath, binPath)
	inW, responses, done := startMCPStream(t, srv)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 1; i <= 5; i++ {
			writeConfigWithMtime(t, cfgPath, `[tiers.cheap]
harness = "claude"
model = "model-a"
`, base.Add(time.Duration(i)*time.Second))
			time.Sleep(5 * time.Millisecond)
		}
	}()

	const calls = 10
	for i := 1; i <= calls; i++ {
		writeRPC(t, inW, i, "relajo_sessions", map[string]any{})
	}
	for i := 1; i <= calls; i++ {
		resp := readResponse(t, responses, "concurrent call")
		if resp.Result.IsError {
			t.Fatalf("concurrent call %d error = %+v", resp.ID, resp.Result.Content)
		}
	}
	wg.Wait()

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}
