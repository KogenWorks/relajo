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

type noopAgyUsageRunner struct{}

func (noopAgyUsageRunner) RunAgyUsage(_ context.Context) ([]byte, error) {
	return nil, nil
}

func TestMeterListAndJobListAccountReasons(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")

	cfgPath := filepath.Join(home, ".config", "relajo", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgContent := `
min_remaining = 0.2
prefer = ["c1", "c2", "x1", "agy"]

[accounts.c1]
harness = "claude"
home = "` + filepath.Join(home, "claude1") + `"

[accounts.c2]
harness = "claude"
home = "` + filepath.Join(home, "claude2") + `"

[accounts.x1]
harness = "codex"
home = "` + filepath.Join(home, "codex1") + `"

[accounts.x_empty]
harness = "codex"
home = "` + filepath.Join(home, "codex_empty") + `"

[accounts.agy]
harness = "agy"

[tiers.claude]
harness = "claude"
capability = "claude-cap"
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(home, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	reset1 := now.Add(2 * time.Hour).Unix()
	reset2 := now.Add(1 * time.Hour).Unix()
	readAt := now.Add(-30 * time.Second).Unix()

	for _, r := range []runner.UsageReading{
		{Account: "c1", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.10, ResetAt: reset1, ReadAt: readAt},
		{Account: "c2", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.05, ResetAt: reset2, ReadAt: readAt},
		{Account: "x1", Harness: runner.HarnessCodex, WindowName: "5h", RemainingFraction: 0.60, ResetAt: reset1, ReadAt: readAt},
		{Account: "agy", Harness: runner.HarnessAgy, WindowName: "Gemini Models:weekly", RemainingFraction: 0.75, ResetAt: reset1, ReadAt: readAt},
	} {
		if err := store.RecordUsageReading(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.AddCapability(ctx, "claude-cap", 1); err != nil {
		t.Fatal(err)
	}
	j, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "claude-cap",
		Command:    []string{"/bin/sh", "-c", "echo ok"},
		Cwd:        home,
		Tier:       "claude",
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := &runner.Server{
		Store:             store,
		Config:            cfg,
		UsagePollInterval: time.Hour,
		AgyUsageRunner:    noopAgyUsageRunner{},
	}
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	var out, errOut bytes.Buffer
	if code := run([]string{"--db", dbPath, "meter", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("meter list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	meterOut := out.String()
	for _, want := range []string{
		"c1:0:0: note: harness=claude window=five_hour remaining=0.10",
		"c2:0:0: note: harness=claude window=five_hour remaining=0.05",
		"x1:0:0: note: harness=codex window=5h remaining=0.60",
		`agy:0:0: note: harness=agy group="Gemini Models" window=weekly remaining=0.75`,
		"x_empty:0:0: note: harness=codex remaining=unknown reset=unknown age=unknown",
		"age=",
	} {
		if !strings.Contains(meterOut, want) {
			t.Fatalf("meter list output missing %q:\n%s", want, meterOut)
		}
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("job list exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	jobOut := out.String()
	wantReset := time.Unix(reset2, 0).UTC().Format(time.RFC3339)
	if !strings.Contains(jobOut, j.ID) || !strings.Contains(jobOut, "status=queued") || !strings.Contains(jobOut, wantReset) {
		t.Fatalf("job list output missing queued reason with earliest reset %q:\n%s", wantReset, jobOut)
	}

	store, err = runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordUsageReading(ctx, runner.UsageReading{
		Account:           "c2",
		Harness:           runner.HarnessClaude,
		WindowName:        "five_hour",
		RemainingFraction: 0.80,
		ResetAt:           reset2,
		ReadAt:            now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	srv.Store = store
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	out.Reset()
	errOut.Reset()
	if code := run([]string{"--db", dbPath, "job", "list"}, &out, &errOut); code != 0 {
		t.Fatalf("job list after run exit=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "account=c2") || !strings.Contains(out.String(), "status=finished") {
		t.Fatalf("job list output missing account=c2 finished:\n%s", out.String())
	}
}
