package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestProcessWakesReportsChildOfEndedJobOnce(t *testing.T) {
	cases := []struct {
		name     string
		exitCode int
	}{
		{name: "finished", exitCode: 0},
		{name: "failed", exitCode: 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openTestStore(t)
			if err := store.AddCapability(ctx, "work", 1); err != nil {
				t.Fatal(err)
			}
			job, err := store.AddJob(ctx, runner.AddJobParams{Capability: "work", Command: []string{"true"}, Cwd: t.TempDir(), ParentSessionID: "parent-1"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.ClaimNextJob(ctx, time.Minute); err != nil {
				t.Fatal(err)
			}
			addChildSession(t, store, job.ID)
			summarizeChild(t, store, "manual")
			if err := store.FinishJob(ctx, job.ID, tc.exitCode, "done"); err != nil {
				t.Fatal(err)
			}

			server := &runner.Server{Store: store, WakeRunner: &recordingResumeRunner{}}
			for range 2 {
				if err := server.ProcessWakes(ctx); err != nil {
					t.Fatal(err)
				}
			}
			messages, err := store.TakeUndeliveredMessages(ctx, "parent-1")
			if err != nil || len(messages) != 1 {
				t.Fatalf("parent messages after wake: got %d err=%v, want 1", len(messages), err)
			}
			if strings.Contains(messages[0].Body, "outcome=running") {
				t.Fatalf("report: got %q, want a terminal outcome", messages[0].Body)
			}

			summarizeChild(t, store, "exit")
			messages, err = store.TakeUndeliveredMessages(ctx, "parent-1")
			if err != nil || len(messages) != 0 {
				t.Fatalf("parent messages after later pass: got %d err=%v, want 0", len(messages), err)
			}
		})
	}
}

func TestProcessWakesDoesNotReportTrivialChild(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "work", 1); err != nil {
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{Capability: "work", Command: []string{"true"}, Cwd: t.TempDir(), ParentSessionID: "parent-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimNextJob(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "child.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"user","message":{"content":"hello"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	child := runner.Session{
		ID:              "child-1",
		Harness:         runner.HarnessClaude,
		ParentSessionID: "parent-1",
		JobID:           job.ID,
		Transcript:      transcript,
		RuntimeState:    runner.RuntimeIdle,
	}
	if err := store.UpsertSession(ctx, child); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishJob(ctx, job.ID, 0, "done"); err != nil {
		t.Fatal(err)
	}

	server := &runner.Server{Store: store, WakeRunner: &recordingResumeRunner{}}
	if err := server.ProcessWakes(ctx); err != nil {
		t.Fatal(err)
	}
	messages, err := store.TakeUndeliveredMessages(ctx, "parent-1")
	if err != nil || len(messages) != 0 {
		t.Fatalf("parent messages for trivial child: got %d err=%v, want 0", len(messages), err)
	}
}
