package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestAntigravityHooksCountCheckpointsAndTurnsOnce(t *testing.T) {
	const userInput = `{"source":"USER_EXPLICIT","type":"USER_INPUT","content":"go"}` + "\n"
	const checkpoint = `{"source":"SYSTEM","type":"CHECKPOINT","content":"{{ CHECKPOINT 0 }}"}` + "\n"
	cases := []struct {
		name            string
		transcript      string
		wantTurns       int
		wantCompactions int
	}{
		{"no checkpoint", userInput, 1, 0},
		{"one checkpoint", userInput + checkpoint + userInput, 2, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := runner.OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(path, []byte(tc.transcript), 0o644); err != nil {
				t.Fatal(err)
			}
			in := runner.HookInput{SessionID: "agy-1", Harness: runner.HarnessAgy, TranscriptPath: path}
			for range 3 {
				if err := runner.RecordHookSessionActivity(ctx, store, in, "", true, false); err != nil {
					t.Fatal(err)
				}
				if err := runner.HandleStop(ctx, store, in); err != nil {
					t.Fatal(err)
				}
			}
			got, err := store.GetSession(ctx, "agy-1")
			if err != nil {
				t.Fatal(err)
			}
			if got.UserTurnCount != tc.wantTurns || got.CompactionCount != tc.wantCompactions {
				t.Fatalf("got turns=%d compactions=%d, want turns=%d compactions=%d", got.UserTurnCount, got.CompactionCount, tc.wantTurns, tc.wantCompactions)
			}
		})
	}
}
