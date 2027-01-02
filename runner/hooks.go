package runner

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	HookPreToolUse       = "pre-tool-use"
	HookPostToolUse      = "post-tool-use"
	HookPreCompact       = "pre-compact"
	HookPostCompact      = "post-compact"
	HookStop             = "stop"
	HookUserPromptSubmit = "user-prompt-submit"
	HookPreInvocation    = "pre-invocation"
	HookSessionStart     = "session-start"
	HookSessionEnd       = "session-end"
	relNamedHook         = "relajo"
	peerReplyHint        = "Reply to a peer with relajo_message, not a native send tool."
	agySubagentTool      = "invoke_subagent"
	agyShellTool         = "run_command"
	claudeSubagentTools  = "Agent|Task"
	relajoRedirect       = "use " + toolSpawn + " to delegate and " + toolWait + " to wait"
)

type HookInput struct {
	SessionID          string         `json:"session_id"`
	ConversationID     string         `json:"conversation_id"`
	Cwd                string         `json:"cwd"`
	HookEventName      string         `json:"hook_event_name"`
	ToolName           string         `json:"tool_name"`
	ToolInput          map[string]any `json:"tool_input"`
	ToolResponse       any            `json:"tool_response"`
	TranscriptPath     string         `json:"transcript_path,omitempty"`
	Harness            string         `json:"harness,omitempty"`
	Model              string         `json:"model,omitempty"`
	Kind               string         `json:"kind,omitempty"`
	Provider           string         `json:"provider,omitempty"`
	CacheMode          string         `json:"cache_mode,omitempty"`
	Prompt             string         `json:"prompt,omitempty"`
	Source             string         `json:"source,omitempty"`
	InputTokens        int64          `json:"input_tokens,omitempty"`
	OutputTokens       int64          `json:"output_tokens,omitempty"`
	ContextTokens      int64          `json:"context_tokens,omitempty"`
	CacheReadTokens    *int64         `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens   *int64         `json:"cache_write_tokens,omitempty"`
	ReasoningTokens    *int64         `json:"reasoning_tokens,omitempty"`
	CostUSD            *float64       `json:"cost_usd,omitempty"`
	Usage              *TokenUsage    `json:"usage,omitempty"`
	CamelCase          bool           `json:"-"`
	RootConversationID string         `json:"-"`
	AgentID            string         `json:"agent_id,omitempty"`
	JobID              string         `json:"-"`
	PermissionMode     string         `json:"permission_mode,omitempty"`
	MessagingSocket    string         `json:"-"`
}

func (in HookInput) ReportedUsage() TokenUsage {
	var u TokenUsage
	if in.Usage != nil {
		u = *in.Usage
	}
	if u.InputTokens == nil && in.InputTokens > 0 {
		v := in.InputTokens
		u.InputTokens = &v
	}
	if u.OutputTokens == nil && in.OutputTokens > 0 {
		v := in.OutputTokens
		u.OutputTokens = &v
	}
	if u.CacheReadTokens == nil && in.CacheReadTokens != nil {
		v := *in.CacheReadTokens
		u.CacheReadTokens = &v
	}
	if u.CacheWriteTokens == nil && in.CacheWriteTokens != nil {
		v := *in.CacheWriteTokens
		u.CacheWriteTokens = &v
	}
	if u.ReasoningTokens == nil && in.ReasoningTokens != nil {
		v := *in.ReasoningTokens
		u.ReasoningTokens = &v
	}
	if u.CostUSD == nil && in.CostUSD != nil {
		v := *in.CostUSD
		u.CostUSD = &v
	}
	return u
}

func (in HookInput) EffectiveSessionID(fallback string) string {
	if in.SessionID != "" {
		return in.SessionID
	}
	if in.ConversationID != "" {
		return in.ConversationID
	}
	return fallback
}

type hookResponse struct {
	HookSpecificOutput any `json:"hookSpecificOutput"`
}

type preToolUseOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason"`
}

type postToolUseOutput struct {
	HookEventName        string `json:"hookEventName"`
	UpdatedMCPToolOutput string `json:"updatedMCPToolOutput,omitempty"`
	AdditionalContext    string `json:"additionalContext,omitempty"`
}

type claudeHookDef struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

type claudeHookEntry struct {
	Matcher string          `json:"matcher,omitempty"`
	Hooks   []claudeHookDef `json:"hooks"`
}

