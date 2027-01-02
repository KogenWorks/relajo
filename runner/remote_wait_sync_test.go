package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestJobWaitSyncsRemoteCompletion(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		finalMsg   string
		wantStatus string
		wantExit   int64
		wantResult string
		wantErr    error
	}{
		{
			name:       "finished remote job",
			finalMsg:   `status=finished capability=default namespace=default cwd=/work exit_code=0 result="remote-done"`,
			wantStatus: runner.JobStatusFinished,
			wantExit:   0,
			wantResult: "remote-done",
		},
		{
			name:       "failed remote job",
			finalMsg:   `status=failed capability=default namespace=default cwd=/work exit_code=2 result="remote-boom"`,
			wantStatus: runner.JobStatusFailed,
			wantExit:   2,
			wantResult: "remote-boom",
			wantErr:    runner.ErrJobFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dbPath := filepath.Join(t.TempDir(), "remote-wait.db")
			store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
			if err != nil {
				t.Fatalf("OpenStore error = %v", err)
			}
			t.Cleanup(func() { _ = store.Close() })

			ctx := t.Context()
			job, err := store.AddJob(ctx, runner.AddJobParams{
				Namespace:  runner.DefaultNamespace,
				Capability: "default",
				Command:    []string{"true"},
				Cwd:        t.TempDir(),
				Host:       "worker-a",
			})
			if err != nil {
				t.Fatalf("AddJob error = %v", err)
			}

			var polls atomic.Int32
			ssh := &stubSSHRunner{
				handler: func(_ string, _ []string, _ []byte) ([]byte, error) {
					n := polls.Add(1)
					msg := "status=queued capability=default namespace=default cwd=/work"
					if n >= 2 {
						msg = tc.finalMsg
					}
					line, _ := json.Marshal(runner.Finding{Path: job.ID, Level: runner.LevelNote, Message: msg})
					return append(line, '\n'), nil
				},
			}
			cfg := runner.Config{
				Hosts: map[string]runner.HostConfig{
					"worker-a": {Name: "worker-a", SSH: "bot@worker-a.local"},
				},
			}
			wait := runner.JobWait{
				Store:     store,
				Config:    cfg,
				SSHRunner: ssh,
				IDs:       []string{job.ID},
				Timeout:   5 * time.Second,
			}
			out, err := wait.Run(ctx)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("JobWait.Run error = %v, want %v (out=%q)", err, tc.wantErr, out)
			}
			if !strings.Contains(out, "status="+tc.wantStatus) || !strings.Contains(out, tc.wantResult) {
				t.Fatalf("got output %q, want status=%s and %s", out, tc.wantStatus, tc.wantResult)
			}
			got, err := store.GetJob(ctx, job.ID)
			if err != nil {
				t.Fatalf("GetJob error = %v", err)
			}
			if got.Status != tc.wantStatus || !got.ExitCode.Valid || got.ExitCode.Int64 != tc.wantExit || got.Result != tc.wantResult {
				t.Fatalf("got job (%q, valid=%v code=%d, %q), want (%q, valid=true code=%d, %q)",
					got.Status, got.ExitCode.Valid, got.ExitCode.Int64, got.Result,
					tc.wantStatus, tc.wantExit, tc.wantResult)
			}
			if polls.Load() < 2 {
				t.Fatalf("got %d polls, want >= 2", polls.Load())
			}
		})
	}
}

func TestSyncRemoteJobsHandlesUnconfiguredAndSSHErrors(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "sync.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	unconfigured, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "missing-host",
	})
	if err != nil {
		t.Fatalf("AddJob unconfigured error = %v", err)
	}
	unreachable, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "down-host",
	})
	if err != nil {
		t.Fatalf("AddJob unreachable error = %v", err)
	}

	ssh := &stubSSHRunner{
		handler: func(_ string, _ []string, _ []byte) ([]byte, error) {
			return nil, context.DeadlineExceeded
		},
	}
	cfg := runner.Config{
		Hosts: map[string]runner.HostConfig{
			"down-host": {Name: "down-host", SSH: "bot@down.local"},
		},
	}
	jobs := []runner.Job{unconfigured, unreachable}
	problems, err := runner.SyncRemoteJobs(ctx, store, cfg, ssh, jobs)
	if err != nil {
		t.Fatalf("SyncRemoteJobs error = %v", err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "remote_poll_error=") {
		t.Fatalf("got problems %v, want 1 remote_poll_error", problems)
	}
	gotUnconfigured, err := store.GetJob(ctx, unconfigured.ID)
	if err != nil {
		t.Fatalf("GetJob error = %v", err)
	}
	if gotUnconfigured.WaitReason != "" {
		t.Fatalf("got wait_reason %q for unconfigured host, want empty", gotUnconfigured.WaitReason)
	}
	if got := len(ssh.Calls()); got != 1 {
		t.Fatalf("got %d ssh calls, want 1", got)
	}
}
