package runner_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

const (
	finishBetweenFallbackLooks = 1800 * time.Millisecond
	wokenBeforeNextFallback    = 1500 * time.Millisecond
)

func TestJobWaitWakesPromptlyOnFinish(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "wait.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob error = %v", err)
	}
	if _, err := store.ClaimJobForHost(ctx, job.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost error = %v", err)
	}

	finishedAt := make(chan time.Time, 1)
	go func() {
		time.Sleep(finishBetweenFallbackLooks)
		finishedAt <- time.Now()
		_ = store.FinishJob(ctx, job.ID, 0, "done-fast")
	}()

	wait := runner.JobWait{
		Store:   store,
		IDs:     []string{job.ID},
		Timeout: 5 * time.Second,
	}
	out, err := wait.Run(ctx)
	returnedAt := time.Now()
	if err != nil {
		t.Fatalf("JobWait.Run error = %v", err)
	}
	if !strings.Contains(out, "status=finished") || !strings.Contains(out, "done-fast") {
		t.Fatalf("got output %q, want finished with done-fast", out)
	}
	if elapsed := returnedAt.Sub(<-finishedAt); elapsed > wokenBeforeNextFallback {
		t.Fatalf("wait took %s after finish, want <= %s", elapsed, wokenBeforeNextFallback)
	}
}

func TestJobWaitWakesPromptlyAcrossStores(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "cross.db")
	serverStore, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore server error = %v", err)
	}
	t.Cleanup(func() { _ = serverStore.Close() })
	waitStore, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore wait error = %v", err)
	}
	t.Cleanup(func() { _ = waitStore.Close() })

	ctx := t.Context()
	if err := serverStore.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	job, err := serverStore.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob error = %v", err)
	}
	if _, err := serverStore.ClaimJobForHost(ctx, job.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost error = %v", err)
	}

	finishedAt := make(chan time.Time, 1)
	go func() {
		time.Sleep(finishBetweenFallbackLooks)
		finishedAt <- time.Now()
		_ = serverStore.FinishJob(ctx, job.ID, 0, "done-cross-process")
	}()

	wait := runner.JobWait{
		Store:   waitStore,
		IDs:     []string{job.ID},
		Timeout: 5 * time.Second,
	}
	out, err := wait.Run(ctx)
	returnedAt := time.Now()
	if err != nil {
		t.Fatalf("JobWait.Run error = %v", err)
	}
	if !strings.Contains(out, "status=finished") || !strings.Contains(out, "done-cross-process") {
		t.Fatalf("got output %q, want finished with done-cross-process", out)
	}
	if elapsed := returnedAt.Sub(<-finishedAt); elapsed > wokenBeforeNextFallback {
		t.Fatalf("wait took %s after cross-store finish, want <= %s", elapsed, wokenBeforeNextFallback)
	}
}

func TestJobWaitDoesNotReapOrPollRemoteHosts(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "no-reap.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	localJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob local error = %v", err)
	}
	if _, err := store.ClaimJobForHost(ctx, localJob.ID, "local", time.Minute, ""); err != nil {
		t.Fatalf("ClaimJobForHost error = %v", err)
	}
	expired := time.Now().Add(-10 * time.Minute).Unix()
	if _, err := store.DB.ExecContext(ctx, `UPDATE jobs SET lease_expires_at = ? WHERE id = ?`, expired, localJob.ID); err != nil {
		t.Fatalf("expire lease error = %v", err)
	}

	remoteJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "unconfigured-host",
	})
	if err != nil {
		t.Fatalf("AddJob remote error = %v", err)
	}

	wait := runner.JobWait{
		Store:   store,
		IDs:     []string{localJob.ID, remoteJob.ID},
		Timeout: 350 * time.Millisecond,
	}
	out, err := wait.Run(ctx)
	if !errors.Is(err, runner.ErrWaitTimedOut) {
		t.Fatalf("JobWait.Run error = %v, want %v", err, runner.ErrWaitTimedOut)
	}
	if !strings.Contains(out, "timed out after 350ms") {
		t.Fatalf("got output %q, want timeout summary", out)
	}

	gotLocal, err := store.GetJob(ctx, localJob.ID)
	if err != nil {
		t.Fatalf("GetJob local error = %v", err)
	}
	if gotLocal.Status != runner.JobStatusRunning {
		t.Fatalf("local job status = %q, want %q (wait must not reap expired leases)", gotLocal.Status, runner.JobStatusRunning)
	}

	gotRemote, err := store.GetJob(ctx, remoteJob.ID)
	if err != nil {
		t.Fatalf("GetJob remote error = %v", err)
	}
	if gotRemote.WaitReason != "" {
		t.Fatalf("remote job wait_reason = %q, want empty (wait must not poll remote hosts)", gotRemote.WaitReason)
	}
}

func TestJobWaitReportsEachJobAsItEnds(t *testing.T) {
	t.Parallel()
	store, err := runner.OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "stream.db"))
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	var ids []string
	for range 2 {
		job, err := store.AddJob(ctx, runner.AddJobParams{
			Namespace:  runner.DefaultNamespace,
			Capability: "default",
			Command:    []string{"true"},
			Cwd:        t.TempDir(),
		})
		if err != nil {
			t.Fatalf("AddJob error = %v", err)
		}
		if _, err := store.ClaimJobForHost(ctx, job.ID, "local", time.Minute, ""); err != nil {
			t.Fatalf("ClaimJobForHost error = %v", err)
		}
		ids = append(ids, job.ID)
	}
	if err := store.FinishJob(ctx, ids[1], 0, "answer-second"); err != nil {
		t.Fatalf("FinishJob second error = %v", err)
	}

	var reports []string
	wait := runner.JobWait{
		Store:   store,
		IDs:     ids,
		Timeout: 5 * time.Second,
		OnEnd: func(report string) error {
			reports = append(reports, report)
			if len(reports) == 1 {
				return store.FinishJob(ctx, ids[0], 0, "answer-first")
			}
			return nil
		},
	}
	out, err := wait.Run(ctx)
	if err != nil {
		t.Fatalf("JobWait.Run error = %v", err)
	}
	if out != "" {
		t.Fatalf("got final output %q, want empty", out)
	}
	if len(reports) != 2 || !strings.Contains(reports[0], "answer-second") || !strings.Contains(reports[1], "answer-first") {
		t.Fatalf("got reports %q, want answer-second then answer-first", reports)
	}
}