type additionalContextOutput struct {
	HookEventName     string `json:"hookEventName"`
	AdditionalContext string `json:"additionalContext"`
}

type hookSpec struct {
	eventName string
	matcher   string
	subcmd    string
}

func InstallClaudeHooks(projectDir, relBin, dbPath string) error {
	return installProjectHooks(projectDir, filepath.Join(".claude", "settings.local.json"), relBin, dbPath, claudeHookSpecs())
}

func claudeHookSpecs() []hookSpec {
	return []hookSpec{
		{"PreToolUse", "Bash|" + claudeSendTool + "|" + claudeSubagentTools, HookPreToolUse},
		{"PostToolUse", "*", HookPostToolUse},
		{"PreCompact", "", HookPreCompact},
		{"SessionStart", "compact", HookPostCompact},
		{"Stop", "", HookStop},
		{"UserPromptSubmit", "", HookUserPromptSubmit},
	}
}

func agyHookSpecs() []hookSpec {
	return []hookSpec{
		{"PreToolUse", agySendTool + "|" + agySubagentTool + "|" + agyShellTool, HookPreToolUse},
		{"PreInvocation", "", HookPreInvocation},
		{"Stop", "", HookStop},
	}
}

func InstallAgyHooks(projectDir, relBin, dbPath string) error {
	return installProjectHooks(projectDir, filepath.Join(".agents", "hooks.json"), relBin, dbPath, agyHookSpecs())
}

func InstallGlobalClaudeHooks(relBin, dbPath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return installProjectHooks(home, filepath.Join(".claude", "settings.json"), relBin, dbPath, claudeHookSpecs())
}

func InstallGlobalAgyHooks(relBin, dbPath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return installNamedHook(filepath.Join(home, ".gemini", "config", "hooks.json"), relBin, dbPath, agyHookSpecs())
}

func installNamedHook(settingsPath, relBin, dbPath string, desired []hookSpec) error {
	relBin, err := resolveRelBin(relBin)
	if err != nil {
		return err
	}
	root, err := readHookSettings(settingsPath)
	if err != nil {
		return err
	}
	if err := mergeNamedHook(root, relBin, dbPath, desired); err != nil {
		return err
	}
	return writeHookSettings(settingsPath, root)
}

func mergeNamedHook(root map[string]any, relBin, dbPath string, desired []hookSpec) error {
	events := map[string]any{}
	for _, d := range desired {
		handlers := []claudeHookDef{{Type: "command", Command: hookCommand(relBin, dbPath, d.subcmd)}}
		if d.matcher == "" {
			events[d.eventName] = handlers
		} else {
			events[d.eventName] = []claudeHookEntry{{Matcher: d.matcher, Hooks: handlers}}
		}
	}
	root[relNamedHook] = events
	return removeMatcherStyleRelHooks(root, relBin, desired)
}

func removeMatcherStyleRelHooks(root map[string]any, relBin string, desired []hookSpec) error {
	hooksMap, err := objectAt(root, "hooks")
	if err != nil || len(hooksMap) == 0 {
		return err
	}
	for _, d := range desired {
		rawList, ok := hooksMap[d.eventName].([]any)
		if !ok {
			continue
		}
		kept := replaceRelHooks(rawList, relBin, d.subcmd, nil)
		if len(kept) == 0 {
			delete(hooksMap, d.eventName)
		} else {
			hooksMap[d.eventName] = kept
		}
	}
	if len(hooksMap) == 0 {
		delete(root, "hooks")
	}
	return nil
}

func objectAt(root map[string]any, key string) (map[string]any, error) {
	raw, present := root[key]
	if !present || raw == nil {
		return map[string]any{}, nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%q: got %T, want an object", key, raw)
	}
	return object, nil
}

func replaceRelHooks(entries []any, relBin, subcmd string, replacement *claudeHookEntry) []any {
	var kept []any
	placed := replacement == nil
	for _, item := range entries {
		entry, ok := item.(map[string]any)
		if !ok {
			kept = append(kept, item)
			continue
		}
		hooks, _ := entry["hooks"].([]any)
		var others []any
		for _, hook := range hooks {
			if !isRelHook(hook, relBin, subcmd) {
				others = append(others, hook)
			}
		}
		switch {
		case len(others) == len(hooks):
			kept = append(kept, item)
		case len(others) > 0:
			trimmed := maps.Clone(entry)
			trimmed["hooks"] = others
			kept = append(kept, trimmed)
		case !placed:
			kept = append(kept, *replacement)
			placed = true
		}
	}
	if !placed {
		kept = append(kept, *replacement)
	}
	return kept
}

