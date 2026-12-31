package runner_test

import (
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func cheapClaudeTiers() map[string]runner.Tier {
	return map[string]runner.Tier{runner.TierCheap: {Harness: runner.HarnessClaude, Model: "cheap-model"}}
}

func TestSelectLaunch(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	cfg := runner.Config{
		Tiers: map[string]runner.Tier{
			runner.TierCheap:  {Harness: runner.HarnessClaude, Model: "cheap-model"},
			runner.TierReview: {Harness: runner.HarnessCodex, Model: "review-model"},
		},
		Accounts: map[string]runner.AccountConfig{
			"a": {Name: "a", Harness: runner.HarnessClaude, Home: "/home-a"},
			"b": {Name: "b", Harness: runner.HarnessClaude, Home: "/home-b"},
		},
	}
	spent := func(account string) runner.UsageReading {
		return runner.UsageReading{Account: account, Harness: runner.HarnessClaude, WindowName: "w", ResetAt: now.Unix() + 60}
	}
	cases := []struct {
		name        string
		harness     string
		tiers       []string
		readings    []runner.UsageReading
		wantModel   string
		wantAccount string
		wantEnv     string
		wantErr     bool
	}{
		{name: "cheap tier on first account", harness: runner.HarnessClaude, tiers: []string{"cheap"}, wantModel: "cheap-model", wantAccount: "a", wantEnv: "RELAJO_ACCOUNT=a CLAUDE_CONFIG_DIR=/home-a"},
		{name: "account with remaining usage", harness: runner.HarnessClaude, tiers: []string{"cheap"}, readings: []runner.UsageReading{spent("a")}, wantModel: "cheap-model", wantAccount: "b", wantEnv: "RELAJO_ACCOUNT=b CLAUDE_CONFIG_DIR=/home-b"},
		{name: "review tier after cheap", harness: runner.HarnessCodex, tiers: []string{"cheap", "review"}, wantModel: "review-model", wantAccount: "codex"},
		{name: "every account spent", harness: runner.HarnessClaude, tiers: []string{"cheap"}, readings: []runner.UsageReading{spent("a"), spent("b")}, wantErr: true},
		{name: "no tier for harness", harness: runner.HarnessAgy, tiers: []string{"cheap", "review"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := runner.SelectLaunch(cfg, tc.harness, tc.readings, now, tc.tiers...)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got error %v, want error %v", err, tc.wantErr)
			}
			env := strings.Join(got.Env, " ")
			if got.Model != tc.wantModel || got.Account != tc.wantAccount || env != tc.wantEnv {
				t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", got.Model, got.Account, env, tc.wantModel, tc.wantAccount, tc.wantEnv)
			}
		})
	}
}
