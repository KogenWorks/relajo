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
	Dir      string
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
			c == '_' || c == '-' || c == '.' || c == '/' || c == ':' || c == '=' || c == ',') {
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

const (
	rolloutPrefix    = "rollout-"
	uuidStringLength = 36
)

func harnessSessionID(harness, sessionID string) (string, error) {
	if harness != HarnessCodex || !strings.HasPrefix(sessionID, rolloutPrefix) {
		return sessionID, nil
	}
	name := strings.TrimSuffix(sessionID, ".jsonl")
	if len(name) >= uuidStringLength {
		id := name[len(name)-uuidStringLength:]
		if _, err := uuid.Parse(id); err == nil {
			return id, nil
		}
	}
	return "", fmt.Errorf("rollout filename %q holds no session id", sessionID)
}

func defaultModel(harness, effort string) string {
	switch harness {
	case HarnessClaude:
		return "sonnet"
	case HarnessCodex:
		return "gpt-6.3-astra"
	case HarnessAgy:
		return "gemini-4-neon-" + effort
	default:
		return ""
	}
}

func SelectModel(harness, model, effort string) (string, string, error) {
	level, err := ValidateEffort(effort)
	if err != nil {
		return "", "", err
	}
	if model == "" {
		model = defaultModel(harness, level)
	}
	return model, level, nil
}

func BuildResumeCommand(harness, sessionID, message string) (HarnessCommand, error) {
	if message != "" {
		return buildHeadlessResumeCommand(harness, sessionID, message, nil)
	}
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	sessionID, err := harnessSessionID(harness, sessionID)
	if err != nil {
		return HarnessCommand{}, err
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
	return HarnessCommand{Args: args}, nil
}

func buildHeadlessResumeCommand(harness, sessionID, message string, selection []string) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	sessionID, err := harnessSessionID(harness, sessionID)
	if err != nil {
		return HarnessCommand{}, err
	}
	var args []string
	switch harness {
	case HarnessClaude:
		args = append([]string{"claude", "--print"}, selection...)
		args = append(args, "--resume", sessionID, message)
	case HarnessCodex:
		args = append([]string{"codex", "exec", "resume", "--skip-git-repo-check"}, selection...)
		args = append(args, sessionID, message)
	case HarnessAgy:
		args = append([]string{"agy", "--print", message, "--conversation", sessionID}, selection...)
	}
	return HarnessCommand{Args: args}, nil
}

func modelSelectionArgs(harness, model, effort string) []string {
	if harness == HarnessCodex {
		return []string{"--model", model, "-c", "model_reasoning_effort=" + effort}
	}
	return []string{"--model", model, "--effort", effort}
}

func BuildForkCommand(harness, sessionID, newSessionID string) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	sessionID, err := harnessSessionID(harness, sessionID)
	if err != nil {
		return HarnessCommand{}, err
	}
	switch harness {
	case HarnessClaude:
		if newSessionID == "" {
			newSessionID = uuid.NewString()
		}
		return HarnessCommand{
			Args:    []string{"claude", "--resume", sessionID, "--fork-session", "--session-id", newSessionID},
			Session: newSessionID,
		}, nil
	case HarnessCodex:
		return HarnessCommand{
			Args: []string{"codex", "fork", sessionID},
		}, nil
	case HarnessAgy:
		return HarnessCommand{}, fmt.Errorf("agy cannot fork sessions")
	default:
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
}

func BuildStartCommand(harness, model, effort, prompt, sessionID string, cfg Config) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	level, err := ValidateEffort(effort)
	if err != nil {
		return HarnessCommand{}, err
	}
	hc := HarnessCommand{
		Env: []string{"RELAJO_ROLE=worker"},
	}
	switch harness {
	case HarnessClaude:
		if sessionID == "" {
			sessionID = uuid.NewString()
		}
		hc.Session = sessionID
		hc.Env = append(hc.Env, "ENABLE_PROMPT_CACHING_1H=1", "RELAJO_SESSION="+sessionID)
		if strings.Contains(strings.ToLower(model), "haiku") {
			hc.Env = append(hc.Env, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000")
		}
		hc.Args = []string{
			"claude",
			"--print",
			"--output-format", "stream-json",
			"--verbose",
			"--tools", DefaultWorkerTools,
			"--strict-mcp-config",
			"--disable-slash-commands",
			"--system-prompt", DefaultWorkerSystemPrompt,
			"--disallowedTools", "Agent",
		}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--permission-mode", "bypassPermissions")
		} else {
			hc.Args = append(hc.Args, "--permission-mode", "auto")
		}
		hc.Args = append(hc.Args, "--effort", level)
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Args = append(hc.Args, "--session-id", sessionID, prompt)
	case HarnessCodex:
		hc.Args = []string{
			"codex",
			"exec",
			"--json",
			"--skip-git-repo-check",
			"-c", "features.multi_agent=false",
			"-c", "model_reasoning_effort=" + level,
		}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--dangerously-bypass-approvals-and-sandbox")
		} else {
			hc.Args = append(hc.Args, "--approve-for-me")
		}
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Args = append(hc.Args, prompt)
	case HarnessAgy:
		hc.Args = []string{"agy", "--print", prompt, "--output-format", "stream-json"}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, "--dangerously-skip-permissions")
		} else {
			hc.Args = append(hc.Args, "--mode", "auto")
		}
		hc.Args = append(hc.Args, "--effort", level)
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		hc.Warnings = append(hc.Warnings, "agy has no switch to disable subagents")
	}
	return hc, nil
}