func isRelHook(hook any, relBin, subcmd string) bool {
	m, ok := hook.(map[string]any)
	if !ok {
		return false
	}
	command, _ := m["command"].(string)
	if !strings.HasSuffix(command, " hook run "+subcmd) {
		return false
	}
	program := filepath.Base(commandProgram(command))
	return program == "rel" || program == filepath.Base(relBin)
}

func commandProgram(command string) string {
	if quoted, found := strings.CutPrefix(command, "'"); found {
		program, _, _ := strings.Cut(quoted, "'")
		return program
	}
	program, _, _ := strings.Cut(command, " ")
	return program
}

func resolveRelBin(relBin string) (string, error) {
	if relBin != "" {
		return relBin, nil
	}
	return os.Executable()
}

func hookCommand(relBin, dbPath, subcmd string) string {
	parts := []string{shellQuote(relBin)}
	if dbPath != "" {
		parts = append(parts, "--db", shellQuote(dbPath))
	}
	parts = append(parts, "hook", "run", subcmd)
	return strings.Join(parts, " ")
}

func readHookSettings(settingsPath string) (map[string]any, error) {
	data, err := os.ReadFile(settingsPath)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return parseHookSettings(settingsPath, data)
}

func parseHookSettings(settingsPath string, data []byte) (map[string]any, error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(data)) == 0 {
		return root, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse %s: %w", settingsPath, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse %s: got content after the JSON object, want end of file", settingsPath)
	}
	if root == nil {
		return nil, fmt.Errorf("parse %s: got null, want an object", settingsPath)
	}
	return root, nil
}

func encodeHookSettings(root map[string]any) ([]byte, error) {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	return encoded.Bytes(), nil
}

func writeHookSettings(settingsPath string, root map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return err
	}
	encoded, err := encodeHookSettings(root)
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath, encoded, 0o644)
}

