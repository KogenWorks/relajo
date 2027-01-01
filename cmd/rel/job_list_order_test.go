package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestJobListReturnsNewestJobsFirst(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddCapability(t.Context(), "default", 1); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 3 {
		job, err := store.AddJob(t.Context(), runner.AddJobParams{
			Namespace:  runner.DefaultNamespace,
			Capability: "default",
			Command:    []string{"true"},
			Cwd:        dir,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		limit string
		want  []string
	}{
		{name: "bounded", limit: "2", want: []string{ids[2], ids[1]}},
		{name: "unlimited", limit: "0", want: []string{ids[2], ids[1], ids[0]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runBoundCLI(t, "--db", dbPath, "job", "list", "--limit", tc.limit)
			if err != nil {
				t.Fatalf("job list error = %v, out=%s", err, out)
			}
			var got []string
			for line := range strings.Lines(out) {
				if id, _, found := strings.Cut(line, ":"); found && strings.HasPrefix(id, "job-") {
					got = append(got, id)
				}
			}
			if strings.Join(got, " ") != strings.Join(tc.want, " ") {
				t.Fatalf("got ids %v, want %v", got, tc.want)
			}
		})
	}
}
