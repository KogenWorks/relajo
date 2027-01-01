package runner_test

import (
	"slices"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestHeadlessResumeDisablesRelajoMCPOnlyForLeafWorkers(t *testing.T) {
	cases := []struct {
		name     string
		kind     string
		optedIn  bool
		disabled bool
	}{
		{name: "leaf worker", kind: runner.KindWorker, disabled: true},
		{name: "opted in leaf worker", kind: runner.KindWorker, optedIn: true},
		{name: "interactive orchestrator", kind: runner.KindInteractive},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hc, err := runner.BuildResumeCommand(runner.Config{}, runner.Session{
				ID:        "11111111-2222-3333-4444-555555555555",
				Harness:   runner.HarnessClaude,
				Model:     "stand-in-model",
				Kind:      tc.kind,
				RelajoMCP: tc.optedIn,
			}, "next step", "low")
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(hc.Args, "--strict-mcp-config"); got != tc.disabled {
				t.Fatalf("strict MCP config present = %v, expected %v in args %q", got, tc.disabled, hc.Args)
			}
		})
	}
}
