package runner

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestServerConcurrentJobCompletionsPersistAllResults(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relajo.db")
	store, err := OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()
	if err := store.AddCapability(ctx, "worker", 8); err != nil {
		t.Fatalf("add capability: %v", err)
	}

	gate := filepath.Join(dir, "go")
	specs := []struct {
		name     string
		exitCode int
		output   string
		status   string
	}{
		{name: "ok-one", exitCode: 0, output: "done-1", status: JobStatusFinished},
		{name: "ok-two", exitCode: 0, output: "done-2", status: JobStatusFinished},
		{name: "fail-two", exitCode: 2, output: "err-2", status: JobStatusFailed},
		{name: "ok-three", exitCode: 0, output: "done-3", status: JobStatusFinished},
		{name: "fail-five", exitCode: 5, output: "err-5", status: JobStatusFailed},
		{name: "fail-seven", exitCode: 7, output: "err-7", status: JobStatusFailed},
	}

	jobIDs := make([]string, len(specs))
	for i, sp := range specs {
		ready := filepath.Join(dir, fmt.Sprintf("ready-%d", i))
		script := fmt.Sprintf("touch %q; while [ ! -f %q ]; do sleep 0.01; done; printf '%%s\\n' %q; exit %d", ready, gate, sp.output, sp.exitCode)
		job, err := store.AddJob(ctx, AddJobParams{
			Capability: "worker",
			Command:    []string{"/bin/sh", "-c", script},
			Cwd:        dir,
		})
		if err != nil {
			t.Fatalf("add job %s: %v", sp.name, err)
		}
		jobIDs[i] = job.ID
	}

	var logBuf bytes.Buffer
	var logMu sync.Mutex
	logger := log.New(&lockedWriter{mu: &logMu, buf: &logBuf}, "", 0)

	srv := &Server{
		Store:        store,
		Host:         "local",
		PollInterval: 20 * time.Millisecond,
		Logger:       logger,
	}

	runCtx, cancel := context.WithCancel(ctx)
	runErr := make(chan error, 1)
	go func() {
		runErr <- srv.Run(runCtx)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for i := range specs {
		ready := filepath.Join(dir, fmt.Sprintf("ready-%d", i))
		for {
			if _, err := os.Stat(ready); err == nil {
				break
			}
			if time.Now().After(deadline) {
				cancel()
				t.Fatalf("job %d did not start before deadline", i)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	if err := os.WriteFile(gate, []byte("go"), 0o644); err != nil {
		cancel()
		t.Fatalf("release gate: %v", err)
	}

	for i, sp := range specs {
		id := jobIDs[i]
		for {
			job, err := store.GetJob(ctx, id)
			if err != nil {
				cancel()
				t.Fatalf("get job %s: %v", id, err)
			}
			if job.Status == JobStatusFinished || job.Status == JobStatusFailed {
				if job.Status != sp.status {
					t.Errorf("job %s status: got %q, want %q", sp.name, job.Status, sp.status)
				}
				if !job.ExitCode.Valid || int(job.ExitCode.Int64) != sp.exitCode {
					t.Errorf("job %s exit code: got %v, want %d", sp.name, job.ExitCode, sp.exitCode)
				}
				if !strings.Contains(job.Result, sp.output) {
					t.Errorf("job %s result: got %q, want substring %q", sp.name, job.Result, sp.output)
				}
				break
			}
			if time.Now().After(deadline) {
				cancel()
				t.Fatalf("job %s still %s after deadline", sp.name, job.Status)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	select {
	case err := <-runErr:
		t.Fatalf("server exited unexpectedly: got %v, want still running", err)
	default:
	}

	cancel()
	if err := <-runErr; err != nil {
		t.Fatalf("server shutdown error: got %v, want nil", err)
	}

	logMu.Lock()
	logged := logBuf.String()
	logMu.Unlock()
	if strings.Contains(logged, "SQLITE_BUSY") || strings.Contains(logged, "database is locked") {
		t.Fatalf("unexpected lock error in server logs: %s", logged)
	}
	if strings.Contains(logged, "reaped") {
		t.Fatalf("unexpected reaped job in server logs: %s", logged)
	}
}

func TestStoreFinishJobRetriesAfterExternalLock(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relajo.db")
	store, err := OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()
	if err := store.AddCapability(ctx, "worker", 1); err != nil {
		t.Fatalf("add capability: %v", err)
	}
	job, err := store.AddJob(ctx, AddJobParams{
		Capability: "worker",
		Command:    []string{"/bin/true"},
		Cwd:        dir,
	})
	if err != nil {
		t.Fatalf("add job: %v", err)
	}
	if _, err := store.ClaimJob(ctx, job.ID, time.Minute, ""); err != nil {
		t.Fatalf("claim job: %v", err)
	}

	locker, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_txlock=immediate", dbPath))
	if err != nil {
		t.Fatalf("open locker: %v", err)
	}
	t.Cleanup(func() { _ = locker.Close() })

	tx, err := locker.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET wait_reason = 'external' WHERE id = ?`, job.ID); err != nil {
		_ = tx.Rollback()
		t.Fatalf("acquire write lock: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- store.FinishJob(ctx, job.ID, 3, "recovered")
	}()

	time.Sleep(100 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit lock tx: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("FinishJob error: got %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("FinishJob timed out waiting for lock release")
	}

	got, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if got.Status != JobStatusFailed {
		t.Fatalf("status: got %q, want %q", got.Status, JobStatusFailed)
	}
	if !got.ExitCode.Valid || got.ExitCode.Int64 != 3 {
		t.Fatalf("exit code: got %v, want 3", got.ExitCode)
	}
	if got.Result != "recovered" {
		t.Fatalf("result: got %q, want %q", got.Result, "recovered")
	}
}

func TestServerStaysAliveOnTransientSQLiteBusy(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relajo.db")
	store, err := OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if _, err := store.DB.Exec(`PRAGMA busy_timeout=1`); err != nil {
		t.Fatalf("set short busy timeout: %v", err)
	}

	ctx := context.Background()
	locker, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_txlock=immediate", dbPath))
	if err != nil {
		t.Fatalf("open locker: %v", err)
	}
	t.Cleanup(func() { _ = locker.Close() })

	tx, err := locker.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin lock tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO hosts (name, updated_at) VALUES ('lock-holder', 1)`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("acquire lock: %v", err)
	}

	var probeErr error
	_, probeErr = store.DB.ExecContext(ctx, `INSERT INTO hosts (name, updated_at) VALUES ('probe', 1)`)
	if !IsSQLiteBusyError(probeErr) {
		_ = tx.Rollback()
		t.Fatalf("expected SQLITE_BUSY from probe, got %v", probeErr)
	}

	var logBuf bytes.Buffer
	var logMu sync.Mutex
	srv := &Server{
		Store:        store,
		Host:         "local",
		PollInterval: 20 * time.Millisecond,
		Logger:       log.New(&lockedWriter{mu: &logMu, buf: &logBuf}, "", 0),
	}

	runCtx, cancel := context.WithCancel(ctx)
	failed := make(chan error, 1)
	go srv.pollInBackground(runCtx, failed, func(callCtx context.Context) error {
		_, err := store.DB.ExecContext(callCtx, `INSERT INTO hosts (name, updated_at) VALUES ('poll', 1)`)
		return err
	})

	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-failed:
		_ = tx.Rollback()
		t.Fatalf("pollInBackground exited on transient lock: got %v, want alive", err)
	default:
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("commit lock tx: %v", err)
	}

	cancel()
	if !errors.Is(runCtx.Err(), context.Canceled) {
		t.Fatalf("expected canceled context, got %v", runCtx.Err())
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}
