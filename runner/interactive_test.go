package runner_test

import (
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestHandlePreToolUseByLaunchMode(t *testing.T) {
	cases := []struct {
		name     string
		role     string
		tool     string
		command  string
		wantDeny bool
	}{
		{"orchestrator Agent", "orchestrator", "Agent", "", true},
		{"orchestrator Task", "orchestrator", "Task", "", true},
		{"orchestrator codex spawn", "orchestrator", "spawn_agent", "", true},
		{"orchestrator task list", "orchestrator", "TaskList", "", false},
		{"orchestrator untagged shell", "orchestrator", "Bash", "make deploy", true},
		{"coordinator Agent", "coordinator", "Agent", "", false},
		{"worker Agent", "worker", "Agent", "", false},
		{"direct Agent", "direct", "Agent", "", false},
		{"direct destructive shell", "direct", "Bash", "git reset --hard", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := runner.HookInput{ToolName: tc.tool, ToolInput: map[string]any{"command": tc.command}}
			out, err := runner.HandlePreToolUse(in, tc.role)
			if err != nil {
				t.Fatalf("HandlePreToolUse() error = %v", err)
			}
			if got := strings.Contains(string(out), `"deny"`); got != tc.wantDeny {
				t.Errorf("denied: got %t, want %t (%s)", got, tc.wantDeny, out)
			}
		})
	}
}
