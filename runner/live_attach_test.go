package runner_test

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSessionLiveFindsHarnessInTmuxPane(t *testing.T) {
	cases := []struct {
		name      string
		processes string
		want      bool
	}{
		{name: "pane runs the session", processes: "100 1 claude --session-id abc --settings {}", want: true},
		{name: "resumed under a pane shell", processes: "100 1 -zsh\n101 100 node /usr/bin/claude --resume abc", want: true},
		{name: "outside every pane", processes: "100 1 -zsh\n200 1 claude --resume abc"},
		{name: "another session", processes: "100 1 claude --resume abcd"},
		{name: "fork of the session", processes: "100 1 claude --resume abc --fork-session --session-id def"},
		{name: "headless run", processes: "100 1 claude --print --resume abc hello"},
		{name: "not the harness", processes: "100 1 rel sessions resume abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			sockets := fmt.Sprintf("tmux-%d", os.Getuid())
			if err := os.Mkdir(sockets, 0o700); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("unix", filepath.Join(sockets, "default"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := listener.Close(); err != nil {
					t.Error(err)
				}
			})
			for name, output := range map[string]string{"tmux": "100 $0:@0.%0", "ps": tc.processes} {
				script := "#!/bin/sh\ncat <<'OUTPUT'\n" + output + "\nOUTPUT\n"
				if err := os.WriteFile(name, []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", root+":/usr/bin:/bin")
			t.Setenv("TMUX_TMPDIR", ".")
			got, err := runner.SessionLive(t.Context(), nil, nil, runner.Config{}, runner.Session{Harness: runner.HarnessClaude}, runner.HarnessCommand{Session: "abc"})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got live %t, want %t", got, tc.want)
			}
		})
	}
}
