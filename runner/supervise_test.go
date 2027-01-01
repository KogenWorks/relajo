package runner_test

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestReapDeadLocalJobsIgnoresTheLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "sh", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	exited := exec.Command("true")
	if err := exited.Run(); err != nil {
		t.Fatalf("run true: %v", err)
	}
	cases := []struct {
		name       string
		idempotent bool
		want       string
	}{
		{name: "plain job fails", want: runner.JobStatusFailed},
		{name: "idempotent job is queued again", idempotent: true, want: runner.JobStatusQueued},
	}
	ids := make([]string, len(cases))
	for i, tc := range cases {
		job, err := store.AddJob(ctx, runner.AddJobParams{Capability: "sh", Command: []string{"true"}, Cwd: t.TempDir(), Idempotent: tc.idempotent})
		if err != nil {
			t.Fatalf("AddJob error = %v", err)
		}
		if _, err := store.ClaimNextJob(ctx, time.Hour); err != nil {
			t.Fatalf("ClaimNextJob error = %v", err)
		}
		pid := exited.Process.Pid
		if err := store.RecordJobProcess(ctx, job.ID, pid, pid, "gone"); err != nil {
			t.Fatalf("RecordJobProcess error = %v", err)
		}
		ids[i] = job.ID
	}
	reaped, err := store.ReapDeadLocalJobs(ctx)
	if err != nil || reaped != len(cases) {
		t.Fatalf("ReapDeadLocalJobs got %d, %v; want %d, nil", reaped, err, len(cases))
	}
	for i, tc := range cases {
		job, err := store.GetJob(ctx, ids[i])
		if err != nil {
			t.Fatalf("GetJob error = %v", err)
		}
		if job.Status != tc.want {
			t.Errorf("%s: got status %q, want %q", tc.name, job.Status, tc.want)
		}
	}
}
