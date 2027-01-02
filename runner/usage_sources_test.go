package runner_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

type deadlineCapturingAgyRunner struct {
	hasDeadline bool
	remaining   time.Duration
	data        []byte
}

func (r *deadlineCapturingAgyRunner) RunAgyUsage(ctx context.Context) ([]byte, error) {
	deadline, ok := ctx.Deadline()
	r.hasDeadline = ok
	if ok {
		r.remaining = time.Until(deadline)
	}
	return r.data, nil
}

func TestRefreshUsageGivesAgyProbeTimeoutAboveTenSeconds(t *testing.T) {
	dir := t.TempDir()
	store, err := runner.OpenStoreOnCurrentSchemaCopy(filepath.Join(dir, "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := store.Close(); closeErr != nil {
			t.Errorf("store.Close error = %v", closeErr)
		}
	})

	cfg := runner.Config{
		Accounts: map[string]runner.AccountConfig{
			"agy": {Name: "agy", Harness: runner.HarnessAgy},
		},
	}
	agy := &deadlineCapturingAgyRunner{
		data: []byte(`{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":0.82,"reset_time":"2027-02-01T00:00:00Z"}]}]}}}`),
	}

	failures := runner.RefreshUsage(context.Background(), store, cfg, agy)
	if len(failures) != 0 {
		t.Fatalf("RefreshUsage failures got %v, want none", failures)
	}
	if !agy.hasDeadline {
		t.Fatal("RunAgyUsage ctx deadline got missing, want bounded deadline")
	}
	if agy.remaining < 15*time.Second || agy.remaining > 20*time.Second {
		t.Fatalf("RunAgyUsage ctx remaining deadline got %v, want in [15s, 20s]", agy.remaining)
	}
}

func TestExecAgyUsageRunnerKillsHungProcessOnContextDeadline(t *testing.T) {
	binDir := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "agy.pid")
	script := "#!/bin/sh\necho $$ > '" + pidFile + "'\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(binDir, "agy"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy error = %v", err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := (runner.ExecAgyUsageRunner{}).RunAgyUsage(ctx)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("RunAgyUsage error got nil, want deadline kill error")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("ctx.Err() got %v, want %v", ctx.Err(), context.DeadlineExceeded)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("RunAgyUsage elapsed got %v, want prompt termination after deadline", elapsed)
	}
}
