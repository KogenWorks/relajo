package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func i64(v int64) *int64 { return &v }

func f64(v float64) *float64 { return &v }

func TestStatsCLIHumanAndJSONLAndPrune(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	now := time.Now()

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddCapability(ctx, "shell", 2); err != nil {
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  "proj-a",
		Capability: "shell",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Tier:       "fast",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordJobUsage(ctx, job.ID, runner.TokenUsage{
		InputTokens:     i64(500),
		OutputTokens:    i64(120),
		CacheReadTokens: i64(400),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:        "sess-1",
		Namespace: "proj-a",
		Harness:   runner.HarnessClaude,
		JobID:     job.ID,
		Summary:   "kept summary",
		CreatedAt: now.Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordSessionUsage(ctx, "sess-1", runner.TokenUsage{
		InputTokens: i64(1000),
		CostUSD:     f64(0.25),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IncrementSessionCompaction(ctx, "sess-1", now.Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent(ctx, runner.Event{
		Namespace: "proj-a",
		SessionID: "sess-1",
		Harness:   runner.HarnessClaude,
		Tier:      "fast",
		Kind:      runner.EventGuardDenial,
		Reason:    "force push denied",
		CreatedAt: now.Add(-2 * time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RecordEvent(ctx, runner.Event{
		Namespace: "proj-a",
		SessionID: "sess-1",
		Harness:   runner.HarnessClaude,
		Tier:      "fast",
		Kind:      runner.EventGuardDenial,
		Reason:    "expired denial",
		CreatedAt: now.Add(-45 * 24 * time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()

	textOut, err := runSessionsCLI(t, "--db", dbPath, "stats", "--since", "30d")
	if err != nil {
		t.Fatalf("stats text error = %v, out=%s", err, textOut)
	}
	for _, want := range []string{
		"input=1500",
		"output=120",
		"cache_read=400",
		"cache_write=unset",
		"reasoning=unset",
		"cost=$0.250000",
		"Compactions: 1",
		"Guard blocks: 1",
		"By tier:",
		"By harness:",
		"By namespace:",
	} {
		if !strings.Contains(textOut, want) {
			t.Fatalf("stats text missing %q:\n%s", want, textOut)
		}
	}

	jsonlOut, err := runSessionsCLI(t, "--db", dbPath, "--jsonl", "stats", "--since", "30d")
	if err != nil {
		t.Fatalf("stats jsonl error = %v, out=%s", err, jsonlOut)
	}
	lines := strings.Split(strings.TrimSpace(jsonlOut), "\n")
	if len(lines) < 4 {
		t.Fatalf("jsonl line count = %d, want at least 4:\n%s", len(lines), jsonlOut)
	}
	var summary struct {
		Type        string         `json:"type"`
		Compactions int            `json:"compactions"`
		GuardBlocks int            `json:"guard_blocks"`
		Usage       map[string]any `json:"usage"`
	}
	for i, line := range lines {
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			t.Fatalf("line %d invalid json: %v: %s", i, err, line)
		}
		if i == 0 {
			if err := json.Unmarshal([]byte(line), &summary); err != nil {
				t.Fatalf("summary unmarshal error = %v", err)
			}
		}
	}
	if summary.Type != "summary" {
		t.Fatalf("summary.Type = %q, want summary", summary.Type)
	}
	if summary.Compactions != 1 || summary.GuardBlocks != 1 {
		t.Fatalf("summary counts = %+v, want compactions=1 guard_blocks=1", summary)
	}
	if _, exists := summary.Usage["reasoning_tokens"]; exists {
		t.Fatalf("expected reasoning_tokens omitted when unset, got %+v", summary.Usage)
	}
	if _, exists := summary.Usage["cache_write_tokens"]; exists {
		t.Fatalf("expected cache_write_tokens omitted when unset, got %+v", summary.Usage)
	}

	pruneOut, err := runSessionsCLI(t, "--db", dbPath, "stats", "prune")
	if err != nil {
		t.Fatalf("stats prune error = %v, out=%s", err, pruneOut)
	}
	if !strings.Contains(pruneOut, "pruned=1") {
		t.Fatalf("prune output = %q, want pruned=1", pruneOut)
	}

	store, err = runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	events, err := store.ListEvents(ctx, runner.EventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Reason != "force push denied" {
		t.Fatalf("remaining events = %+v, want only recent event", events)
	}
	sess, err := store.GetSession(ctx, "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if sess.Summary != "kept summary" {
		t.Fatalf("session summary = %q, want kept summary", sess.Summary)
	}
}

func TestGuardOverrideCLI(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	addOut, err := runSessionsCLI(t, "--db", dbPath, "guard", "override", "add",
		"--command", "git push --force origin feature",
		"--approved-by", "owner",
		"--rule", runner.GuardRuleForcePush,
		"--expires", "1h",
	)
	if err != nil {
		t.Fatalf("guard override add error = %v, out=%s", err, addOut)
	}
	listOut, err := runSessionsCLI(t, "--db", dbPath, "guard", "override", "list")
	if err != nil {
		t.Fatalf("guard override list error = %v, out=%s", err, listOut)
	}
	if !strings.Contains(listOut, "git push --force origin feature") {
		t.Fatalf("override list missing command: %s", listOut)
	}
	parts := strings.SplitN(strings.TrimSpace(addOut), ":", 2)
	id := parts[0]
	rmOut, err := runSessionsCLI(t, "--db", dbPath, "guard", "override", "remove", id)
	if err != nil {
		t.Fatalf("guard override remove error = %v, out=%s", err, rmOut)
	}
	if !strings.Contains(rmOut, "removed") {
		t.Fatalf("override remove output = %q, want removed", rmOut)
	}
}
