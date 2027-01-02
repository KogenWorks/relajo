package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadRecentTurnsPerHarness(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		harness string
		lines   []string
	}{
		{"claude", HarnessClaude, []string{
			`{"type":"user","message":{"content":"ask"}}`,
			`{"type":"user","isMeta":true,"message":{"content":"meta"}}`,
			`{"type":"assistant","message":{"content":[{"type":"text","text":"answer"}]}}`,
		}},
		{"codex", HarnessCodex, []string{
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"environment"}]}}`,
			`{"type":"event_msg","payload":{"type":"user_message","message":"ask"}}`,
			`{"type":"event_msg","payload":{"type":"agent_message","message":"answer"}}`,
		}},
		{"agy", HarnessAgy, []string{
			`{"source":"USER_EXPLICIT","type":"USER_INPUT","content":"<USER_REQUEST>\nask\n</USER_REQUEST>"}`,
			`{"source":"MODEL","type":"PLANNER_RESPONSE","content":"answer"}`,
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatalf("WriteFile: got %v, want nil", err)
			}
			turns, err := readRecentTurns(tc.harness, path, 5)
			if err != nil {
				t.Fatalf("readRecentTurns: got %v, want nil", err)
			}
			var got []string
			for _, turn := range turns {
				got = append(got, turn.role+":"+turn.text)
			}
			if joined := strings.Join(got, "|"); joined != "user:ask|assistant:answer" {
				t.Errorf("turns: got %q, want %q", joined, "user:ask|assistant:answer")
			}
		})
	}
}

func TestRenderTailStaysWithinCapForManyLongTurns(t *testing.T) {
	t.Parallel()
	turns := make([]tailTurn, 40)
	for i := range turns {
		turns[i] = tailTurn{role: roleUser, text: strings.Repeat("é", 3000)}
	}
	got := renderTail(Session{ID: "s", Harness: HarnessClaude}, turns, 40)
	if len(got)+1 > TailMaxBytes {
		t.Errorf("size: got %d bytes, want at most %d", len(got)+1, TailMaxBytes)
	}
	if want := "showing 12 of 40 requested"; !strings.Contains(got, want) {
		t.Errorf("notice: got %q, want %q", got, want)
	}
}
