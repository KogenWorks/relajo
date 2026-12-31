package runner_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestInstallClaudeAndAgyHooksForMessages(t *testing.T) {
	projectDir := t.TempDir()

	if err := runner.InstallClaudeHooks(projectDir, "/usr/local/bin/rel", "/tmp/rel.db"); err != nil {
		t.Fatalf("InstallClaudeHooks() error = %v", err)
	}
	if err := runner.InstallClaudeHooks(projectDir, "/usr/local/bin/rel", "/tmp/rel.db"); err != nil {
		t.Fatalf("second InstallClaudeHooks() error = %v", err)
	}
	claudeData, err := os.ReadFile(filepath.Join(projectDir, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	var claudeParsed map[string]any
	if err := json.Unmarshal(claudeData, &claudeParsed); err != nil {
		t.Fatalf("unmarshal claude settings error = %v", err)
	}
	claudeHooks := claudeParsed["hooks"].(map[string]any)
	for _, ev := range []string{"UserPromptSubmit", "PostToolUse", "PreToolUse", "PreCompact", "Stop"} {
		list, ok := claudeHooks[ev].([]any)
		if !ok || len(list) != 1 {
			t.Fatalf("claude hook %s len = %d, want 1", ev, len(list))
		}
	}
	if !strings.Contains(string(claudeData), "hook run user-prompt-submit") {
		t.Fatalf("claude settings missing user-prompt-submit hook: %s", string(claudeData))
	}

	agyDir := filepath.Join(projectDir, ".agents")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyDir, "hooks.json"), []byte(`{"existing":true,"hooks":{"PreInvocation":[{"hooks":[{"type":"command","command":"echo keep"}]}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runner.InstallAgyHooks(projectDir, "/usr/local/bin/rel", "/tmp/rel.db"); err != nil {
		t.Fatalf("InstallAgyHooks() error = %v", err)
	}
	if err := runner.InstallAgyHooks(projectDir, "/usr/local/bin/rel", "/tmp/rel.db"); err != nil {
		t.Fatalf("second InstallAgyHooks() error = %v", err)
	}
	agyData, err := os.ReadFile(filepath.Join(agyDir, "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var agyParsed map[string]any
	if err := json.Unmarshal(agyData, &agyParsed); err != nil {
		t.Fatalf("unmarshal agy hooks error = %v", err)
	}
	if _, ok := agyParsed["existing"]; !ok {
		t.Fatalf("existing key dropped from .agents/hooks.json: %s", string(agyData))
	}
	agyHooks := agyParsed["hooks"].(map[string]any)
	preList, ok := agyHooks["PreInvocation"].([]any)
	if !ok || len(preList) != 2 {
		t.Fatalf("agy PreInvocation len = %d, want 2: %s", len(preList), string(agyData))
	}
	stopList, ok := agyHooks["Stop"].([]any)
	if !ok || len(stopList) != 1 {
		t.Fatalf("agy Stop len = %d, want 1: %s", len(stopList), string(agyData))
	}
	if !strings.Contains(string(agyData), "hook run pre-invocation") || !strings.Contains(string(agyData), "hook run stop") {
		t.Fatalf("agy hooks missing expected commands: %s", string(agyData))
	}
}

func TestMessageStoreAndResolveTarget(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	if err := store.AddCapability(ctx, "dev", 1); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "sess-manual",
		Harness: runner.HarnessClaude,
	}); err != nil {
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "dev",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		SessionID:  "sess-manual",
	})
	if err != nil {
		t.Fatal(err)
	}

	sess, jobID, err := store.ResolveSessionTarget(ctx, job.ID)
	if err != nil {
		t.Fatalf("ResolveSessionTarget(job) error = %v", err)
	}
	if sess.ID != "sess-manual" || jobID != job.ID {
		t.Fatalf("got (%q, %q), want (sess-manual, %s)", sess.ID, jobID, job.ID)
	}

	msg, err := store.SendMessage(ctx, runner.DefaultNamespace, "sender-1", sess.ID, jobID, "message", "hello worker")
	if err != nil {
		t.Fatalf("SendMessage() error = %v", err)
	}
	if msg.DeliveredAt.Valid {
		t.Fatalf("new message delivered_at = %v, want null", msg.DeliveredAt)
	}

	first, err := store.TakeUndeliveredMessages(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].ID != msg.ID || first[0].SenderSessionID != "sender-1" {
		t.Fatalf("first TakeUndeliveredMessages = %+v, want [%s]", first, msg.ID)
	}
	second, err := store.TakeUndeliveredMessages(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("second TakeUndeliveredMessages = %+v, want empty", second)
	}
}

func TestWakeSessionForMessageWarmAndExpired(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	t.Run("warm idle session resumes", func(t *testing.T) {
		store := openTestStore(t)
		transcript := filepath.Join(t.TempDir(), "warm.jsonl")
		ts := now.Add(-15 * time.Minute).Format(time.RFC3339)
		if err := os.WriteFile(transcript, []byte(`{"type":"user","timestamp":"`+ts+`","message":{"content":"initial task"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sess := runner.Session{
			ID:         "warm-1",
			Harness:    runner.HarnessClaude,
			Transcript: transcript,
			State:      runner.StateIdle,
		}
		if err := store.UpsertSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		msg, err := store.SendMessage(ctx, runner.DefaultNamespace, "parent", sess.ID, "", "message", "check tests")
		if err != nil {
			t.Fatal(err)
		}
		fake := &stubWakeRunner{}
		if err := runner.WakeSessionForMessage(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, fake, sess, msg, now); err != nil {
			t.Fatalf("WakeSessionForMessage() error = %v", err)
		}
		calls := fake.Calls()
		if len(calls) != 1 {
			t.Fatalf("got %d resume calls, want 1", len(calls))
		}
		got := calls[0].Format()
		if !strings.Contains(got, "claude --print --resume warm-1") || !strings.Contains(got, "check tests") {
			t.Fatalf("unexpected resume cmd: %q", got)
		}
		msgs, err := store.ListMessages(ctx, sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(msgs) != 1 || !msgs[0].DeliveredAt.Valid {
			t.Fatalf("expected message marked delivered, got %+v", msgs)
		}
	})

	t.Run("warm working session waits for hook", func(t *testing.T) {
		store := openTestStore(t)
		transcript := filepath.Join(t.TempDir(), "working.jsonl")
		ts := now.Add(-1 * time.Minute).Format(time.RFC3339)
		if err := os.WriteFile(transcript, []byte(`{"type":"user","timestamp":"`+ts+`","message":{"content":"busy"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sess := runner.Session{
			ID:         "work-1",
			Harness:    runner.HarnessClaude,
			Transcript: transcript,
			State:      runner.StateWorking,
		}
		if err := store.UpsertSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		msg, err := store.SendMessage(ctx, runner.DefaultNamespace, "parent", sess.ID, "", "message", "hold on")
		if err != nil {
			t.Fatal(err)
		}
		fake := &stubWakeRunner{}
		if err := runner.WakeSessionForMessage(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, fake, sess, msg, now); err != nil {
			t.Fatalf("WakeSessionForMessage() error = %v", err)
		}
		if len(fake.Calls()) != 0 {
			t.Fatalf("got %d resume calls for working session, want 0", len(fake.Calls()))
		}
	})

	t.Run("expired cache starts fresh session with four fields", func(t *testing.T) {
		store := openTestStore(t)
		dir := t.TempDir()
		transcript := filepath.Join(dir, "old.jsonl")
		ts := now.Add(-65 * time.Minute).Format(time.RFC3339)
		if err := os.WriteFile(transcript, []byte(`{"type":"user","timestamp":"`+ts+`","message":{"content":"original goal"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sess := runner.Session{
			ID:          "old-1",
			Harness:     runner.HarnessClaude,
			Transcript:  transcript,
			Cwd:         dir,
			FirstPrompt: "original goal",
			State:       runner.StateIdle,
		}
		if err := store.UpsertSession(ctx, sess); err != nil {
			t.Fatal(err)
		}
		msg, err := store.SendMessage(ctx, runner.DefaultNamespace, "parent", sess.ID, "", "message", "new direction")
		if err != nil {
			t.Fatal(err)
		}
		fake := &stubWakeRunner{}
		if err := runner.WakeSessionForMessage(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, fake, sess, msg, now); err != nil {
			t.Fatalf("WakeSessionForMessage() error = %v", err)
		}
		calls := fake.Calls()
		if len(calls) != 1 {
			t.Fatalf("got %d calls, want 1", len(calls))
		}
		cmd := calls[0]
		joined := cmd.Format()
		if strings.Contains(joined, "--resume") {
			t.Fatalf("expired session must not be resumed, got %q", joined)
		}
		if cmd.Dir != dir {
			t.Fatalf("fresh cmd Dir = %q, want %q", cmd.Dir, dir)
		}
		for _, want := range []string{"original goal", dir, transcript, "new direction"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("fresh start cmd missing %q: %s", want, joined)
			}
		}
	})
}

func TestServerCheckRunningWorkersNotifiesParentOnce(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openTestStore(t)
	store.Now = func() time.Time { return now }

	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "parent-1",
		Harness: runner.HarnessClaude,
	}); err != nil {
		t.Fatal(err)
	}

	ts := now.Add(-1 * time.Minute).Format(time.RFC3339)
	stuckLines := []string{
		`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"fail"}}]}}`,
		`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"1","is_error":true,"content":"boom"}]}}`,
		`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"2","name":"Bash","input":{"command":"fail"}}]}}`,
		`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"2","is_error":true,"content":"boom"}]}}`,
		`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"3","name":"Bash","input":{"command":"fail"}}]}}`,
		`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"3","is_error":true,"content":"boom"}]}}`,
	}
	transcript := filepath.Join(t.TempDir(), "stuck.jsonl")
	if err := os.WriteFile(transcript, []byte(strings.Join(stuckLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:              "worker-1",
		Harness:         runner.HarnessClaude,
		Transcript:      transcript,
		ParentSessionID: "parent-1",
		StartedByRel:    true,
	}); err != nil {
		t.Fatal(err)
	}

	fake := &stubWakeRunner{}
	srv := &runner.Server{
		Store:      store,
		WakeRunner: fake,
	}

	if err := srv.CheckRunningWorkers(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := srv.CheckRunningWorkers(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := srv.CheckRunningWorkers(ctx); err != nil {
		t.Fatal(err)
	}

	if len(fake.Calls()) != 0 {
		t.Fatalf("stuck check must not wake/message worker, got %d calls", len(fake.Calls()))
	}
	parentMsgs, err := store.ListMessages(ctx, "parent-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(parentMsgs) != 1 {
		t.Fatalf("parent messages = %d, want 1: %+v", len(parentMsgs), parentMsgs)
	}
	body := parentMsgs[0].Body
	if !strings.Contains(body, "worker-1") || !strings.Contains(body, "stuck") || !strings.Contains(body, "last action: Bash") {
		t.Fatalf("unexpected stuck message body: %q", body)
	}
	workerMsgs, err := store.ListMessages(ctx, "worker-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(workerMsgs) != 0 {
		t.Fatalf("worker messages = %d, want 0", len(workerMsgs))
	}
}

func TestServerCheckRunningWorkersInspectsOnlyActiveChildren(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		age        time.Duration
		jobRunning bool
		want       bool
	}{
		{name: "recent child", age: time.Hour, want: true},
		{name: "historical child", age: 30 * 24 * time.Hour, want: false},
		{name: "historical child with unfinished job", age: 30 * 24 * time.Hour, jobRunning: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			store.Now = func() time.Time { return now.Add(-tc.age) }
			jobID := ""
			if tc.jobRunning {
				if err := store.AddCapability(ctx, "sh", 1); err != nil {
					t.Fatal(err)
				}
				job, err := store.AddJob(ctx, runner.AddJobParams{Capability: "sh", Command: []string{"true"}, Cwd: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				jobID = job.ID
			}
			transcript := filepath.Join(t.TempDir(), "child.jsonl")
			if err := os.WriteFile(transcript, []byte(`{"type":"assistant"}`+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := store.UpsertSession(ctx, runner.Session{
				ID:              "child",
				Harness:         runner.HarnessClaude,
				Transcript:      transcript,
				ParentSessionID: "parent",
				JobID:           jobID,
			}); err != nil {
				t.Fatal(err)
			}
			store.Now = func() time.Time { return now }
			srv := &runner.Server{Store: store, WakeRunner: &stubWakeRunner{}}
			if err := srv.CheckRunningWorkers(ctx); err != nil {
				t.Fatal(err)
			}
			sess, err := store.GetSession(ctx, "child")
			if err != nil {
				t.Fatal(err)
			}
			if got := sess.LastCheckedAt != 0; got != tc.want {
				t.Fatalf("checked got %v want %v", got, tc.want)
			}
		})
	}
}
