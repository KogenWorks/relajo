package runner

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"slices"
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
	Shown    string

	UsesLeanAgent bool
}

const (
	claudeBypassEnv        = "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1"
	claudeBypassModeName   = "bypassPermissions"
	codexBypassFlag        = "--dangerously-bypass-approvals-and-sandbox"
	agySkipPermissionsFlag = "--dangerously-skip-permissions"
	nativeSubagentTool     = "Agent"
)

func claudeBypassArgs() []string {
	return []string{"--permission-mode", claudeBypassModeName}
}

func resumeBypass(cfg Config, harness string) (args, env []string) {
	if !cfg.AllowBypass {
		return nil, nil
	}
	switch harness {
	case HarnessClaude:
		return claudeBypassArgs(), []string{claudeBypassEnv}
	case HarnessCodex:
		return []string{codexBypassFlag}, nil
	case HarnessAgy:
		return []string{agySkipPermissionsFlag}, nil
	}
	return nil, nil
}

func (hc HarnessCommand) withEnvInArgs() HarnessCommand {
	if len(hc.Env) > 0 {
		hc.Args = slices.Concat([]string{"env"}, hc.Env, hc.Args)
		hc.Env = nil
	}
	return hc
}

type StartOption func(*startOptions)

type startOptions struct {
	relajoMCP *relajoMCPServer
	profile   *Profile
	resumeID  string
}

type relajoMCPServer struct {
	relBinary string
	dbPath    string
}

func WithRelajoMCP(relBinary, dbPath string) StartOption {
	return func(options *startOptions) {
		options.relajoMCP = &relajoMCPServer{relBinary: relBinary, dbPath: dbPath}
	}
}

func WithProfile(profile Profile) StartOption {
	return func(options *startOptions) {
		options.profile = &profile
	}
}

func WithResume(sessionID string) StartOption {
	return func(options *startOptions) {
		options.resumeID = sessionID
	}
}

func claudeScopeArgs(profile Profile) (tools, scope []string) {
	toolList, systemPrompt := DefaultWorkerTools, cmp.Or(profile.SystemPrompt, DefaultWorkerSystemPrompt)
	if profile.Tools != nil {
		toolList = strings.Join(profile.Tools, ",")
	}
	if !profile.Skills {
		scope = append(scope, "--disable-slash-commands")
	}
	if profile.SettingSources != nil {
		scope = append(scope, "--setting-sources", strings.Join(profile.SettingSources, ","))
	}
	disallowed := append([]string{nativeSubagentTool}, profile.DisallowedTools...)
	scope = append(scope, "--system-prompt", systemPrompt, "--disallowedTools", strings.Join(disallowed, ","))
	return []string{"--tools", toolList}, scope
}

func (hc *HarnessCommand) disableRelajoMCP(harness string) {
	switch harness {
	case HarnessClaude:
		hc.Args = append(hc.Args, "--strict-mcp-config")
	case HarnessCodex:
		hc.Args = append(hc.Args,
			"-c", "mcp_servers.relajo.enabled=false",
			"-c", `mcp_servers.relajo.command="rel"`,
		)
	case HarnessAgy:
		hc.UsesLeanAgent = true
		hc.Args = append(hc.Args, "--agent", leanAgentName)
	}
}

func leafWorkerResume(sess Session) HarnessCommand {
	var hc HarnessCommand
	if sess.Kind == KindWorker && !sess.RelajoMCP {
		hc.disableRelajoMCP(sess.Harness)
	}
	return hc
}

