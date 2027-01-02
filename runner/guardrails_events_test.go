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

func int64Ptr(v int64) *int64 { return &v }

func float64Ptr(v float64) *float64 { return &v }

func openEventsTestStore(t *testing.T, now time.Time) *runner.Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStoreOnCurrentSchemaCopy() error = %v", err)
	}
	store.Now = func() time.Time { return now }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestTokenUsageNullablePersistence(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openEventsTestStore(t, now)
	ctx := context.Background()

	if err := store.UpsertSession(ctx, runner.Session{
		ID:        "sess-partial",
		Namespace: "alpha",
		Harness:   runner.HarnessClaude,
		CreatedAt: now.Unix(),
	}); err != nil {
		t.Fatalf("UpsertSession() error = %v", err)
	}
	if err := store.RecordSessionUsage(ctx, "sess-partial", runner.TokenUsage{
		InputTokens:     int64Ptr(1200),
		OutputTokens:    int64Ptr(0),
		CacheReadTokens: int64Ptr(800),
	}); err != nil {
		t.Fatalf("RecordSessionUsage() error = %v", err)
	}

	gotSess, err := store.GetSessionUsage(ctx, "sess-partial")
	if err != nil {
		t.Fatalf("GetSessionUsage() error = %v", err)
	}
	if gotSess.InputTokens == nil || *gotSess.InputTokens != 1200 {
		t.Fatalf("InputTokens = %v, want 1200", gotSess.InputTokens)
	}
	if gotSess.OutputTokens == nil || *gotSess.OutputTokens != 0 {
		t.Fatalf("OutputTokens = %v, want explicit 0", gotSess.OutputTokens)
	}
	if gotSess.CacheReadTokens == nil || *gotSess.CacheReadTokens != 800 {
		t.Fatalf("CacheReadTokens = %v, want 800", gotSess.CacheReadTokens)
	}
	if gotSess.CacheWriteTokens != nil || gotSess.ReasoningTokens != nil || gotSess.CostUSD != nil {
		t.Fatalf("expected unreported fields nil, got %+v", gotSess)
	}

	if err := store.AddCapability(ctx, "shell", 2); err != nil {
		t.Fatalf("AddCapability() error = %v", err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  "alpha",
		Capability: "shell",
		Command:    []string{"echo", "hi"},
		Cwd:        t.TempDir(),
		Tier:       "fast",
	})
	if err != nil {
		t.Fatalf("AddJob() error = %v", err)
	}
	if err := store.RecordJobUsage(ctx, job.ID, runner.TokenUsage{
		InputTokens:     int64Ptr(300),
		ReasoningTokens: int64Ptr(90),
		CostUSD:         float64Ptr(0.015),
	}); err != nil {
		t.Fatalf("RecordJobUsage() error = %v", err)
	}

	gotJob, err := store.GetJobUsage(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJobUsage() error = %v", err)
	}
	if gotJob.InputTokens == nil || *gotJob.InputTokens != 300 {
		t.Fatalf("job InputTokens = %v, want 300", gotJob.InputTokens)
	}
	if gotJob.ReasoningTokens == nil || *gotJob.ReasoningTokens != 90 {
		t.Fatalf("job ReasoningTokens = %v, want 90", gotJob.ReasoningTokens)
	}
	if gotJob.CostUSD == nil || *gotJob.CostUSD != 0.015 {
		t.Fatalf("job CostUSD = %v, want 0.015", gotJob.CostUSD)
	}
	if gotJob.OutputTokens != nil || gotJob.CacheReadTokens != nil || gotJob.CacheWriteTokens != nil {
		t.Fatalf("expected unreported job fields nil, got %+v", gotJob)
	}
}

