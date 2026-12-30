package runner

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
)

type HarnessCommand struct {
	Args     []string
	Env      []string
	Warnings []string
	Notes    []string
	Session  string
}

func (hc HarnessCommand) Format() string {
	var parts []string
	for _, e := range hc.Env {
		parts = append(parts, shellQuote(e))
	}
	for _, a := range hc.Args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '_' || c == '-' || c == '.' || c == '/' || c == ':' || c == '=') {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func CheckBypassEnv(cfgPath string) error {
	if _, ok := os.LookupEnv("RELAJO_ALLOW_BYPASS"); ok {
		return fmt.Errorf("RELAJO_ALLOW_BYPASS is refused; set allow_bypass = true in %s", cfgPath)
	}
	return nil
}

func IsBypassArg(arg string) bool {
	switch arg {
	case "--bypass",
		"--dangerously-bypass-approvals-and-sandbox",
		"--dangerously-skip-permissions",
		"bypassPermissions":
		return true
	}
	if strings.HasPrefix(arg, "--permission-mode=bypassPermissions") {
		return true
	}
	if strings.HasPrefix(arg, "--bypass=") {
		return true
	}
	return false
}

func BuildResumeCommand(harness, sessionID, message string) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	var args []string
	switch harness {
	case HarnessClaude:
		args = []string{"claude", "--resume", sessionID}
	case HarnessCodex:
		args = []string{"codex", "resume", sessionID}
	case HarnessAgy:
		args = []string{"agy", "--conversation", sessionID}
	}
	if message != "" {
		args = append(args, message)
	}
	return HarnessCommand{Args: args}, nil
}

func BuildStartCommand(harness, model, prompt, sessionID string, cfg Config) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	var hc HarnessCommand
	switch harness {
	case HarnessClaude:
		if sessionID == "" {
			sessionID = uuid.NewString()
		}
		hc.Session = sessionID
		hc.Env = append(hc.Env, "ENABLE_PROMPT_CACHING_1H=1", "RELAJO_SESSION="+sessionID)
		hc.Args = []string{"claude", "--disallowedTools", "Agent"}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--permission-mode", "bypassPermissions")
		} else {
			hc.Args = append(hc.Args, "--permission-mode", "default")
		}
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Args = append(hc.Args, "--session-id", sessionID, prompt)
	case HarnessCodex:
		hc.Args = []string{"codex", "-c", "features.multi_agent=false"}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--dangerously-bypass-approvals-and-sandbox")
		} else {
			hc.Args = append(hc.Args, "--ask-for-approval", "on-request")
		}
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Args = append(hc.Args, prompt)
		hc.Notes = append(hc.Notes, "codex session must be added by hand with rel session add")
	case HarnessAgy:
		hc.Args = []string{"agy"}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--dangerously-skip-permissions")
		} else {
			hc.Args = append(hc.Args, "--mode", "auto")
		}
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Args = append(hc.Args, prompt)
		hc.Warnings = append(hc.Warnings, "agy has no switch to disable subagents")
		hc.Notes = append(hc.Notes, "agy session must be added by hand with rel session add")
	}
	return hc, nil
}
