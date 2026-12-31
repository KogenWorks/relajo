package runner_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestPlannedHarnessChangesPreserveUnrelatedContentAndSettle(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		path     string
		existing string
		plan     func(home string) (*runner.ConfigChange, error)
		keep     []string
	}{
		{
			name:     "hook of another tool sharing an entry with a rel hook",
			path:     ".claude/settings.json",
			existing: `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/old/rel hook run stop"},{"type":"command","command":"othertool hook run stop"}]}]}}`,
			plan: func(home string) (*runner.ConfigChange, error) {
				return runner.PlanGlobalHooks(home, runner.HarnessClaude, "/new/rel", "")
			},
			keep: []string{"othertool hook run stop", "/new/rel hook run stop"},
		},
		{
			name:     "codex config with its own server and no final newline",
			path:     ".codex/config.toml",
			existing: "model = \"keep\"\n[mcp_servers.other]\ncommand = \"other\"",
			plan: func(home string) (*runner.ConfigChange, error) {
				return runner.PlanMCPRegistration(home, runner.HarnessCodex, "/new/rel", "")
			},
			keep: []string{"model = \"keep\"\n[mcp_servers.other]\ncommand = \"other\"\n", "[mcp_servers.relajo]\ncommand = \"/new/rel\"\nargs = [\"mcp\"]\n"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			path := filepath.Join(home, tc.path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.existing), 0o600); err != nil {
				t.Fatal(err)
			}
			change, err := tc.plan(home)
			if err != nil || change == nil {
				t.Fatalf("plan: got change=%v err=%v, want a change", change, err)
			}
			backup, err := change.Apply(time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(backup)
			if err != nil {
				t.Fatal(err)
			}
			if string(saved) != tc.existing {
				t.Fatalf("backup: got %q, want %q", saved, tc.existing)
			}
			updated, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.keep {
				if !strings.Contains(string(updated), want) {
					t.Fatalf("updated config: got %q, want it to contain %q", updated, want)
				}
			}
			if strings.Contains(string(updated), "/old/rel") {
				t.Fatalf("updated config: got %q, want the old rel hook replaced", updated)
			}
			again, err := tc.plan(home)
			if err != nil || again != nil {
				t.Fatalf("second plan: got change=%v err=%v, want none", again, err)
			}
		})
	}
}