func TestParseHarnessUsageLine(t *testing.T) {
	cases := []struct {
		name    string
		harness string
		line    string
		wantOK  bool
		check   func(t *testing.T, u runner.TokenUsage)
	}{
		{
			name:    "claude result with cache and cost",
			harness: runner.HarnessClaude,
			line:    `{"type":"result","total_cost_usd":0.123,"usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":2000,"cache_creation_input_tokens":300}}`,
			wantOK:  true,
			check: func(t *testing.T, u runner.TokenUsage) {
				t.Helper()
				if u.InputTokens == nil || *u.InputTokens != 100 {
					t.Fatalf("InputTokens = %v, want 100", u.InputTokens)
				}
				if u.OutputTokens == nil || *u.OutputTokens != 50 {
					t.Fatalf("OutputTokens = %v, want 50", u.OutputTokens)
				}
				if u.CacheReadTokens == nil || *u.CacheReadTokens != 2000 {
					t.Fatalf("CacheReadTokens = %v, want 2000", u.CacheReadTokens)
				}
				if u.CacheWriteTokens == nil || *u.CacheWriteTokens != 300 {
					t.Fatalf("CacheWriteTokens = %v, want 300", u.CacheWriteTokens)
				}
				if u.ReasoningTokens != nil {
					t.Fatalf("ReasoningTokens = %v, want nil", u.ReasoningTokens)
				}
				if u.CostUSD == nil || *u.CostUSD != 0.123 {
					t.Fatalf("CostUSD = %v, want 0.123", u.CostUSD)
				}
			},
		},
		{
			name:    "codex turn completed with reasoning and cached input",
			harness: runner.HarnessCodex,
			line:    `{"type":"turn.completed","usage":{"input_tokens":400,"cached_input_tokens":150,"output_tokens":80,"reasoning_tokens":25}}`,
			wantOK:  true,
			check: func(t *testing.T, u runner.TokenUsage) {
				t.Helper()
				if u.InputTokens == nil || *u.InputTokens != 400 {
					t.Fatalf("InputTokens = %v, want 400", u.InputTokens)
				}
				if u.CacheReadTokens == nil || *u.CacheReadTokens != 150 {
					t.Fatalf("CacheReadTokens = %v, want 150", u.CacheReadTokens)
				}
				if u.ReasoningTokens == nil || *u.ReasoningTokens != 25 {
					t.Fatalf("ReasoningTokens = %v, want 25", u.ReasoningTokens)
				}
				if u.CacheWriteTokens != nil || u.CostUSD != nil {
					t.Fatalf("expected unreported fields nil, got %+v", u)
				}
			},
		},
		{
			name:    "non json line ignored",
			harness: runner.HarnessClaude,
			line:    "plain stdout text",
			wantOK:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, ok := runner.ParseHarnessUsageLine(tc.harness, tc.line)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantOK && tc.check != nil {
				tc.check(t, u)
			}
		})
	}
}

