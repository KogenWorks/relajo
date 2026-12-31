package runner_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

type recordingCommands struct {
	calls  []string
	loaded bool
}

func (r *recordingCommands) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if len(args) > 0 && args[0] == "print" && !r.loaded {
		return nil, errors.New("not loaded")
	}
	return nil, nil
}

func TestServiceActivation(t *testing.T) {
	cases := []struct {
		name    string
		goos    string
		loaded  bool
		changed bool
		want    []string
	}{
		{name: "launchd first install", goos: "darwin", changed: true, want: []string{
			"launchctl print gui/501/com.kogenworks.relajo",
			"launchctl bootstrap gui/501 /h/Library/LaunchAgents/com.kogenworks.relajo.plist",
		}},
		{name: "launchd unchanged rerun", goos: "darwin", loaded: true, want: []string{
			"launchctl print gui/501/com.kogenworks.relajo",
		}},
		{name: "systemd first install", goos: "linux", changed: true, want: []string{
			"systemctl --user daemon-reload",
			"systemctl --user enable --now relajo.service",
			"systemctl --user restart relajo.service",
			"loginctl enable-linger",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			commands := &recordingCommands{loaded: tc.loaded}
			spec := runner.ServiceSpec{GOOS: tc.goos, Home: "/h", RelBin: "/bin/rel", UID: 501}
			if _, err := spec.Activate(context.Background(), commands, tc.changed); err != nil {
				t.Fatalf("Activate error = %v", err)
			}
			if !slices.Equal(commands.calls, tc.want) {
				t.Fatalf("got calls %q, want %q", commands.calls, tc.want)
			}
		})
	}
}
