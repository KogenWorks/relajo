package runner_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

type recordingCommands struct {
	calls      []string
	loaded     bool
	bootoutErr error
}

func (r *recordingCommands) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if len(args) > 0 && args[0] == "print" && !r.loaded {
		return nil, errors.New("not loaded")
	}
	if len(args) > 0 && args[0] == "bootout" {
		return nil, r.bootoutErr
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
			"launchctl print gui/501/dev.kogen.relajo",
			"launchctl bootstrap gui/501 /h/Library/LaunchAgents/dev.kogen.relajo.plist",
		}},
		{name: "launchd unchanged rerun", goos: "darwin", loaded: true, want: []string{
			"launchctl print gui/501/dev.kogen.relajo",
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

func TestServiceActivationRemovesOldAgent(t *testing.T) {
	bootoutFailed := errors.New("bootout failed")
	cases := []struct {
		name       string
		loaded     bool
		bootoutErr error
		wantCalls  []string
		wantKept   bool
	}{
		{name: "loaded old service", loaded: true, wantCalls: []string{
			"launchctl print gui/501/com.kogenworks.relajo",
			"launchctl bootout gui/501/com.kogenworks.relajo",
			"launchctl print gui/501/dev.kogen.relajo",
			"launchctl bootout gui/501/dev.kogen.relajo",
			"launchctl bootstrap gui/501 HOME/Library/LaunchAgents/dev.kogen.relajo.plist",
		}},
		{name: "unloaded old plist", wantCalls: []string{
			"launchctl print gui/501/com.kogenworks.relajo",
			"launchctl print gui/501/dev.kogen.relajo",
			"launchctl bootstrap gui/501 HOME/Library/LaunchAgents/dev.kogen.relajo.plist",
		}},
		{name: "failed bootout", loaded: true, bootoutErr: bootoutFailed, wantKept: true, wantCalls: []string{
			"launchctl print gui/501/com.kogenworks.relajo",
			"launchctl bootout gui/501/com.kogenworks.relajo",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			agents := filepath.Join(home, "Library", "LaunchAgents")
			if err := os.MkdirAll(agents, 0o700); err != nil {
				t.Fatal(err)
			}
			oldPlist := filepath.Join(agents, "com.kogenworks.relajo.plist")
			if err := os.WriteFile(oldPlist, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			commands := &recordingCommands{loaded: tc.loaded, bootoutErr: tc.bootoutErr}
			spec := runner.ServiceSpec{GOOS: "darwin", Home: home, RelBin: "/bin/rel", UID: 501}
			if _, err := spec.Activate(context.Background(), commands, true); !errors.Is(err, tc.bootoutErr) {
				t.Fatalf("got error %v, want %v", err, tc.bootoutErr)
			}
			var want []string
			for _, call := range tc.wantCalls {
				want = append(want, strings.ReplaceAll(call, "HOME", home))
			}
			if !slices.Equal(commands.calls, want) {
				t.Fatalf("got calls %q, want %q", commands.calls, want)
			}
			_, err := os.Lstat(oldPlist)
			if kept := !errors.Is(err, fs.ErrNotExist); kept != tc.wantKept {
				t.Fatalf("got old plist kept %t, want %t", kept, tc.wantKept)
			}
		})
	}
}
