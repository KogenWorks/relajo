package runner_test

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestBusyFallbackAfterDeadSocketIsNotAFailedAttempt(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	sess := runner.Session{
		ID:           "receiver",
		Harness:      runner.HarnessClaude,
		Model:        "stub-model",
		PeerSocket:   filepath.Join(t.TempDir(), "gone"),
		RuntimeState: runner.RuntimeBusy,
	}
	if err := store.UpsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	resume := &stubWakeRunner{}
	res, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
		Target: sess.ID, Body: "hello", Wake: true, WakeRunner: resume,
		Logger: log.New(io.Discard, "", 0), Now: store.Now(),
	})
	if err != nil {
		t.Fatalf("got %v, want nil", err)
	}
	if res.Wake.Delivered || len(resume.Calls()) != 0 {
		t.Fatalf("got delivered=%t and %d resumes, want deferred with none", res.Wake.Delivered, len(resume.Calls()))
	}
	var failures int
	if err := store.DB.QueryRowContext(ctx, `SELECT wake_failures FROM messages WHERE id = ?`, res.Message.ID).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if failures != 0 {
		t.Fatalf("got %d failed wake attempts, want 0 for a deferred message", failures)
	}
}
