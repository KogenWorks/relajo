package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanTranscriptCountsAcrossScans(t *testing.T) {
	const (
		prompt     = `{"type":"user","message":{"role":"user","content":"fix it"}}` + "\n"
		compaction = `{"type":"system","subtype":"compact_boundary","timestamp":"2026-01-02T03:04:05Z"}` + "\n"
	)
	store, err := OpenStore(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	steps := []struct {
		name            string
		content         string
		wantCompactions int
		wantUserTurns   int
	}{
		{name: "first scan", content: prompt + compaction, wantCompactions: 1, wantUserTurns: 1},
		{name: "unchanged", content: prompt + compaction, wantCompactions: 1, wantUserTurns: 1},
		{name: "unterminated line counts", content: prompt + compaction + strings.TrimSuffix(compaction, "\n"), wantCompactions: 2, wantUserTurns: 1},
		{name: "terminated line counts once", content: prompt + compaction + compaction + prompt, wantCompactions: 2, wantUserTurns: 2},
		{name: "rewritten transcript starts over", content: prompt + prompt + prompt + prompt + prompt + prompt, wantCompactions: 0, wantUserTurns: 6},
		{name: "shortened transcript starts over", content: compaction, wantCompactions: 1, wantUserTurns: 0},
	}
	for _, step := range steps {
		if err := os.WriteFile(path, []byte(step.content), 0o644); err != nil {
			t.Fatalf("%s: write: got %v, want nil", step.name, err)
		}
		got, err := store.scanTranscript(context.Background(), HarnessClaude, path)
		if err != nil {
			t.Fatalf("%s: scanTranscript: got %v, want nil", step.name, err)
		}
		if got.Compactions != step.wantCompactions || got.UserTurns != step.wantUserTurns {
			t.Fatalf("%s: got %d compactions and %d user turns, want %d and %d", step.name, got.Compactions, got.UserTurns, step.wantCompactions, step.wantUserTurns)
		}
	}
}

func TestSessionRoleFindsEntrypointBeforeLongTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	filler := `{"type":"assistant","text":"` + strings.Repeat("x", 1000) + `"}` + "\n"
	content := strings.Repeat(filler, transcriptHeadLines) + `{"entrypoint":"sdk-cli"}` + "\n" + strings.Repeat(filler, 200)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: got %v, want nil", err)
	}
	got, err := SessionRole(HookInput{TranscriptPath: path}, OriginSignals{})
	if err != nil {
		t.Fatalf("SessionRole: got %v, want nil", err)
	}
	if got != RoleWorker {
		t.Fatalf("role: got %q, want %q", got, RoleWorker)
	}
}
