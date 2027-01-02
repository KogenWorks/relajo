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

type stubAgyUsageRunner struct {
	data  []byte
	err   error
	calls int
}

func (s *stubAgyUsageRunner) RunAgyUsage(_ context.Context) ([]byte, error) {
	s.calls++
	return s.data, s.err
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConfigAccountsPreferAndMinRemaining(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	writeTestFile(t, cfgPath, `
min_remaining = 0.25
prefer = ["c2", "missing"]

[accounts.c1]
harness = "claude"
home = "`+filepath.Join(dir, "claude1")+`"

[accounts.c2]
harness = "claude"
home = "`+filepath.Join(dir, "claude2")+`"

[accounts.c0]
harness = "claude"

[accounts.x1]
harness = "codex"
home = "`+filepath.Join(dir, "codex1")+`"
`)
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if got, want := runner.EffectiveMinRemaining(cfg), 0.25; got != want {
		t.Fatalf("EffectiveMinRemaining got %v, want %v", got, want)
	}
	claudeOrder := runner.OrderedAccounts(cfg, runner.HarnessClaude)
	var names []string
	for _, a := range claudeOrder {
		names = append(names, a.Name)
	}
	wantNames := []string{"c2", "c0", "c1"}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("OrderedAccounts(claude) got %v, want %v", names, wantNames)
	}
	agyOrder := runner.OrderedAccounts(cfg, runner.HarnessAgy)
	if len(agyOrder) != 1 || agyOrder[0].Harness != runner.HarnessAgy {
		t.Fatalf("OrderedAccounts(agy) got %+v, want 1 default agy account", agyOrder)
	}
}

func TestConfigRejectsMultipleAgyAccounts(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	writeTestFile(t, cfgPath, `
[accounts.a1]
harness = "agy"

[accounts.a2]
harness = "agy"
`)
	if _, err := runner.LoadConfig(cfgPath); err == nil {
		t.Fatal("expected error for multiple agy accounts, got nil")
	}
}

func TestConfigExplicitZeroMinRemaining(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	writeTestFile(t, cfgPath, `min_remaining = 0.0`)
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if got, want := runner.EffectiveMinRemaining(cfg), 0.0; got != want {
		t.Fatalf("EffectiveMinRemaining got %v, want %v", got, want)
	}
}

