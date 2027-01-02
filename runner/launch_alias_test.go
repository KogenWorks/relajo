package runner_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestBuildInteractiveCommandPassesAgyAliasAsLaunchMarker(t *testing.T) {
	cases := []struct {
		name  string
		alias string
		want  bool
	}{
		{name: "with alias", alias: "outreach", want: true},
		{name: "without alias"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hc, err := runner.BuildInteractiveCommand(runner.InteractiveLaunch{Harness: runner.HarnessAgy, Mode: runner.RoleDirect, Alias: tc.alias})
			if err != nil {
				t.Fatal(err)
			}
			env := strings.Join(hc.Env, " ")
			got := strings.Contains(env, "RELAJO_ALIAS_LAUNCH=") && strings.HasSuffix(env, ":outreach")
			if got != tc.want {
				t.Errorf("got env %q, want launch marker %t", env, tc.want)
			}
		})
	}
}

func TestBindLaunchAliasBindsOncePerLaunch(t *testing.T) {
	ctx := context.Background()
	store, err := runner.OpenStore(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, id := range []string{"conv-one", "conv-two", "conv-child"} {
		if err := store.UpsertSession(ctx, runner.Session{ID: id, Harness: runner.HarnessAgy}); err != nil {
			t.Fatal(err)
		}
	}
	steps := []struct {
		name    string
		marker  string
		session string
		want    string
	}{
		{name: "first hook binds", marker: "launch-1:outreach", session: "conv-one", want: "conv-one"},
		{name: "new launch moves", marker: "launch-2:outreach", session: "conv-two", want: "conv-two"},
		{name: "later hook keeps", marker: "launch-1:outreach", session: "conv-one", want: "conv-two"},
		{name: "child conversation keeps", marker: "launch-1:outreach", session: "conv-child", want: "conv-two"},
		{name: "no marker keeps", session: "conv-child", want: "conv-two"},
	}
	for _, step := range steps {
		if err := store.BindLaunchAlias(ctx, step.marker, step.session); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		got, err := store.ResolveAlias(ctx, "outreach")
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got != step.want {
			t.Errorf("%s: got %q, want %q", step.name, got, step.want)
		}
	}
}
