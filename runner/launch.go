package runner

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	TierCheap  = "cheap"
	TierReview = "review"
)

type LaunchSelection struct {
	Model   string
	Account string
	Env     []string
}

func ConfiguredModel(cfg Config, harness string, tierNames ...string) (string, error) {
	var tables []string
	for _, name := range tierNames {
		if tier := cfg.Tiers[name]; tier.Harness == harness && tier.Model != "" {
			return tier.Model, nil
		}
		tables = append(tables, "[tiers."+name+"]")
	}
	return "", fmt.Errorf("no model configured for %s: set harness = %q and model in %s in %s, or name a model",
		harness, harness, strings.Join(tables, " or "), cfg.Path)
}

func SelectLaunch(cfg Config, harness string, readings []UsageReading, now time.Time, tierNames ...string) (LaunchSelection, error) {
	model, err := ConfiguredModel(cfg, harness, tierNames...)
	if err != nil {
		return LaunchSelection{}, err
	}
	decision := SelectAccount(cfg, harness, model, readings, now)
	if !decision.Selected {
		return LaunchSelection{}, errors.New(decision.WaitReason)
	}
	selection := LaunchSelection{Model: model, Account: decision.Account.Name}
	if _, configured := cfg.Accounts[decision.Account.Name]; configured {
		selection.Env = append(selection.Env, "RELAJO_ACCOUNT="+decision.Account.Name)
		if key, home, ok := accountHomeEnv(decision.Account); ok {
			selection.Env = append(selection.Env, key+"="+home)
		}
	}
	return selection, nil
}

func accountHomeEnv(acct AccountConfig) (string, string, bool) {
	home := EffectiveAccountHome(acct)
	if home == "" {
		return "", "", false
	}
	switch acct.Harness {
	case HarnessClaude:
		return "CLAUDE_CONFIG_DIR", home, true
	case HarnessCodex:
		return "CODEX_HOME", home, true
	default:
		return "", "", false
	}
}
