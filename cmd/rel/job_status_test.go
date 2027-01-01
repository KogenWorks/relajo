package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestJobStatus(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	seedStatusJobs(t, dbPath, []seededStatusJob{
		{id: "job-finished-1", status: runner.JobStatusFinished},
		{id: "job-running-1", status: runner.JobStatusRunning},
	})

	for _, tc := range []struct {
		name    string
		id      string
		want    string
		wantErr error
	}{
		{name: "finished", id: "job-finished-1", want: "note: status=finished capability=default"},
		{name: "running", id: "job-running-1", want: "note: status=running capability=default"},
		{name: "unknown", id: "job-unknown", want: "error: job not found", wantErr: errReported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runBoundCLI(t, "--db", dbPath, "job", "status", tc.id)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got error %v, want %v, out=%s", err, tc.wantErr, out)
			}
			if !strings.HasPrefix(out, tc.id+":") || !strings.Contains(out, tc.want) {
				t.Fatalf("got output %q, want %q for %s", out, tc.want, tc.id)
			}
		})
	}
}