func installProjectHooks(projectDir, relPath, relBin, dbPath string, desired []hookSpec) error {
	if projectDir == "" {
		var err error
		projectDir, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	relBin, err := resolveRelBin(relBin)
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(projectDir, relPath)
	root, err := readHookSettings(settingsPath)
	if err != nil {
		return err
	}
	if err := mergeProjectHooks(root, relBin, dbPath, desired); err != nil {
		return err
	}
	return writeHookSettings(settingsPath, root)
}

func mergeProjectHooks(root map[string]any, relBin, dbPath string, desired []hookSpec) error {
	hooksMap, err := objectAt(root, "hooks")
	if err != nil {
		return err
	}
	for _, d := range desired {
		rawList, ok := hooksMap[d.eventName].([]any)
		if !ok && hooksMap[d.eventName] != nil {
			return fmt.Errorf("hooks.%s: got %T, want a list", d.eventName, hooksMap[d.eventName])
		}
		hooksMap[d.eventName] = replaceRelHooks(rawList, relBin, d.subcmd, &claudeHookEntry{
			Matcher: d.matcher,
			Hooks:   []claudeHookDef{{Type: "command", Command: hookCommand(relBin, dbPath, d.subcmd)}},
		})
	}
	root["hooks"] = hooksMap
	return nil
}

func HandlePreToolUse(in HookInput, role string) ([]byte, error) {
	return HandlePreToolUseWithStore(context.Background(), nil, in, role, DefaultNamespace)
}

func HandlePreToolUseWithStore(ctx context.Context, store *Store, in HookInput, role, namespace string) ([]byte, error) {
	refusal, err := preToolUseRefusal(ctx, store, in, role, namespace)
	if err != nil {
		return nil, err
	}
	return answerPreToolUse(in, refusal)
}

func preToolUseRefusal(ctx context.Context, store *Store, in HookInput, role, namespace string) (string, error) {
	coordinates := role == RoleCoordinator || role == RoleOrchestrator
	deniedSubagent := coordinates && isNativeSubagentTool(in.ToolName)
	shellCall := in.ToolName == "" || in.ToolName == "Bash"
	cmd, _ := in.ToolInput["command"].(string)
	if coordinates && in.CamelCase && in.ToolName == agyShellTool {
		shellCall = true
		cmd, _ = in.ToolInput["CommandLine"].(string)
	}
	recipient, nativeSend := nativeSendRecipient(in)
	if !nativeSend && (role == RoleDirect || (!deniedSubagent && (!shellCall || cmd == ""))) {
		return "", nil
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	harness := in.Harness
	if harness == "" {
		harness = HarnessClaude
	}
	sessID := in.EffectiveSessionID("")
	logGuardEvent := func(kind, rule, reason string, extra map[string]any) {
		if store == nil {
			return
		}
		detail := map[string]any{
			"rule":    rule,
			"command": cmd,
			"role":    role,
		}
		for k, v := range extra {
			detail[k] = v
		}
		_, _ = store.RecordEvent(ctx, Event{
			Namespace: namespace,
			SessionID: sessID,
			Harness:   harness,
			Kind:      kind,
			Reason:    reason,
			Detail:    detail,
		})
	}
	if nativeSend {
		refusal, err := nativeSendRefusal(ctx, store, in, recipient)
		if err != nil {
			return "", err
		}
		if refusal != "" {
			logGuardEvent(EventGuardDenial, GuardRuleNativePeerSend, refusal, map[string]any{"tool_name": in.ToolName, "recipient": recipient})
		}
		return refusal, nil
	}
	if deniedSubagent {
		reason := fmt.Sprintf("refused: native subagent tool %s is not allowed in an interactive session outside direct mode; %s", in.ToolName, relajoRedirect)
		logGuardEvent(EventGuardDenial, GuardRuleSpawnAgentDirect, reason, map[string]any{"tool_name": in.ToolName})
		return reason, nil
	}
	rule, reason, destructive := CommandIsDestructiveRepo(cmd)
	if !destructive && coordinates {
		if hardRule, hardReason, blocked := coordinatorHardBlock(cmd); blocked {
			if hardRule == GuardRuleSpawnAgentDirect || hardRule == GuardRuleWorkerSleepLoop {
				logGuardEvent(EventGuardDenial, hardRule, hardReason, nil)
				return hardReason, nil
			}
			rule, reason, destructive = hardRule, hardReason, true
		}
	}
	if destructive {
		if store != nil {
			if ov, found, err := store.FindValidGuardOverride(ctx, cmd, store.nowTime()); err == nil && found {
				logGuardEvent(EventGuardOverride, rule, reason, map[string]any{
					"override_id": ov.ID,
					"approved_by": ov.ApprovedBy,
				})
			} else {
				logGuardEvent(EventGuardDenial, rule, reason, nil)
				return reason, nil
			}
		} else {
			return reason, nil
		}
	}
	if rule, reason, badSleep := CommandIsLongWorkerSleepOrPoll(cmd, DefaultLongSleepThreshold); badSleep {
		logGuardEvent(EventGuardDenial, rule, reason, nil)
		return reason, nil
	}
	if match, spawns := CommandSpawnsAgent(cmd); spawns {
		reason := agentLaunchRefusal(match)
		logGuardEvent(EventGuardDenial, GuardRuleSpawnAgentDirect, reason, nil)
		return reason, nil
	}
	if coordinates && !strings.Contains(cmd, "# direct") && !coordinatorRoutineCommand(cmd) {
		reason := "refused: coordinator shell command requires # direct tag or delegate via relajo_spawn"
		logGuardEvent(EventGuardDenial, GuardRuleCoordinatorDirect, reason, nil)
		return reason, nil
	}
	return "", nil
}

func isNativeSubagentTool(name string) bool {
	switch name {
	case "Agent", "Task", "spawn_agent", agySubagentTool:
		return true
	}
	return false
}

func agentLaunchRefusal(agent string) string {
	return fmt.Sprintf("refused: starting another agent (%s) directly is not allowed; %s", agent, relajoRedirect)
}

func denyPreToolUse(reason string) ([]byte, error) {
	return json.Marshal(hookResponse{
		HookSpecificOutput: preToolUseOutput{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "deny",
			PermissionDecisionReason: reason,
		},
	})
}

func HandlePostToolUse(in HookInput, cfg Config, spoolDir string) ([]byte, error) {
	return HandlePostToolUseWithStore(context.Background(), nil, in, cfg, spoolDir, DefaultNamespace)
}

func HandlePostToolUseWithStore(ctx context.Context, store *Store, in HookInput, cfg Config, spoolDir, namespace string) ([]byte, error) {
	threshold := cfg.SpoolBytes
	if threshold <= 0 {
		threshold = DefaultSpoolBytes
	}
	raw, err := extractSpoolBytes(in.ToolResponse, threshold)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) <= threshold {
		return nil, nil
	}
	if spoolDir == "" {
		spoolDir, err = DefaultSpoolDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(spoolDir, 0o755); err != nil {
		return nil, err
	}
	id, err := NewID("spool")
	if err != nil {
		return nil, err
	}
	spoolPath := filepath.Join(spoolDir, id+".out")
	if err := os.WriteFile(spoolPath, raw, 0o644); err != nil {
		return nil, err
	}
	if store != nil {
		ns := namespace
		if ns == "" {
			ns = DefaultNamespace
		}
		harness := in.Harness
		if harness == "" {
			harness = HarnessClaude
		}
		_, _ = store.RecordEvent(ctx, Event{
			Namespace: ns,
			SessionID: in.EffectiveSessionID(""),
			Harness:   harness,
			Kind:      EventOutputSpool,
			Reason:    fmt.Sprintf("spooled %d bytes", len(raw)),
			Detail: map[string]any{
				"bytes":      len(raw),
				"spool_path": spoolPath,
				"tool_name":  in.ToolName,
			},
		})
	}
	out := postToolUseOutput{
		HookEventName: "PostToolUse",
	}
	if strings.HasPrefix(in.ToolName, "mcp__") {
		out.UpdatedMCPToolOutput = fmt.Sprintf("Output too large (%d bytes). Saved unchanged to %s", len(raw), spoolPath)
		out.AdditionalContext = fmt.Sprintf("Tool output (%d bytes) saved unchanged to %s.", len(raw), spoolPath)
	} else {
		out.AdditionalContext = fmt.Sprintf("Tool output (%d bytes) saved unchanged to %s. Hook cannot replace this tool output.", len(raw), spoolPath)
	}
	return json.Marshal(hookResponse{HookSpecificOutput: out})
}

func extractSpoolBytes(resp any, threshold int64) ([]byte, error) {
	if resp == nil {
		return nil, nil
	}
	switch v := resp.(type) {
	case string:
		return []byte(v), nil
	case map[string]any:
		for _, key := range []string{"stdout", "output", "content", "result", "stderr"} {
			if s, ok := v[key].(string); ok && int64(len(s)) > threshold {
				return []byte(s), nil
			}
		}
		return json.Marshal(v)
	default:
		return json.Marshal(v)
	}
}

func sessionFromHookInput(in HookInput, envSession, runtimeState string) Session {
	harness := in.Harness
	if !ValidHarness(harness) {
		harness = HarnessClaude
	}
	sess := Session{
		ID:            in.EffectiveSessionID(envSession),
		JobID:         in.JobID,
		Harness:       harness,
		Transcript:    in.TranscriptPath,
		Cwd:           in.Cwd,
		Model:         in.Model,
		Kind:          in.Kind,
		Provider:      in.Provider,
		CacheMode:     in.CacheMode,
		FirstPrompt:   in.Prompt,
		InputTokens:   in.InputTokens,
		OutputTokens:  in.OutputTokens,
		ContextTokens: in.ContextTokens,
		RuntimeState:  runtimeState,
	}
	if in.isClaudePayload() {
		sess.PermissionMode = in.PermissionMode
		sess.PeerSocket = in.MessagingSocket
	}
	return sess
}

func (s *Store) withAgyTranscriptCounts(ctx context.Context, sess Session) (Session, error) {
	if sess.Harness != HarnessAgy {
		return sess, nil
	}
	totals, err := s.scanTranscript(ctx, sess.Harness, sess.Transcript)
	if err != nil {
		return Session{}, err
	}
	sess.CompactionCount = totals.Compactions
	sess.UserTurnCount = totals.UserTurns
	return sess, nil
}

func (in HookInput) isClaudePayload() bool {
	return !in.CamelCase && in.SessionID != "" && (in.Harness == "" || in.Harness == HarnessClaude)
}

func HandleSessionStart(ctx context.Context, store *Store, in HookInput, envSession string) error {
	sess := sessionFromHookInput(in, envSession, RuntimeStarting)
	if sess.ID == "" {
		return nil
	}
	sess.StartedAt = store.nowUnix()
	return store.RecordSessionHookEvent(ctx, sess, false, false, false, false)
}

func HandleSessionEnd(ctx context.Context, store *Store, in HookInput, envSession string) error {
	sess := sessionFromHookInput(in, envSession, RuntimeEnded)
	if sess.ID == "" {
		return nil
	}
	if err := store.RecordSessionHookEvent(ctx, sess, false, false, false, true); err != nil {
		return err
	}
	return store.RecordSessionUsage(ctx, sess.ID, in.ReportedUsage())
}

func RecordHookSessionActivity(ctx context.Context, store *Store, in HookInput, envSession string, incUserTurn, isTool bool) error {
	sess := sessionFromHookInput(in, envSession, RuntimeBusy)
	if sess.ID == "" {
		return nil
	}
	if sess.Harness == HarnessAgy {
		incUserTurn = false
	}
	sess, err := store.withAgyTranscriptCounts(ctx, sess)
	if err != nil {
		return err
	}
	if err := store.RecordSessionHookEvent(ctx, sess, incUserTurn, isTool, false, false); err != nil {
		return err
	}
	if err := store.recordConversationRoot(ctx, sess.ID, in.RootConversationID); err != nil {
		return err
	}
	return store.RecordSessionUsage(ctx, sess.ID, in.ReportedUsage())
}

func HandlePostCompact(ctx context.Context, store *Store, cfg Config, extractor CommitmentExtractor, in HookInput, envSession string) ([]byte, error) {
	sessID := in.EffectiveSessionID(envSession)
	if store == nil || sessID == "" {
		return nil, nil
	}
	if err := store.EndSessionCompaction(ctx, sessID); err != nil {
		return nil, err
	}
	reminder, err := BuildPostCompactionReminder(ctx, store, cfg, extractor, sessID, in.TranscriptPath)
	if err != nil || reminder == "" {
		return nil, err
	}
	eventName := "SessionStart"
	if in.HookEventName != "" {
		eventName = in.HookEventName
	}
	return json.Marshal(hookResponse{
		HookSpecificOutput: additionalContextOutput{
			HookEventName:     eventName,
			AdditionalContext: reminder,
		},
	})
}

func countCompactionOnce(ctx context.Context, store *Store, in HookInput, now time.Time) error {
	_, err := store.GetSession(ctx, in.SessionID)
	if errors.Is(err, sql.ErrNoRows) {
		err = store.RecordSessionHookEvent(ctx, sessionFromHookInput(in, "", ""), false, false, false, false)
	}
	if err != nil {
		return err
	}
	counted, err := store.IncrementSessionCompaction(ctx, in.SessionID, now.Unix())
	if err != nil || !counted {
		return err
	}
	sess, err := store.GetSession(ctx, in.SessionID)
	if err != nil {
		return err
	}
	harness := in.Harness
	if harness == "" {
		harness = sess.Harness
	}
	_, _ = store.RecordEvent(ctx, Event{
		Namespace: cmp.Or(sess.Namespace, DefaultNamespace),
		SessionID: in.SessionID,
		Harness:   harness,
		Kind:      EventCompaction,
		Reason:    "pre-compact",
		CreatedAt: now.Unix(),
	})
	return nil
}

func HandlePreCompact(ctx context.Context, store *Store, cfg Config, in HookInput, now time.Time) (string, error) {
	if in.SessionID != "" {
		if err := countCompactionOnce(ctx, store, in, now); err != nil {
			return "", err
		}
		_, _ = ExtractSessionCommitments(ctx, store, cfg, nil, in.SessionID, ExtractCommitmentsOptions{
			TranscriptPath: in.TranscriptPath,
			Trigger:        "pre-compact",
			Now:            now,
		})
	}
	jobID, err := store.FindJobForSession(ctx, in.SessionID)
	if err != nil {
		return "", err
	}
	if jobID == "" {
		return "", nil
	}
	promises, err := store.ListOpenPromises(ctx, jobID)
	if err != nil {
		return "", err
	}
	if len(promises) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("Open promises:\n")
	for _, p := range promises {
		b.WriteString("- ")
		b.WriteString(p.Body)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func isPeerMessage(m Message) bool {
	return m.Kind == messageKindPeer && m.SenderSessionID != ""
}

func FormatMessages(msgs []Message) string {
	if len(msgs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Messages:\n")
	for _, m := range msgs {
		sender := m.SenderSessionID
		if sender == "" {
			sender = "unknown"
		}
		fmt.Fprintf(&b, "- [%s] from %s: %s\n", m.ID, sender, m.Body)
	}
	if slices.ContainsFunc(msgs, isPeerMessage) {
		b.WriteString(peerReplyHint + "\n")
	}
	return b.String()
}

func deliverMessagesForHook(ctx context.Context, store *Store, eventName, sessionID string) ([]byte, error) {
	if store == nil || sessionID == "" {
		return nil, nil
	}
	msgs, err := store.TakeUndeliveredMessages(ctx, sessionID)
	if err != nil || len(msgs) == 0 {
		return nil, err
	}
	return json.Marshal(hookResponse{
		HookSpecificOutput: additionalContextOutput{
			HookEventName:     eventName,
			AdditionalContext: FormatMessages(msgs),
		},
	})
}

func HandleUserPromptSubmit(ctx context.Context, store *Store, in HookInput, envSession string) ([]byte, error) {
	return deliverMessagesForHook(ctx, store, "UserPromptSubmit", in.EffectiveSessionID(envSession))
}

func HandlePreInvocation(ctx context.Context, store *Store, in HookInput, envSession string) ([]byte, error) {
	return deliverMessagesForHook(ctx, store, "PreInvocation", in.EffectiveSessionID(envSession))
}

func HandlePreTurnWithCommitments(ctx context.Context, store *Store, cfg Config, extractor CommitmentExtractor, eventName string, in HookInput, envSession string) ([]byte, error) {
	sections, err := takePreTurnSections(ctx, store, cfg, extractor, in, envSession)
	if err != nil || len(sections) == 0 {
		return nil, err
	}
	return json.Marshal(hookResponse{
		HookSpecificOutput: additionalContextOutput{
			HookEventName:     eventName,
			AdditionalContext: strings.Join(sections, "\n"),
		},
	})
}

func takePreTurnSections(ctx context.Context, store *Store, cfg Config, extractor CommitmentExtractor, in HookInput, envSession string) ([]string, error) {
	sessID := in.EffectiveSessionID(envSession)
	if store == nil || sessID == "" {
		return nil, nil
	}
	var sections []string
	sess, err := store.GetSession(ctx, sessID)
	if err == nil {
		transcriptPath := in.TranscriptPath
		if transcriptPath == "" {
			transcriptPath = sess.Transcript
		}
		if pending, _ := store.pendingCompactionInjection(ctx, sess, transcriptPath); pending {
			reminder, remErr := BuildPostCompactionReminder(ctx, store, cfg, extractor, sessID, transcriptPath)
			if remErr != nil {
				return nil, remErr
			}
			if reminder != "" {
				sections = append(sections, reminder)
			}
		} else if transcriptPath != "" {
			_, _ = ExtractSessionCommitments(ctx, store, cfg, extractor, sessID, ExtractCommitmentsOptions{
				TranscriptPath: transcriptPath,
				Trigger:        "delta",
				Now:            time.Now(),
			})
		}
	}
	msgs, err := store.TakeUndeliveredMessages(ctx, sessID)
	if err != nil {
		return nil, err
	}
	if len(msgs) > 0 {
		sections = append(sections, FormatMessages(msgs))
	}
	return sections, nil
}

func HandleStopMessages(ctx context.Context, store *Store, in HookInput, envSession string) ([]byte, error) {
	return deliverMessagesForHook(ctx, store, "Stop", in.EffectiveSessionID(envSession))
}

func AppendPostToolUseMessages(existing []byte, msgText string) ([]byte, error) {
	if msgText == "" {
		return existing, nil
	}
	if len(existing) == 0 {
		return json.Marshal(hookResponse{
			HookSpecificOutput: postToolUseOutput{
				HookEventName:     "PostToolUse",
				AdditionalContext: msgText,
			},
		})
	}
	var parsed struct {
		HookSpecificOutput postToolUseOutput `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(existing, &parsed); err != nil {
		return nil, err
	}
	if parsed.HookSpecificOutput.HookEventName == "" {
		parsed.HookSpecificOutput.HookEventName = "PostToolUse"
	}
	if parsed.HookSpecificOutput.AdditionalContext != "" {
		parsed.HookSpecificOutput.AdditionalContext += "\n" + msgText
	} else {
		parsed.HookSpecificOutput.AdditionalContext = msgText
	}
	return json.Marshal(hookResponse{HookSpecificOutput: parsed.HookSpecificOutput})
}

func HandleStop(ctx context.Context, store *Store, in HookInput) error {
	if sessID := in.EffectiveSessionID(""); sessID != "" {
		sess, err := store.withAgyTranscriptCounts(ctx, sessionFromHookInput(in, "", RuntimeIdle))
		if err != nil {
			return err
		}
		if err := store.RecordSessionHookEvent(ctx, sess, false, false, true, false); err != nil {
			return err
		}
	}
	jobID, err := store.FindJobForSession(ctx, in.SessionID)
	if err != nil {
		return err
	}
	if jobID == "" {
		return nil
	}
	job, err := store.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	if len(job.Checks) == 0 {
		return nil
	}
	cwd := in.Cwd
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	results := make([]CheckResult, 0, len(job.Checks))
	overall := JobCheckPass
	for _, checkCmd := range job.Checks {
		cmd := exec.CommandContext(ctx, "sh", "-c", checkCmd)
		cmd.Dir = cwd
		runErr := cmd.Run()
		exitCode := 0
		if runErr != nil {
			var ee *exec.ExitError
			if errors.As(runErr, &ee) {
				exitCode = ee.ExitCode()
			} else {
				exitCode = 1
			}
			overall = JobCheckFail
		}
		results = append(results, CheckResult{
			Command:  checkCmd,
			ExitCode: exitCode,
		})
	}
	if err := store.RecordJobChecks(ctx, job.ID, overall, results); err != nil {
		return err
	}
	if overall == JobCheckPass && in.SessionID != "" {
		sess, err := store.GetSession(ctx, in.SessionID)
		if err == nil {
			clearedCount := sess.LastEntryCount
			clearedAt := sess.LastEntryAt
			if sess.Transcript != "" {
				if sum, parseErr := ParseTranscript(sess.Harness, sess.Transcript, time.Now(), 0, false); parseErr == nil {
					clearedCount = sum.EntryCount
					if !sum.LastEntryAt.IsZero() {
						clearedAt = sum.LastEntryAt.Unix()
					}
				}
			}
			if err := store.ClearSessionStuck(ctx, in.SessionID, clearedCount, clearedAt); err != nil {
				return err
			}
		}
	}
	return nil
}

func CommandSpawnsAgent(cmd string) (string, bool) {
	for _, seg := range splitShellSegments(cmd) {
		words := skipEnvAssignments(splitShellWords(seg))
		if len(words) == 0 {
			continue
		}
		base := filepath.Base(words[0])
		args := words[1:]
		if base == "claude" {
			for _, a := range args {
				if a == "-p" || a == "--print" {
					return "claude -p", true
				}
			}
		}
		if base == "codex" {
			return "codex", true
		}
		if base == "agy" && len(args) >= 2 && args[0] == "agentapi" && args[1] == "new-conversation" {
			return "agy agentapi new-conversation", true
		}
	}
	return "", false
}

func splitShellSegments(cmd string) []string {
	var segs []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	flush := func() {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			segs = append(segs, s)
		}
		cur.Reset()
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && !inSingle {
			cur.WriteByte(c)
			escaped = true
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(c)
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(c)
			continue
		}
		if !inSingle && !inDouble {
			if c == ';' || c == '\n' {
				flush()
				continue
			}
			if c == '|' {
				flush()
				if i+1 < len(cmd) && cmd[i+1] == '|' {
					i++
				}
				continue
			}
			if c == '&' && i+1 < len(cmd) && cmd[i+1] == '&' {
				flush()
				i++
				continue
			}
		}
		cur.WriteByte(c)
	}
	flush()
	return segs
}

func splitShellWords(seg string) []string {
	var words []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hasContent := false
	flush := func() {
		if hasContent {
			words = append(words, cur.String())
			cur.Reset()
			hasContent = false
		}
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if escaped {
			cur.WriteByte(c)
			hasContent = true
			escaped = false
			continue
		}
		if c == '\\' && !inSingle {
			escaped = true
			hasContent = true
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			hasContent = true
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			hasContent = true
			continue
		}
		if !inSingle && !inDouble && (c == ' ' || c == '\t' || c == '\r') {
			flush()
			continue
		}
		if !inSingle && !inDouble && c == '#' {
			break
		}
		cur.WriteByte(c)
		hasContent = true
	}
	flush()
	return words
}

func skipEnvAssignments(words []string) []string {
	i := 0
	for i < len(words) {
		w := words[i]
		eq := strings.IndexByte(w, '=')
		if eq > 0 && !strings.HasPrefix(w, "-") {
			valid := true
			for j := 0; j < eq; j++ {
				ch := w[j]
				if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9' && j > 0) || ch == '_') {
					valid = false
					break
				}
			}
			if valid {
				i++
				continue
			}
		}
		break
	}
	return words[i:]
}
