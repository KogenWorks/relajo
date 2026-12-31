package runner_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSessionRole(t *testing.T) {
	cases := []struct {
		name       string
		transcript string
		agentID    string
		signals    runner.OriginSignals
		want       string
	}{
		{name: "no signals", want: runner.RoleCoordinator},
		{name: "interactive entrypoint", signals: runner.OriginSignals{Entrypoint: "cli"}, want: runner.RoleCoordinator},
		{name: "headless entrypoint", signals: runner.OriginSignals{Entrypoint: "sdk-cli"}, want: runner.RoleWorker},
		{name: "headless process", signals: runner.OriginSignals{HeadlessProcess: true}, want: runner.RoleWorker},
		{name: "latest history entry wins", transcript: `{"entrypoint":"sdk-cli"}` + "\n" + `{"entrypoint":"cli"}`, signals: runner.OriginSignals{Entrypoint: "sdk-cli"}, want: runner.RoleCoordinator},
		{name: "claude headless history", transcript: `{"entrypoint":"sdk-cli"}`, want: runner.RoleWorker},
		{name: "claude sidechain", transcript: `{"isSidechain":true,"entrypoint":"cli"}`, want: runner.RoleWorker},
		{name: "codex interactive", transcript: `{"type":"session_meta","payload":{"originator":"codex-tui","source":"cli"}}`, want: runner.RoleCoordinator},
		{name: "codex exec", transcript: `{"type":"session_meta","payload":{"originator":"codex_exec","source":"exec"}}`, want: runner.RoleWorker},
		{name: "codex subagent", transcript: `{"type":"session_meta","payload":{"source":{"subagent":"review"}}}`, want: runner.RoleWorker},
		{name: "subagent overrides coordinator role", agentID: "a1", signals: runner.OriginSignals{Role: runner.RoleCoordinator}, want: runner.RoleWorker},
		{name: "explicit coordinator role", signals: runner.OriginSignals{Role: runner.RoleCoordinator, Entrypoint: "sdk-cli"}, want: runner.RoleCoordinator},
		{name: "explicit worker role", signals: runner.OriginSignals{Role: runner.RoleWorker, Entrypoint: "cli"}, want: runner.RoleWorker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := runner.HookInput{AgentID: tc.agentID}
			if tc.transcript != "" {
				in.TranscriptPath = filepath.Join(t.TempDir(), "transcript.jsonl")
				if err := os.WriteFile(in.TranscriptPath, []byte(tc.transcript+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := runner.SessionRole(in, tc.signals)
			if err != nil {
				t.Fatalf("SessionRole() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("got role %q, want %q", got, tc.want)
			}
		})
	}
}
