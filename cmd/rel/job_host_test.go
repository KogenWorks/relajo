package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestJobShowsHostItRunsOn(t *testing.T) {
	t.Parallel()
	machine, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddCapability(t.Context(), "default", 1); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		stored string
		want   string
		id     string
	}{
		{name: "local", stored: "", want: machine},
		{name: "remote", stored: "faraway-host", want: "faraway-host"},
	}
	for i, tc := range cases {
		job, err := store.AddJob(t.Context(), runner.AddJobParams{
			Capability: "default",
			Command:    []string{"true"},
			Cwd:        dir,
			Host:       tc.stored,
		})
		if err != nil {
			t.Fatal(err)
		}
		cases[i].id = job.ID
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, args := range [][]string{{"job", "list"}, {"job", "status", tc.id}} {
				out, err := runBoundCLI(t, append([]string{"--db", dbPath}, args...)...)
				if err != nil {
					t.Fatalf("got error %v from %v, want none, out=%s", err, args, out)
				}
				found := false
				for line := range strings.Lines(out) {
					if strings.HasPrefix(line, tc.id+":") {
						found = slices.Contains(strings.Fields(line), "host="+tc.want)
					}
				}
				if !found {
					t.Fatalf("got %v output %q, want host=%s on %s", args, out, tc.want, tc.id)
				}
			}
		})
	}
}