func TestPreToolGuardrailsAndOverrides(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		role     string
		cmd      string
		wantDeny bool
		wantRule string
	}{
		{"git push --force denied", "worker", "git push --force origin main", true, runner.GuardRuleForcePush},
		{"git push -f denied", "worker", "git push -f origin main", true, runner.GuardRuleForcePush},
		{"git push force-with-lease denied", "worker", "git push --force-with-lease origin feature", true, runner.GuardRuleForcePush},
		{"git push plus refspec denied", "worker", "git push origin +main", true, runner.GuardRuleHistoryRewritePush},
		{"git push mirror denied", "worker", "git push --mirror origin", true, runner.GuardRuleHistoryRewritePush},
		{"gh repo delete denied", "worker", "gh repo delete org/repo --yes", true, runner.GuardRuleRepoDelete},
		{"glab repo delete denied", "coordinator", "glab repo delete org/repo # direct", true, runner.GuardRuleRepoDelete},
		{"gh repo edit public denied", "worker", "gh repo edit org/repo --visibility public", true, runner.GuardRuleRepoVisibilityPub},
		{"gh repo edit public equals denied", "worker", "gh repo edit org/repo --visibility=public", true, runner.GuardRuleRepoVisibilityPub},
		{"glab repo update public denied", "worker", "glab repo update org/repo --visibility public", true, runner.GuardRuleRepoVisibilityPub},
		{"normal git push allowed", "worker", "git push origin feature-branch", false, ""},
		{"repo edit private allowed", "worker", "gh repo edit org/repo --visibility private", false, ""},
		{"worker long sleep seconds denied", "worker", "sleep 60", true, runner.GuardRuleWorkerSleepLoop},
		{"worker long sleep minutes denied", "worker", "sleep 2m", true, runner.GuardRuleWorkerSleepLoop},
		{"worker while sleep poll denied", "worker", "while true; do echo wait; sleep 2; done", true, runner.GuardRuleWorkerSleepLoop},
		{"worker until sleep poll denied", "worker", "until test -f done; do sleep 5; done", true, runner.GuardRuleWorkerSleepLoop},
		{"worker short sleep allowed", "worker", "sleep 1", false, ""},
		{"interactive long sleep denied", "", "sleep 60", true, runner.GuardRuleWorkerSleepLoop},
		{"coordinator long sleep denied with direct tag", "coordinator", "sleep 60 # direct", true, runner.GuardRuleWorkerSleepLoop},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openEventsTestStore(t, now)
			ctx := context.Background()
			in := runner.HookInput{
				SessionID: "sess-g",
				Harness:   runner.HarnessClaude,
				ToolName:  "Bash",
				ToolInput: map[string]any{"command": tc.cmd},
			}
			out, err := runner.HandlePreToolUseWithStore(ctx, store, in, tc.role, "ns-guard")
			if err != nil {
				t.Fatalf("HandlePreToolUseWithStore() error = %v", err)
			}
			events, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventGuardDenial})
			if err != nil {
				t.Fatalf("ListEvents() error = %v", err)
			}
			if !tc.wantDeny {
				if len(out) != 0 {
					t.Fatalf("got deny output %q, want allow", string(out))
				}
				if len(events) != 0 {
					t.Fatalf("got %d guard_denial events, want 0", len(events))
				}
				return
			}
			if len(out) == 0 {
				t.Fatalf("got allow, want deny for rule %q", tc.wantRule)
			}
			var parsed struct {
				HookSpecificOutput struct {
					PermissionDecision string `json:"permissionDecision"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out, &parsed); err != nil {
				t.Fatalf("unmarshal error = %v", err)
			}
			if parsed.HookSpecificOutput.PermissionDecision != "deny" {
				t.Fatalf("decision = %q, want deny", parsed.HookSpecificOutput.PermissionDecision)
			}
			if len(events) != 1 {
				t.Fatalf("guard_denial events = %d, want 1", len(events))
			}
			if events[0].Detail["rule"] != tc.wantRule {
				t.Fatalf("logged rule = %v, want %q", events[0].Detail["rule"], tc.wantRule)
			}
			if events[0].Namespace != "ns-guard" {
				t.Fatalf("logged namespace = %q, want ns-guard", events[0].Namespace)
			}
		})
	}

	t.Run("exact matching valid override allows and logs override", func(t *testing.T) {
		store := openEventsTestStore(t, now)
		ctx := context.Background()
		exactCmd := "git push --force-with-lease origin release"
		future := now.Add(time.Hour).Unix()
		if _, err := store.AddGuardOverride(ctx, runner.GuardOverride{
			Command:    exactCmd,
			Rule:       runner.GuardRuleForcePush,
			ApprovedBy: "owner",
			Reason:     "rebased release branch",
			Expires:    &future,
		}); err != nil {
			t.Fatalf("AddGuardOverride() error = %v", err)
		}

		out, err := runner.HandlePreToolUseWithStore(ctx, store, runner.HookInput{
			SessionID: "sess-ov",
			Harness:   runner.HarnessClaude,
			ToolName:  "Bash",
			ToolInput: map[string]any{"command": exactCmd},
		}, "worker", "default")
		if err != nil {
			t.Fatalf("HandlePreToolUseWithStore() error = %v", err)
		}
		if len(out) != 0 {
			t.Fatalf("expected override to allow exact command, got %q", string(out))
		}
		overrides, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventGuardOverride})
		if err != nil {
			t.Fatalf("ListEvents() error = %v", err)
		}
		if len(overrides) != 1 {
			t.Fatalf("guard_override events = %d, want 1", len(overrides))
		}

		outOther, err := runner.HandlePreToolUseWithStore(ctx, store, runner.HookInput{
			SessionID: "sess-ov",
			Harness:   runner.HarnessClaude,
			ToolName:  "Bash",
			ToolInput: map[string]any{"command": "git push --force-with-lease origin main"},
		}, "worker", "default")
		if err != nil {
			t.Fatalf("HandlePreToolUseWithStore() other error = %v", err)
		}
		if len(outOther) == 0 {
			t.Fatalf("expected non-matching command to remain denied")
		}
	})

	t.Run("expired override still denies", func(t *testing.T) {
		store := openEventsTestStore(t, now)
		ctx := context.Background()
		exactCmd := "gh repo delete org/tmp --yes"
		past := now.Add(-time.Minute).Unix()
		if _, err := store.AddGuardOverride(ctx, runner.GuardOverride{
			Command:    exactCmd,
			ApprovedBy: "owner",
			Expires:    &past,
		}); err != nil {
			t.Fatalf("AddGuardOverride() error = %v", err)
		}
		out, err := runner.HandlePreToolUseWithStore(ctx, store, runner.HookInput{
			SessionID: "sess-exp",
			Harness:   runner.HarnessClaude,
			ToolName:  "Bash",
			ToolInput: map[string]any{"command": exactCmd},
		}, "worker", "default")
		if err != nil {
			t.Fatalf("HandlePreToolUseWithStore() error = %v", err)
		}
		if len(out) == 0 {
			t.Fatalf("expected expired override to deny")
		}
	})
}

func TestPostToolUseSpoolAndPreCompactLogEvents(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openEventsTestStore(t, now)
	ctx := context.Background()

	if err := store.UpsertSession(ctx, runner.Session{
		ID:        "sess-ev",
		Namespace: "ops",
		Harness:   runner.HarnessClaude,
		CreatedAt: now.Unix(),
	}); err != nil {
		t.Fatalf("UpsertSession() error = %v", err)
	}

	cfg := runner.Config{SpoolBytes: 64}
	out, err := runner.HandlePostToolUseWithStore(ctx, store, runner.HookInput{
		SessionID:    "sess-ev",
		Harness:      runner.HarnessClaude,
		ToolName:     "Bash",
		ToolResponse: strings.Repeat("x", 128),
	}, cfg, t.TempDir(), "ops")
	if err != nil {
		t.Fatalf("HandlePostToolUseWithStore() error = %v", err)
	}
	if len(out) == 0 {
		t.Fatalf("expected spool response")
	}

	if _, err := runner.HandlePreCompact(ctx, store, runner.Config{}, runner.HookInput{
		SessionID: "sess-ev",
		Harness:   runner.HarnessClaude,
	}, now); err != nil {
		t.Fatalf("HandlePreCompact() error = %v", err)
	}

	spools, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventOutputSpool})
	if err != nil {
		t.Fatalf("ListEvents spool error = %v", err)
	}
	if len(spools) != 1 {
		t.Fatalf("spool events = %d, want 1", len(spools))
	}
	compacts, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventCompaction})
	if err != nil {
		t.Fatalf("ListEvents compaction error = %v", err)
	}
	if len(compacts) != 1 {
		t.Fatalf("compaction events = %d, want 1", len(compacts))
	}
}

func TestEventRetentionPrunePreservesNewEventsAndSessions(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openEventsTestStore(t, now)
	ctx := context.Background()

	if err := store.UpsertSession(ctx, runner.Session{
		ID:        "sess-keep",
		Namespace: "alpha",
		Harness:   runner.HarnessClaude,
		Summary:   "important summary",
		CreatedAt: now.Add(-60 * 24 * time.Hour).Unix(),
	}); err != nil {
		t.Fatalf("UpsertSession() error = %v", err)
	}
	if _, err := store.RecordEvent(ctx, runner.Event{
		Namespace: "alpha",
		SessionID: "sess-keep",
		Kind:      runner.EventGuardDenial,
		Reason:    "old denial",
		CreatedAt: now.Add(-45 * 24 * time.Hour).Unix(),
	}); err != nil {
		t.Fatalf("RecordEvent old error = %v", err)
	}
	if _, err := store.RecordEvent(ctx, runner.Event{
		Namespace: "alpha",
		SessionID: "sess-keep",
		Kind:      runner.EventGuardDenial,
		Reason:    "recent denial",
		CreatedAt: now.Add(-5 * 24 * time.Hour).Unix(),
	}); err != nil {
		t.Fatalf("RecordEvent recent error = %v", err)
	}

	cutoff := now.Add(-30 * 24 * time.Hour).Unix()
	pruned, err := store.PruneEvents(ctx, cutoff)
	if err != nil {
		t.Fatalf("PruneEvents() error = %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned = %d, want 1", pruned)
	}
	remaining, err := store.ListEvents(ctx, runner.EventFilter{})
	if err != nil {
		t.Fatalf("ListEvents() error = %v", err)
	}
	if len(remaining) != 1 || remaining[0].Reason != "recent denial" {
		t.Fatalf("remaining = %+v, want only recent denial", remaining)
	}
	sess, err := store.GetSession(ctx, "sess-keep")
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	if sess.Summary != "important summary" {
		t.Fatalf("session summary = %q, want important summary", sess.Summary)
	}
}

func TestConfigEventRetentionDaysDefaultAndCustom(t *testing.T) {
	t.Run("default when missing", func(t *testing.T) {
		cfg, err := runner.LoadConfig(filepath.Join(t.TempDir(), "missing.toml"))
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if cfg.EventRetentionDays != 30 {
			t.Fatalf("default EventRetentionDays = %d, want 30", cfg.EventRetentionDays)
		}
	})

	t.Run("custom positive value", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "relajo.toml")
		if err := os.WriteFile(cfgPath, []byte("event_retention_days = 14\n"), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		cfg, err := runner.LoadConfig(cfgPath)
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if cfg.EventRetentionDays != 14 {
			t.Fatalf("custom EventRetentionDays = %d, want 14", cfg.EventRetentionDays)
		}
	})

	t.Run("non-positive rejected", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "relajo.toml")
		if err := os.WriteFile(cfgPath, []byte("event_retention_days = 0\n"), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		if _, err := runner.LoadConfig(cfgPath); err == nil {
			t.Fatalf("expected error for event_retention_days = 0")
		}
	})
}
