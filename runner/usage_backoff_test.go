package runner_test

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestPollUsageBacksOffWhileNetworkIsUnreachable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := runner.OpenStoreOnCurrentSchemaCopy(filepath.Join(dir, "relajo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }

	attempts := filepath.Join(dir, "attempts")
	online := filepath.Join(dir, "online")
	var logged bytes.Buffer
	server := &runner.Server{
		Store: store,
		Config: runner.Config{Accounts: map[string]runner.AccountConfig{
			"remote": {Name: "remote", Harness: runner.HarnessClaude, MeterCommand: "echo x >> '" + attempts + "'; " +
				"test -e '" + online + "' && { echo '{\"windows\":[{\"window\":\"5h\",\"remaining_fraction\":1}]}'; exit 0; }; " +
				"printf 'Traceback\\n  frame\\nssh: Network is unreachable\\n' >&2; exit 255"},
			"codex": {Name: "codex", Harness: runner.HarnessCodex, Disabled: true},
			"agy":   {Name: "agy", Harness: runner.HarnessAgy, Disabled: true},
		}},
		UsagePollInterval: 5 * time.Minute,
		Logger:            log.New(&logged, "", 0),
	}

	steps := []struct {
		after    time.Duration
		online   bool
		attempts int
	}{
		{after: 0, attempts: 1},
		{after: 5 * time.Minute, attempts: 2},
		{after: 5 * time.Minute, attempts: 2},
		{after: 5 * time.Minute, attempts: 3},
		{after: 20 * time.Minute, attempts: 4},
		{after: 40 * time.Minute, attempts: 5},
		{after: time.Hour, attempts: 6},
		{after: time.Hour, online: true, attempts: 7},
		{after: 5 * time.Minute, online: true, attempts: 8},
	}
	for i, step := range steps {
		now = now.Add(step.after)
		if step.online {
			if err := os.WriteFile(online, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := server.PollUsage(ctx); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(attempts)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(data), "x"); got != step.attempts {
			t.Fatalf("step %d: attempts got %d, want %d", i, got, step.attempts)
		}
	}

	want := ""
	for _, delay := range []string{"5m0s", "10m0s", "20m0s", "40m0s", "1h0m0s", "1h0m0s"} {
		want += "account remote: usage poll: warning: network is unreachable, retrying in " + delay + "\n"
	}
	if got := logged.String(); got != want {
		t.Fatalf("log got %q, want %q", got, want)
	}
}