func TestParseAgyUsage(t *testing.T) {
	readAt := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	sample := []byte(`{
		"command": {
			"data": {
				"groups": [
					{
						"name": "Gemini Models",
						"buckets": [
							{"window": "weekly", "remaining_fraction": 0.75, "reset_time": "2027-01-05T00:00:00Z"},
							{"window": "5h", "remaining_fraction": 0.10, "reset_time": "2026-12-31T14:00:00Z"}
						]
					},
					{
						"name": "Claude and GPT models",
						"buckets": [
							{"window": "weekly", "remaining_fraction": 0.90, "reset_time": "2027-01-06T00:00:00Z"}
						]
					}
				]
			}
		}
	}`)
	readings, err := runner.ParseAgyUsage("agy", sample, readAt)
	if err != nil {
		t.Fatalf("ParseAgyUsage error = %v", err)
	}
	if len(readings) != 3 {
		t.Fatalf("got %d readings, want 3", len(readings))
	}
	if got, want := readings[0].WindowName, "Gemini Models:weekly"; got != want {
		t.Fatalf("readings[0].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[0].RemainingFraction, 0.75; got != want {
		t.Fatalf("readings[0].RemainingFraction got %v, want %v", got, want)
	}
	if got, want := readings[1].WindowName, "Gemini Models:5h"; got != want {
		t.Fatalf("readings[1].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[2].WindowName, "Claude and GPT models:weekly"; got != want {
		t.Fatalf("readings[2].WindowName got %q, want %q", got, want)
	}
}

func TestReadCodexUsageNewest(t *testing.T) {
	home := t.TempDir()
	older := filepath.Join(home, "sessions", "2026", "12", "older.jsonl")
	newer := filepath.Join(home, "sessions", "2026", "12", "newer.jsonl")
	writeTestFile(t, older, `{"timestamp":"2026-12-31T08:00:00Z","rate_limits":{"primary":{"used_percent":95,"window_minutes":300,"resets_at":1798720000},"secondary":{"used_percent":50,"window_minutes":10080,"resets_at":1799200000}}}`+"\n")
	writeTestFile(t, newer, `{"timestamp":"2026-12-31T09:50:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":35,"window_minutes":300,"resets_at":1798723600},"secondary":{"used_percent":20,"window_minutes":10080,"resets_at":1799200000}}}}`+"\n")

	readings, err := runner.ReadCodexUsage("work", home)
	if err != nil {
		t.Fatalf("ReadCodexUsage error = %v", err)
	}
	if len(readings) != 2 {
		t.Fatalf("got %d readings, want 2", len(readings))
	}
	if got, want := readings[0].WindowName, "5h"; got != want {
		t.Fatalf("readings[0].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[0].RemainingFraction, 0.65; got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("readings[0].RemainingFraction got %v, want %v", got, want)
	}
	if got, want := readings[1].WindowName, "weekly"; got != want {
		t.Fatalf("readings[1].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[1].RemainingFraction, 0.80; got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("readings[1].RemainingFraction got %v, want %v", got, want)
	}
}

func TestParseClaudeRateLimitEvent(t *testing.T) {
	readAt := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	line := `{"type":"rate_limit_event","unifiedWindows":{"five_hour":{"utilization":0.4,"resetsAt":1798723600},"seven_day":{"utilization":0.85,"resetsAt":1799200000}}}`
	readings, ok := runner.ParseClaudeRateLimitEvent("personal", line, readAt)
	if !ok {
		t.Fatal("expected ok=true for rate_limit_event")
	}
	if len(readings) != 2 {
		t.Fatalf("got %d readings, want 2", len(readings))
	}
	if got, want := readings[0].WindowName, "five_hour"; got != want {
		t.Fatalf("readings[0].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[0].RemainingFraction, 0.60; got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("readings[0].RemainingFraction got %v, want %v", got, want)
	}
	if got, want := readings[1].WindowName, "seven_day"; got != want {
		t.Fatalf("readings[1].WindowName got %q, want %q", got, want)
	}
	if got, want := readings[1].RemainingFraction, 0.15; got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("readings[1].RemainingFraction got %v, want %v", got, want)
	}
	if _, ok := runner.ParseClaudeRateLimitEvent("personal", `{"type":"assistant","text":"hi"}`, readAt); ok {
		t.Fatal("expected ok=false for non-rate-limit line")
	}
}

func TestSelectAccount(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	cfg := runner.Config{
		MinRemaining:    0.2,
		HasMinRemaining: true,
		Prefer:          []string{"a", "b"},
		Accounts: map[string]runner.AccountConfig{
			"a":   {Name: "a", Harness: runner.HarnessClaude, Home: "/h/a"},
			"b":   {Name: "b", Harness: runner.HarnessClaude, Home: "/h/b"},
			"agy": {Name: "agy", Harness: runner.HarnessAgy},
		},
	}

	tests := []struct {
		name         string
		harness      string
		model        string
		readings     []runner.UsageReading
		wantSelected bool
		wantAccount  string
		wantReset    int64
	}{
		{
			name:         "no readings allows preferred",
			harness:      runner.HarnessClaude,
			wantSelected: true,
			wantAccount:  "a",
		},
		{
			name:    "preferred below min selects next",
			harness: runner.HarnessClaude,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.1, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.5, ResetAt: now.Add(2 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "b",
		},
		{
			name:    "all below returns earliest reset",
			harness: runner.HarnessClaude,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.05, ResetAt: now.Add(3 * time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.10, ResetAt: now.Add(1 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: false,
			wantReset:    now.Add(1 * time.Hour).Unix(),
		},
		{
			name:    "passed reset counts as full",
			harness: runner.HarnessClaude,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "five_hour", RemainingFraction: 0.01, ResetAt: now.Add(-time.Minute).Unix(), ReadAt: now.Add(-time.Hour).Unix()},
			},
			wantSelected: true,
			wantAccount:  "a",
		},
		{
			name:    "agy checks only model group",
			harness: runner.HarnessAgy,
			model:   "gemini-2.5-pro",
			readings: []runner.UsageReading{
				{Account: "agy", Harness: runner.HarnessAgy, WindowName: "Gemini Models:5h", RemainingFraction: 0.8, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "agy", Harness: runner.HarnessAgy, WindowName: "Claude and GPT models:5h", RemainingFraction: 0.0, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "agy",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dec := runner.SelectAccount(cfg, tc.harness, tc.model, tc.readings, now)
			if dec.Selected != tc.wantSelected {
				t.Fatalf("Selected got %v, want %v (reason=%q)", dec.Selected, tc.wantSelected, dec.WaitReason)
			}
			if tc.wantSelected && dec.Account.Name != tc.wantAccount {
				t.Fatalf("Account got %q, want %q", dec.Account.Name, tc.wantAccount)
			}
			if !tc.wantSelected && dec.EarliestReset != tc.wantReset {
				t.Fatalf("EarliestReset got %d, want %d", dec.EarliestReset, tc.wantReset)
			}
		})
	}
}

func TestBuildStartCommandClaudeStreamJSON(t *testing.T) {
	hc, err := runner.BuildStartCommand(runner.HarnessClaude, "sonnet", "low", "hi", "sid-stream", runner.Config{})
	if err != nil {
		t.Fatal(err)
	}
	formatted := hc.Format()
	for _, want := range []string{"--print", "--output-format stream-json", "--verbose"} {
		if !strings.Contains(formatted, want) {
			t.Fatalf("claude start command %q missing %q", formatted, want)
		}
	}
}

func TestServerTickSelectsAccountAndPollsUsage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }

	if err := store.AddCapability(ctx, "codex-cap", 1); err != nil {
		t.Fatal(err)
	}
	if err := store.AddCapability(ctx, "claude-cap", 1); err != nil {
		t.Fatal(err)
	}

	home1 := filepath.Join(dir, "codex1")
	home2 := filepath.Join(dir, "codex2")
	writeTestFile(t, filepath.Join(home1, "sessions", "s1.jsonl"), `{"timestamp":"2026-12-31T09:59:00Z","rate_limits":{"primary":{"used_percent":90,"window_minutes":300,"resets_at":`+time.Unix(now.Add(time.Hour).Unix(), 0).UTC().Format(`"2006-01-02T15:04:05Z"`)+`}}}`+"\n")
	writeTestFile(t, filepath.Join(home2, "sessions", "s2.jsonl"), `{"timestamp":"2026-12-31T09:59:00Z","rate_limits":{"primary":{"used_percent":20,"window_minutes":300,"resets_at":`+time.Unix(now.Add(2*time.Hour).Unix(), 0).UTC().Format(`"2006-01-02T15:04:05Z"`)+`}}}`+"\n")

	cfg := runner.Config{
		MinRemaining:    0.2,
		HasMinRemaining: true,
		Prefer:          []string{"x1", "x2", "c1"},
		Accounts: map[string]runner.AccountConfig{
			"x1":  {Name: "x1", Harness: runner.HarnessCodex, Home: home1},
			"x2":  {Name: "x2", Harness: runner.HarnessCodex, Home: home2},
			"c1":  {Name: "c1", Harness: runner.HarnessClaude, Home: filepath.Join(dir, "claude1")},
			"agy": {Name: "agy", Harness: runner.HarnessAgy},
		},
		Tiers: map[string]runner.Tier{
			"codex":  {Name: "codex", Harness: runner.HarnessCodex, Capability: "codex-cap"},
			"claude": {Name: "claude", Harness: runner.HarnessClaude, Capability: "claude-cap"},
		},
	}

	agyStub := &stubAgyUsageRunner{
		data: []byte(`{"command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","remaining_fraction":0.55,"reset_time":"2026-12-31T14:00:00Z"}]}]}}}`),
	}

	srv := &runner.Server{
		Store:             store,
		Config:            cfg,
		UsagePollInterval: 5 * time.Minute,
		AgyUsageRunner:    agyStub,
	}

	codexJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "codex-cap",
		Command:    []string{"/bin/sh", "-c", "printf '%s' \"$CODEX_HOME\""},
		Cwd:        dir,
		Tier:       "codex",
	})
	if err != nil {
		t.Fatal(err)
	}

	claudeReset := now.Add(3 * time.Hour).Unix()
	claudeJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "claude-cap",
		Command:    []string{"/bin/sh", "-c", `printf '{"type":"rate_limit_event","unifiedWindows":{"five_hour":{"utilization":0.5,"resetsAt":` + time.Unix(claudeReset, 0).UTC().Format(`"2006-01-02T15:04:05Z"`) + `}}}\n'`},
		Cwd:        dir,
		Tier:       "claude",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick error = %v", err)
	}
	if agyStub.calls != 1 {
		t.Fatalf("agyStub.calls got %d, want 1", agyStub.calls)
	}

	gotCodex, err := store.GetJob(ctx, codexJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotCodex.Status != runner.JobStatusFinished {
		t.Fatalf("codexJob status got %q, want %q", gotCodex.Status, runner.JobStatusFinished)
	}
	if gotCodex.Account != "x2" {
		t.Fatalf("codexJob account got %q, want %q", gotCodex.Account, "x2")
	}
	if gotCodex.Result != home2 {
		t.Fatalf("codexJob CODEX_HOME result got %q, want %q", gotCodex.Result, home2)
	}

	gotClaude, err := store.GetJob(ctx, claudeJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotClaude.Status != runner.JobStatusFinished {
		t.Fatalf("claudeJob status got %q, want %q (result=%q)", gotClaude.Status, runner.JobStatusFinished, gotClaude.Result)
	}
	readings, err := store.ListUsageReadings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundClaude := false
	for _, r := range readings {
		if r.Account == "c1" && r.WindowName == "five_hour" {
			foundClaude = true
			if r.RemainingFraction < 0.49 || r.RemainingFraction > 0.51 {
				t.Fatalf("claude five_hour remaining got %v, want 0.5", r.RemainingFraction)
			}
		}
	}
	if !foundClaude {
		t.Fatalf("expected claude rate_limit_event reading in DB, got %+v", readings)
	}

	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("second Tick error = %v", err)
	}
	if agyStub.calls != 1 {
		t.Fatalf("agyStub.calls after second tick within interval got %d, want 1", agyStub.calls)
	}
}

func TestConfigAccountDisabled(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	writeTestFile(t, cfgPath, `
prefer = ["c1", "c2"]

[accounts.c1]
harness = "claude"
disabled = true

[accounts.c2]
harness = "claude"
disabled = false
`)
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if !cfg.Accounts["c1"].Disabled {
		t.Fatalf("c1.Disabled got %v, want true", cfg.Accounts["c1"].Disabled)
	}
	if cfg.Accounts["c2"].Disabled {
		t.Fatalf("c2.Disabled got %v, want false", cfg.Accounts["c2"].Disabled)
	}
	got := runner.OrderedAccounts(cfg, runner.HarnessClaude)
	if len(got) != 1 || got[0].Name != "c2" {
		t.Fatalf("OrderedAccounts(claude) got %+v, want [c2]", got)
	}

	badPath := filepath.Join(dir, "bad.toml")
	writeTestFile(t, badPath, `
[accounts.c1]
harness = "claude"
disabled = maybe
`)
	if _, err := runner.LoadConfig(badPath); err == nil {
		t.Fatal("LoadConfig error got nil, want parse error for invalid disabled value")
	}
}

func TestSelectAccountTaperedReserve(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	singleCfg := runner.Config{
		MinRemaining:    0.20,
		HasMinRemaining: true,
		Accounts: map[string]runner.AccountConfig{
			"solo": {Name: "solo", Harness: runner.HarnessClaude, Home: "/h/solo"},
		},
	}
	zeroCfg := runner.Config{
		MinRemaining:    0.0,
		HasMinRemaining: true,
		Accounts: map[string]runner.AccountConfig{
			"solo": {Name: "solo", Harness: runner.HarnessClaude, Home: "/h/solo"},
		},
	}
	shortReset := now.Add(3*time.Hour + 18*time.Minute).Unix()
	farReset := now.Add(74 * time.Hour).Unix()

	tests := []struct {
		name         string
		cfg          runner.Config
		remaining    float64
		resetAt      int64
		wantSelected bool
	}{
		{name: "23.5% with 3.3h left is eligible", cfg: singleCfg, remaining: 0.235, resetAt: shortReset, wantSelected: true},
		{name: "10% with 3.3h left is eligible", cfg: singleCfg, remaining: 0.10, resetAt: shortReset, wantSelected: true},
		{name: "5% with 3.3h left is eligible", cfg: singleCfg, remaining: 0.05, resetAt: shortReset, wantSelected: true},
		{name: "4.4% with 3.3h left is blocked by tapered floor", cfg: singleCfg, remaining: 0.044, resetAt: shortReset, wantSelected: false},
		{name: "23.5% with 74h left is eligible", cfg: singleCfg, remaining: 0.235, resetAt: farReset, wantSelected: true},
		{name: "19.9% with 74h left is blocked by full reserve", cfg: singleCfg, remaining: 0.199, resetAt: farReset, wantSelected: false},
		{name: "explicit zero floor stays zero near reset", cfg: zeroCfg, remaining: 0.01, resetAt: shortReset, wantSelected: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			readings := []runner.UsageReading{
				{
					Account:           "solo",
					Harness:           runner.HarnessClaude,
					WindowName:        "seven_day",
					RemainingFraction: tc.remaining,
					ResetAt:           tc.resetAt,
					ReadAt:            now.Unix(),
				},
			}
			dec := runner.SelectAccount(tc.cfg, runner.HarnessClaude, "", readings, now)
			if dec.Selected != tc.wantSelected {
				t.Fatalf("Selected got %v, want %v (reason=%q)", dec.Selected, tc.wantSelected, dec.WaitReason)
			}
		})
	}
}

func TestSelectAccountFiltersInvalidMeters(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	baseCfg := runner.Config{
		MinRemaining:    0.20,
		HasMinRemaining: true,
		Prefer:          []string{"a", "b"},
		Accounts: map[string]runner.AccountConfig{
			"a": {Name: "a", Harness: runner.HarnessClaude, Home: "/h/a"},
			"b": {Name: "b", Harness: runner.HarnessClaude, Home: "/h/b"},
		},
	}
	disabledCfg := runner.Config{
		MinRemaining:    0.20,
		HasMinRemaining: true,
		Prefer:          []string{"a", "b"},
		Accounts: map[string]runner.AccountConfig{
			"a": {Name: "a", Harness: runner.HarnessClaude, Home: "/h/a", Disabled: true},
			"b": {Name: "b", Harness: runner.HarnessClaude, Home: "/h/b"},
		},
	}
	onlyDisabledCfg := runner.Config{
		MinRemaining:    0.20,
		HasMinRemaining: true,
		Accounts: map[string]runner.AccountConfig{
			"a": {Name: "a", Harness: runner.HarnessClaude, Home: "/h/a", Disabled: true},
		},
	}

	tests := []struct {
		name         string
		cfg          runner.Config
		readings     []runner.UsageReading
		wantSelected bool
		wantAccount  string
		wantReset    int64
	}{
		{
			name: "disabled preferred account is skipped",
			cfg:  disabledCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.90, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "b",
			wantReset:    now.Add(48 * time.Hour).Unix(),
		},
		{
			name: "only disabled account configured returns unselected",
			cfg:  onlyDisabledCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.90, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: false,
		},
		{
			name: "unconfigured account reading is ignored",
			cfg:  baseCfg,
			readings: []runner.UsageReading{
				{Account: "ghost", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.99, ResetAt: now.Add(time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "a",
			wantReset:    now.Add(48 * time.Hour).Unix(),
		},
		{
			name: "expired window reading is excluded",
			cfg:  baseCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.01, ResetAt: now.Add(-time.Second).Unix(), ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "b",
			wantReset:    now.Add(48 * time.Hour).Unix(),
		},
		{
			name: "unset reset timestamp reading is excluded",
			cfg:  baseCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.01, ResetAt: 0, ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "b",
			wantReset:    now.Add(48 * time.Hour).Unix(),
		},
		{
			name: "stale reading is excluded from blocking and reset selection",
			cfg:  baseCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.01, ResetAt: now.Add(2 * time.Hour).Unix(), ReadAt: now.Add(-(runner.StaleUsageAge + time.Second)).Unix()},
			},
			wantSelected: true,
			wantAccount:  "a",
			wantReset:    now.Add(48 * time.Hour).Unix(),
		},
		{
			name: "reading at exact freshness threshold is kept",
			cfg:  baseCfg,
			readings: []runner.UsageReading{
				{Account: "a", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.05, ResetAt: now.Add(48 * time.Hour).Unix(), ReadAt: now.Add(-runner.StaleUsageAge).Unix()},
				{Account: "b", Harness: runner.HarnessClaude, WindowName: "seven_day", RemainingFraction: 0.50, ResetAt: now.Add(72 * time.Hour).Unix(), ReadAt: now.Unix()},
			},
			wantSelected: true,
			wantAccount:  "b",
			wantReset:    now.Add(72 * time.Hour).Unix(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dec := runner.SelectAccount(tc.cfg, runner.HarnessClaude, "", tc.readings, now)
			if dec.Selected != tc.wantSelected {
				t.Fatalf("Selected got %v, want %v (reason=%q)", dec.Selected, tc.wantSelected, dec.WaitReason)
			}
			if tc.wantSelected && dec.Account.Name != tc.wantAccount {
				t.Fatalf("Account got %q, want %q", dec.Account.Name, tc.wantAccount)
			}
			if tc.wantSelected && dec.WeeklyReset != tc.wantReset {
				t.Fatalf("WeeklyReset got %d, want %d", dec.WeeklyReset, tc.wantReset)
			}
		})
	}
}