func (s relajoMCPServer) claudeConfig() (string, error) {
	config, err := json.Marshal(map[string]any{mcpServersKey: map[string]any{
		relNamedHook: map[string]any{"type": "stdio", "command": s.relBinary, "args": mcpArguments(s.dbPath)},
	}})
	return string(config), err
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

func SelectModel(cfg Config, harness, model, effort string) (string, string, error) {
	level, err := ValidateEffort(effort)
	if err != nil {
		return "", "", err
	}
	if model == "" {
		model = cheapModelOrCLIDefault(cfg, harness)
	}
	return model, level, nil
}

func cheapModelOrCLIDefault(cfg Config, harness string) string {
	model, err := ConfiguredModel(cfg, harness, TierCheap)
	if err != nil {
		return ""
	}
	return model
}

func BuildResumeCommand(cfg Config, sess Session, message, effort string) (HarnessCommand, error) {
	if message != "" {
		if !ValidHarness(sess.Harness) {
			return HarnessCommand{}, fmt.Errorf("unsupported harness %q", sess.Harness)
		}
		model, level, err := SelectModel(cfg, sess.Harness, sess.Model, effort)
		if err != nil {
			return HarnessCommand{}, err
		}
		bypassArgs, bypassEnv := resumeBypass(cfg, sess.Harness)
		hc, err := buildHeadlessResumeCommand(sess, sess.ID, message, append(modelSelectionArgs(sess.Harness, model, level), bypassArgs...))
		if err != nil {
			return HarnessCommand{}, err
		}
		hc.Env = append(hc.Env, bypassEnv...)
		return hc, nil
	}
	if !ValidHarness(sess.Harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", sess.Harness)
	}
	if effort != "" {
		if _, err := ValidateEffort(effort); err != nil {
			return HarnessCommand{}, err
		}
	}
	sessionID, err := harnessSessionID(sess.Harness, sess.ID)
	if err != nil {
		return HarnessCommand{}, err
	}
	bypassArgs, bypassEnv := resumeBypass(cfg, sess.Harness)
	selection := append(modelSelectionArgs(sess.Harness, sess.Model, effort), bypassArgs...)
	var args []string
	switch sess.Harness {
	case HarnessClaude:
		args = append([]string{"claude"}, selection...)
		args = append(args, "--resume", sessionID)
	case HarnessCodex:
		args = append([]string{"codex", "resume"}, selection...)
		args = append(args, sessionID)
	case HarnessAgy:
		args = append([]string{"agy", "--conversation", sessionID}, selection...)
	}
	return HarnessCommand{Args: args, Env: bypassEnv, Session: sessionID}, nil
}

func buildCodexQueueCommand(sess Session, message string) (HarnessCommand, error) {
	threadID, err := harnessSessionID(HarnessCodex, sess.ID)
	if err != nil {
		return HarnessCommand{}, err
	}
	hc := leafWorkerResume(sess)
	hc.Args = slices.Concat([]string{"codex", "queue", "--thread", threadID, "--message", message, "--resume"}, hc.Args)
	return hc, nil
}

func buildHeadlessResumeCommand(sess Session, sessionID, message string, selection []string) (HarnessCommand, error) {
	harness := sess.Harness
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	sessionID, err := harnessSessionID(harness, sessionID)
	if err != nil {
		return HarnessCommand{}, err
	}
	hc := leafWorkerResume(sess)
	selection = slices.Concat(selection, hc.Args)
	var args []string
	switch harness {
	case HarnessClaude:
		args = append([]string{"claude", "--print", "--resume", sessionID, message}, selection...)
	case HarnessCodex:
		args = append([]string{"codex", "exec", "resume", "--skip-git-repo-check"}, selection...)
		args = append(args, sessionID, message)
	case HarnessAgy:
		args = append([]string{"agy", "--print", message, "--conversation", sessionID}, selection...)
	}
	hc.Args = args
	return hc, nil
}

func modelSelectionArgs(harness, model, effort string) []string {
	var args []string
	if model != "" {
		args = append(args, "--model", model)
	}
	switch {
	case effort == "":
	case harness == HarnessCodex:
		args = append(args, "-c", "model_reasoning_effort="+effort)
	default:
		args = append(args, effortFlagArgs(model, effort)...)
	}
	return args
}

func effortFlagArgs(model, effort string) []string {
	for _, suffix := range []string{"-low", "-medium", "-high", "-xhigh"} {
		if strings.HasSuffix(model, suffix) {
			return nil
		}
	}
	return []string{"--effort", effort}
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

func BuildStartCommand(harness, model, effort, prompt, sessionID string, cfg Config, opts ...StartOption) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	level, err := ValidateEffort(effort)
	if err != nil {
		return HarnessCommand{}, err
	}
	var options startOptions
	for _, apply := range opts {
		apply(&options)
	}
	if options.profile != nil && harness != HarnessClaude {
		return HarnessCommand{}, fmt.Errorf("profile %q needs a %s worker, not %q", options.profile.Name, HarnessClaude, harness)
	}
	hc := HarnessCommand{
		Env: []string{"RELAJO_ROLE=worker"},
	}
	switch harness {
	case HarnessClaude:
		sessionID = cmp.Or(options.resumeID, sessionID)
		if sessionID == "" {
			sessionID = uuid.NewString()
		}
		hc.Session = sessionID
		hc.Env = append(hc.Env, "ENABLE_PROMPT_CACHING_1H=1", "RELAJO_SESSION="+sessionID)
		if strings.Contains(strings.ToLower(model), "haiku") {
			hc.Env = append(hc.Env, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000")
		}
		var profile Profile
		if options.profile != nil {
			profile = *options.profile
		}
		toolArgs, scopeArgs := claudeScopeArgs(profile)
		hc.Args = append([]string{
			"claude",
			"--print",
			"--output-format", "stream-json",
			"--verbose",
		}, toolArgs...)
		hc.disableRelajoMCP(harness)
		if options.relajoMCP != nil {
			config, err := options.relajoMCP.claudeConfig()
			if err != nil {
				return HarnessCommand{}, err
			}
			hc.Args = append(hc.Args, "--mcp-config", config)
		}
		hc.Args = append(hc.Args, scopeArgs...)
		if cfg.AllowBypass {
			hc.Env = append(hc.Env, claudeBypassEnv)
			hc.Args = append(hc.Args, claudeBypassArgs()...)
		} else {
			hc.Args = append(hc.Args, "--permission-mode", "auto")
		}
		hc.Args = append(hc.Args, effortFlagArgs(model, level)...)
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		sessionFlag := "--session-id"
		if options.resumeID != "" {
			sessionFlag = "--resume"
		}
		hc.Args = append(hc.Args, sessionFlag, sessionID, prompt)
	case HarnessCodex:
		hc.Args = []string{
			"codex",
			"exec",
			"--json",
			"--skip-git-repo-check",
			"-c", "features.multi_agent=false",
			"-c", "model_reasoning_effort=" + level,
		}
		if options.relajoMCP == nil {
			hc.disableRelajoMCP(harness)
		}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, codexBypassFlag)
		} else {
			hc.Args = append(hc.Args, "--approve-for-me")
		}
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		if options.resumeID != "" {
			hc.Session = options.resumeID
			hc.Args = append(hc.Args, "resume", options.resumeID)
		}
		hc.Args = append(hc.Args, prompt)
	case HarnessAgy:
		hc.Args = []string{"agy", "--print", prompt, "--output-format", "stream-json"}
		if options.relajoMCP == nil {
			hc.disableRelajoMCP(harness)
		}
		if cfg.AllowBypass {
			hc.Args = append(hc.Args, agySkipPermissionsFlag)
		} else {
			hc.Args = append(hc.Args, "--mode", "auto")
		}
		hc.Args = append(hc.Args, effortFlagArgs(model, level)...)
		if model != "" {
			hc.Args = append(hc.Args, "--model", model)
		}
		if options.resumeID != "" {
			hc.Session = options.resumeID
			hc.Args = append(hc.Args, "--conversation", options.resumeID)
		}
		hc.Warnings = append(hc.Warnings, "agy has no switch to disable subagents")
	}
	return hc, nil
}
