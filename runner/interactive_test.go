package runner_test

import (
	"slices"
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

func TestBuildInteractiveCommandBypass(t *testing.T) {
	const claudeEnv = "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1"
	cases := []struct {
		name    string
		harness string
		allow   bool
		want    []string
		wantEnv bool
	}{
		{"claude allowed", runner.HarnessClaude, true, []string{"--permission-mode bypassPermissions"}, true},
		{"claude refused", runner.HarnessClaude, false, nil, false},
		{"codex allowed", runner.HarnessCodex, true, []string{"--dangerously-bypass-approvals-and-sandbox"}, false},
		{"codex refused", runner.HarnessCodex, false, nil, false},
		{"agy allowed", runner.HarnessAgy, true, []string{"--dangerously-skip-permissions"}, false},
		{"agy refused", runner.HarnessAgy, false, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hc, err := runner.BuildInteractiveCommand(runner.InteractiveLaunch{
				Harness: tc.harness, Mode: runner.RoleDirect, RelBin: "/opt/rel", AllowBypass: tc.allow,
			})
			if err != nil {
				t.Fatalf("BuildInteractiveCommand() error = %v", err)
			}
			args := strings.Join(hc.Args, " ")
			for _, flag := range []string{"--permission-mode bypassPermissions", "--dangerously-bypass-approvals-and-sandbox", "--dangerously-skip-permissions", "--mode auto"} {
				want := slices.Contains(tc.want, flag)
				if got := strings.Contains(args, flag); got != want {
					t.Errorf("%s in args: got %t, want %t (%s)", flag, got, want, args)
				}
			}
			if got := slices.Contains(hc.Env, claudeEnv); got != tc.wantEnv {
				t.Errorf("bypass environment flag: got %t, want %t (%v)", got, tc.wantEnv, hc.Env)
			}
		})
	}
}
