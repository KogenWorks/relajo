package runner

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	StateWorking = "working"
	StateIdle    = "idle"
	StateStuck   = "stuck"
	StateGaveUp  = "gave up"
	StateEnded   = "ended"
)

const taskNoticeTag = "<task-notification>"

const (
	agyCheckpointType = "CHECKPOINT"
	agyUserInputType  = "USER_INPUT"
)

const (
	HarnessClaude = "claude"
	HarnessCodex  = "codex"
	HarnessAgy    = "agy"
)

func ValidHarness(h string) bool {
	return h == HarnessClaude || h == HarnessCodex || h == HarnessAgy
}

type TranscriptSummary struct {
	StartedAt               time.Time
	LastEntryAt             time.Time
	LastAction              string
	LastActionAt            time.Time
	FirstPrompt             string
	EntryCount              int
	State                   string
	StuckReason             string
	HasSuccessfulToolResult bool
	HasSuccessfulFileRead   bool
}

type transcriptEvent struct {
	Time          time.Time
	Action        string
	UserText      string
	UserInput     bool
	Compaction    bool
	ToolCall      bool
	ExecutedTool  bool
	ToolKey       string
	CallID        string
	IsFileRead    bool
	ResultCallID  string
	HasResult     bool
	IsError       bool
	SuccessResult bool
	ErrorText     string
}

func ParseTranscript(harness, path string, now time.Time, clearedCount int, previouslyStuck bool) (TranscriptSummary, error) {
	if !ValidHarness(harness) {
		return TranscriptSummary{}, fmt.Errorf("unsupported harness %q", harness)
	}
	f, err := os.Open(path)
	if err != nil {
		return TranscriptSummary{}, err
	}
	defer f.Close()

	var events []transcriptEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return TranscriptSummary{}, fmt.Errorf("%s:%d: invalid json: %w", path, lineNum, err)
		}
		ev := extractEvent(harness, raw)
		events = append(events, ev)
	}
	if err := scanner.Err(); err != nil {
		return TranscriptSummary{}, err
	}

	var sum TranscriptSummary
	sum.EntryCount = len(events)
	if len(events) == 0 {
		sum.State = StateIdle
		return sum, nil
	}
	toolSeen := false
	for _, ev := range events {
		if !ev.Time.IsZero() {
			if sum.StartedAt.IsZero() {
				sum.StartedAt = ev.Time
			}
			sum.LastEntryAt = ev.Time
		}
		isTool := ev.ToolCall || ev.ExecutedTool
		if ev.Action != "" && (isTool || !toolSeen) {
			sum.LastAction = ev.Action
			sum.LastActionAt = ev.Time
		}
		toolSeen = toolSeen || isTool
		if sum.FirstPrompt == "" && !isTaskNotice(ev.UserText) {
			sum.FirstPrompt = ev.UserText
		}
		if ev.SuccessResult {
			sum.HasSuccessfulToolResult = true
		}
	}

	if sum.LastActionAt.IsZero() {
		sum.LastActionAt = sum.LastEntryAt
	}

	readCallIDs := map[string]bool{}
	lastCallWasRead := false
	for _, ev := range events {
		if ev.ToolCall {
			lastCallWasRead = ev.IsFileRead
			if ev.IsFileRead && ev.CallID != "" {
				readCallIDs[ev.CallID] = true
			}
			if ev.HasResult && ev.SuccessResult && ev.IsFileRead {
				sum.HasSuccessfulFileRead = true
			}
			continue
		}
		if ev.HasResult && ev.SuccessResult {
			if ev.IsFileRead {
				sum.HasSuccessfulFileRead = true
			} else if ev.ResultCallID != "" {
				if readCallIDs[ev.ResultCallID] {
					sum.HasSuccessfulFileRead = true
				}
			} else if lastCallWasRead {
				sum.HasSuccessfulFileRead = true
			}
		}
	}

	startIdx := 0
	if clearedCount > 0 && clearedCount <= len(events) {
		startIdx = clearedCount
	}

	stuck := previouslyStuck
	stuckReason := ""
	if stuck {
		stuckReason = "previously stuck"
	}
	compactionStreak := 0
	lastToolErrKey := ""
	consecutiveSameToolErr := 0
	lastPendingToolKey := ""

	for i := startIdx; i < len(events); i++ {
		ev := events[i]
		if ev.Compaction {
			compactionStreak++
			if compactionStreak >= 3 {
				stuck = true
				stuckReason = "3 compactions with no tool call between"
			}
			continue
		}
		if ev.ToolCall {
			compactionStreak = 0
			if ev.ToolKey != "" {
				lastPendingToolKey = ev.ToolKey
			}
			if ev.HasResult {
				if ev.IsError {
					key := ev.ToolKey
					if key == "" {
						key = lastPendingToolKey
					}
					errKey := key + "\x00" + ev.ErrorText
					if errKey == lastToolErrKey {
						consecutiveSameToolErr++
					} else {
						lastToolErrKey = errKey
						consecutiveSameToolErr = 1
					}
					if consecutiveSameToolErr >= 3 {
						stuck = true
						stuckReason = "same tool call and error 3 times in a row"
					}
				} else {
					consecutiveSameToolErr = 0
					lastToolErrKey = ""
					stuck = false
					stuckReason = ""
				}
			}
			continue
		}
		if ev.HasResult {
			compactionStreak = 0
			if ev.IsError {
				key := ev.ToolKey
				if key == "" {
					key = lastPendingToolKey
				}
				errKey := key + "\x00" + ev.ErrorText
				if errKey == lastToolErrKey {
					consecutiveSameToolErr++
				} else {
					lastToolErrKey = errKey
					consecutiveSameToolErr = 1
				}
				if consecutiveSameToolErr >= 3 {
					stuck = true
					stuckReason = "same tool call and error 3 times in a row"
				}
			} else {
				consecutiveSameToolErr = 0
				lastToolErrKey = ""
				stuck = false
				stuckReason = ""
			}
			continue
		}
	}

	if stuck {
		sum.State = StateStuck
		sum.StuckReason = stuckReason
		return sum, nil
	}
	if !sum.LastEntryAt.IsZero() && now.Sub(sum.LastEntryAt) < 5*time.Minute {
		sum.State = StateWorking
		return sum, nil
	}
	sum.State = StateIdle
	return sum, nil
}

func isTaskNotice(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), taskNoticeTag)
}

func extractEvent(harness string, raw map[string]any) transcriptEvent {
	switch harness {
	case HarnessClaude:
		return extractClaudeEvent(raw)
	case HarnessCodex:
		return extractCodexEvent(raw)
	case HarnessAgy:
		return extractAgyEvent(raw)
	default:
		return transcriptEvent{}
	}
}

func extractClaudeEvent(raw map[string]any) transcriptEvent {
	var ev transcriptEvent
	ev.Time = parseTimestamp(raw["timestamp"])
	typ := asString(raw["type"])
	subtype := asString(raw["subtype"])
	if typ != "" && subtype != "" {
		ev.Action = typ + ":" + subtype
	} else {
		ev.Action = typ
	}
	if strings.Contains(strings.ToLower(typ), "compact") || strings.Contains(strings.ToLower(subtype), "compact") {
		ev.Compaction = true
		ev.Action = "compaction"
		return ev
	}
	if msg, ok := raw["message"].(map[string]any); ok {
		if typ == "user" {
			if s, ok := msg["content"].(string); ok && strings.TrimSpace(s) != "" {
				ev.UserText = s
			}
		}
		if items, ok := msg["content"].([]any); ok {
			for _, it := range items {
				m, ok := it.(map[string]any)
				if !ok {
					continue
				}
				itType := asString(m["type"])
				if itType == "text" && typ == "user" && ev.UserText == "" {
					if txt := asString(m["text"]); strings.TrimSpace(txt) != "" {
						ev.UserText = txt
					}
				} else if itType == "tool_use" {
					name := asString(m["name"])
					ev.ToolCall = true
					ev.ToolKey = name + ":" + canonicalJSON(m["input"])
					ev.CallID = asString(m["id"])
					if name == "Read" {
						ev.IsFileRead = true
					}
					if name != "" {
						ev.Action = name
					}
				} else if itType == "tool_result" {
					ev.HasResult = true
					ev.ResultCallID = asString(m["tool_use_id"])
					isErr, _ := m["is_error"].(bool)
					if isErr {
						ev.IsError = true
						ev.ErrorText = extractText(m["content"])
					} else {
						ev.SuccessResult = true
					}
				}
			}
		}
	}
	if tur, ok := raw["toolUseResult"]; ok && tur != nil {
		ev.HasResult = true
		turErr := false
		switch v := tur.(type) {
		case map[string]any:
			if isErr, ok := v["is_error"].(bool); ok && isErr {
				ev.IsError = true
				turErr = true
			}
			if isErr, ok := v["isError"].(bool); ok && isErr {
				ev.IsError = true
				turErr = true
			}
			if errVal, ok := v["error"]; ok && errVal != nil && asString(errVal) != "" {
				ev.IsError = true
				turErr = true
				ev.ErrorText = asString(errVal)
			}
			if ev.IsError && ev.ErrorText == "" {
				ev.ErrorText = extractText(v)
			}
		case string:
			if strings.Contains(strings.ToLower(v), "error") {
				ev.IsError = true
				turErr = true
				ev.ErrorText = v
			}
		}
		if !turErr {
			ev.SuccessResult = true
		}
	}
	return ev
}

func extractCodexEvent(raw map[string]any) transcriptEvent {
	var ev transcriptEvent
	ev.Time = parseTimestamp(raw["timestamp"])
	typ := asString(raw["type"])
	ev.Action = typ
	payload, _ := raw["payload"].(map[string]any)
	item, _ := raw["item"].(map[string]any)
	metadata, _ := raw["metadata"].(map[string]any)
	pType := asString(payload["type"])
	itemType := asString(item["type"])
	if pType != "" {
		ev.Action = pType
	} else if itemType != "" {
		ev.Action = itemType
	}
	if strings.Contains(strings.ToLower(typ), "compact") || strings.Contains(strings.ToLower(pType), "compact") {
		ev.Compaction = true
		ev.Action = "compaction"
		return ev
	}
	if typ == "user" || typ == "user_message" || pType == "user_message" {
		if txt := extractText(payload["message"]); txt != "" {
			ev.UserText = txt
		} else if txt := extractText(raw["message"]); txt != "" {
			ev.UserText = txt
		} else if txt := extractText(payload["content"]); txt != "" {
			ev.UserText = txt
		}
	}
	if typ == "function_call" || pType == "function_call" || typ == "tool_call" || pType == "tool_call" {
		name := asString(payload["name"])
		if name == "" {
			name = asString(raw["name"])
		}
		args := payload["arguments"]
		if args == nil {
			args = payload["input"]
		}
		callID := asString(payload["call_id"])
		if callID == "" {
			callID = asString(payload["id"])
		}
		if callID == "" {
			callID = asString(raw["call_id"])
		}
		ev.ToolCall = true
		ev.CallID = callID
		ev.ToolKey = name + ":" + canonicalJSON(args)
		if isCodexShellTool(name) && commandReadsFile(extractCodexCommand(args)) {
			ev.IsFileRead = true
		}
		if name != "" {
			ev.Action = name
		}
		return ev
	}
	if pType == "custom_tool_call" {
		if name := asString(payload["name"]); name != "" {
			ev.Action = name
			ev.ExecutedTool = true
		}
		return ev
	}
	if typ == "item.completed" && (itemType == "command_execution" || itemType == "tool_call" || itemType == "function_call") {
		ev.HasResult = true
		cmd := asString(item["command"])
		if cmd != "" {
			ev.Action = "command_execution"
			ev.ExecutedTool = true
			if commandReadsFile(cmd) {
				ev.IsFileRead = true
			}
		}
		if code, ok := asInt(item["exit_code"]); ok {
			if code == 0 {
				ev.SuccessResult = true
			} else {
				ev.IsError = true
				ev.ErrorText = fmt.Sprintf("exit_code=%d", code)
			}
			return ev
		}
		status := strings.ToLower(asString(item["status"]))
		if status == "error" || status == "failed" {
			ev.IsError = true
			ev.ErrorText = extractText(item["aggregated_output"])
		}
		return ev
	}
	if typ == "function_call_output" || pType == "function_call_output" || typ == "tool_result" || pType == "tool_result" || typ == "command_output" || pType == "command_output" {
		ev.HasResult = true
		callID := asString(payload["call_id"])
		if callID == "" {
			callID = asString(payload["tool_use_id"])
		}
		if callID == "" {
			callID = asString(raw["call_id"])
		}
		ev.ResultCallID = callID
		status := strings.ToLower(asString(payload["status"]))
		if status == "error" || status == "failed" {
			ev.IsError = true
		}
		if isErr, ok := payload["is_error"].(bool); ok && isErr {
			ev.IsError = true
		}
		if errVal := payload["error"]; errVal != nil && asString(errVal) != "" {
			ev.IsError = true
			ev.ErrorText = asString(errVal)
		}
		if errVal := metadata["error"]; errVal != nil && asString(errVal) != "" {
			ev.IsError = true
			ev.ErrorText = asString(errVal)
		}
		if !ev.IsError {
			if isErr, ok := metadata["is_error"].(bool); ok && isErr {
				ev.IsError = true
			}
		}
		if code, ok := findExitCode(payload, item, metadata, raw); ok {
			if code == 0 && !ev.IsError {
				ev.SuccessResult = true
			} else if code != 0 {
				ev.IsError = true
				if ev.ErrorText == "" {
					ev.ErrorText = fmt.Sprintf("exit_code=%d", code)
				}
			}
		} else if !ev.IsError {
			ev.SuccessResult = true
		}
		if ev.IsError && ev.ErrorText == "" {
			ev.ErrorText = extractText(payload["output"])
		}
		return ev
	}
	return ev
}

func extractAgyEvent(raw map[string]any) transcriptEvent {
	var ev transcriptEvent
	ev.Time = parseTimestamp(raw["created_at"])
	if ev.Time.IsZero() {
		ev.Time = parseTimestamp(raw["timestamp"])
	}
	typ := asString(raw["type"])
	status := strings.ToLower(asString(raw["status"]))
	ev.Action = typ
	if status != "" && typ != "" {
		ev.Action = typ + ":" + status
	}
	if typ == agyCheckpointType || strings.Contains(strings.ToLower(typ), "compact") {
		ev.Compaction = true
		ev.Action = "compaction"
		return ev
	}
	ev.UserInput = typ == agyUserInputType
	if typ == "user" || strings.ToLower(asString(raw["source"])) == "user" {
		if txt := extractText(raw["content"]); txt != "" {
			ev.UserText = txt
		} else if txt := extractText(raw["text"]); txt != "" {
			ev.UserText = txt
		} else if txt := extractText(raw["message"]); txt != "" {
			ev.UserText = txt
		}
	}
	calls, _ := raw["tool_calls"].([]any)
	if len(calls) > 0 {
		ev.ToolCall = true
		itemErr := false
		if m, ok := calls[0].(map[string]any); ok {
			name := agyToolName(m)
			args := m["arguments"]
			if args == nil {
				args = m["args"]
			}
			if args == nil {
				args = m["input"]
			}
			ev.ToolKey = name + ":" + canonicalJSON(args)
			if name == "view_file" {
				ev.IsFileRead = true
			}
			if lastName := agyToolName(calls[len(calls)-1]); lastName != "" {
				ev.Action = lastName
			}
			if errVal := m["error"]; errVal != nil && asString(errVal) != "" {
				ev.HasResult = true
				ev.IsError = true
				itemErr = true
				ev.ErrorText = asString(errVal)
			}
		}
		if status == "error" || status == "failed" {
			ev.HasResult = true
			ev.IsError = true
			if ev.ErrorText == "" {
				ev.ErrorText = extractText(raw["error"])
			}
			if ev.ErrorText == "" {
				ev.ErrorText = extractText(raw["output"])
			}
			if ev.ErrorText == "" {
				ev.ErrorText = status
			}
		} else if !itemErr && (status == "ok" || status == "completed" || status == "success" || status == "done") {
			ev.HasResult = true
			ev.IsError = false
			ev.SuccessResult = true
		}
	}
	return ev
}

func agyToolName(call any) string {
	m, ok := call.(map[string]any)
	if !ok {
		return ""
	}
	if name := asString(m["name"]); name != "" {
		return name
	}
	fn, _ := m["function"].(map[string]any)
	return asString(fn["name"])
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

func findExitCode(maps ...map[string]any) (int, bool) {
	for _, m := range maps {
		if m == nil {
			continue
		}
		if code, ok := asInt(m["exit_code"]); ok {
			return code, true
		}
		if code, ok := asInt(m["exitCode"]); ok {
			return code, true
		}
		if out, ok := m["output"].(map[string]any); ok {
			if code, ok := asInt(out["exit_code"]); ok {
				return code, true
			}
			if code, ok := asInt(out["exitCode"]); ok {
				return code, true
			}
		}
	}
	return 0, false
}

func ExtractCodexThreadID(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return ""
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return ""
	}
	if asString(raw["type"]) != "thread.started" {
		return ""
	}
	if id, ok := raw["thread_id"].(string); ok && id != "" {
		return id
	}
	return ""
}

func ExtractAgyConversationID(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return ""
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return ""
	}
	for _, key := range []string{"conversation_id", "conversationId", "session_id"} {
		if id, ok := raw[key].(string); ok && id != "" {
			return id
		}
	}
	return ""
}

func FindTranscript(harness, id string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return FindTranscriptInHome(harness, id, home)
}

func FindTranscriptInHome(harness, id, home string) string {
	if id == "" || home == "" || !ValidHarness(harness) {
		return ""
	}
	var roots []string
	switch harness {
	case HarnessClaude:
		roots = []string{filepath.Join(home, ".claude", "projects")}
	case HarnessCodex:
		roots = []string{filepath.Join(home, ".codex", "sessions")}
	case HarnessAgy:
		roots = []string{
			filepath.Join(home, ".gemini", "antigravity", "brain", id),
			filepath.Join(home, ".gemini", "antigravity"),
			filepath.Join(home, ".agy"),
		}
	}
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		exact := ""
		match := ""
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if filepath.Ext(path) != ".jsonl" {
				return nil
			}
			base := d.Name()
			if base == id+".jsonl" {
				exact = path
				return filepath.SkipAll
			}
			if match == "" && (strings.Contains(base, id) || strings.Contains(path, string(filepath.Separator)+id+string(filepath.Separator))) {
				match = path
			}
			return nil
		})
		if exact != "" {
			return exact
		}
		if match != "" {
			return match
		}
	}
	return ""
}

func SessionCacheGone(sess Session, now time.Time) (bool, time.Time) {
	lastEntryAt := time.Time{}
	if sess.LastEntryAt > 0 {
		lastEntryAt = time.Unix(sess.LastEntryAt, 0)
	}
	if sess.Transcript != "" {
		sum, err := ParseTranscript(sess.Harness, sess.Transcript, now, sess.StuckClearedCount, sess.State == StateStuck)
		if err == nil && !sum.LastEntryAt.IsZero() {
			lastEntryAt = sum.LastEntryAt
		}
	}
	if lastEntryAt.IsZero() {
		return false, lastEntryAt
	}
	ttl := time.Duration(DefaultCacheTTLMinutes) * time.Minute
	return now.Sub(lastEntryAt) >= ttl, lastEntryAt
}

func SessionProcessExited(sess Session) bool {
	if sess.ExitedAt.Valid && sess.ExitedAt.Int64 > 0 {
		return true
	}
	return sess.PID.Valid && sess.PID.Int64 > 0 && processExited(int(sess.PID.Int64), sess.ProcStartTime)
}

func processExited(pid int, expectedStartTime string) bool {
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return true
	}
	if expectedStartTime == "" {
		return false
	}
	actual, err := ProcessStartTime(pid)
	return err != nil || actual != expectedStartTime
}

func parseTimestamp(v any) time.Time {
	switch t := v.(type) {
	case string:
		if t == "" {
			return time.Time{}
		}
		if parsed, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return parsed
		}
		if parsed, err := time.Parse(time.RFC3339, t); err == nil {
			return parsed
		}
	case float64:
		if t > 1e12 {
			return time.UnixMilli(int64(t))
		}
		if t > 0 {
			return time.Unix(int64(t), 0)
		}
	case int64:
		if t > 1e12 {
			return time.UnixMilli(t)
		}
		if t > 0 {
			return time.Unix(t, 0)
		}
	}
	return time.Time{}
}

func asString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case fmt.Stringer:
		return s.String()
	default:
		if v == nil {
			return ""
		}
		b, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func canonicalJSON(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func extractText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, it := range x {
			if m, ok := it.(map[string]any); ok {
				if txt := asString(m["text"]); txt != "" {
					parts = append(parts, txt)
				}
			} else if s, ok := it.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	case map[string]any:
		if txt := asString(x["error"]); txt != "" {
			return txt
		}
		if txt := asString(x["message"]); txt != "" {
			return txt
		}
		if txt := asString(x["text"]); txt != "" {
			return txt
		}
		return canonicalJSON(x)
	default:
		return ""
	}
}

func isCodexShellTool(name string) bool {
	switch strings.ToLower(name) {
	case "shell", "local_shell", "bash", "exec_command", "shell_command":
		return true
	default:
		return false
	}
}

func extractCodexCommand(args any) string {
	switch v := args.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if strings.HasPrefix(trimmed, "{") {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				return extractCodexCommand(parsed)
			}
		}
		return v
	case map[string]any:
		for _, key := range []string{"command", "cmd"} {
			if c, ok := v[key]; ok {
				switch cv := c.(type) {
				case string:
					return cv
				case []any:
					var parts []string
					for _, item := range cv {
						if s, ok := item.(string); ok {
							parts = append(parts, s)
						}
					}
					return unwrapShellWrapper(parts)
				}
			}
		}
		return ""
	default:
		return ""
	}
}

func unwrapShellWrapper(parts []string) string {
	if len(parts) >= 3 {
		base := filepath.Base(parts[0])
		if (base == "sh" || base == "bash" || base == "zsh") && (parts[1] == "-c" || parts[1] == "-lc") {
			return strings.Join(parts[2:], " ")
		}
	}
	return strings.Join(parts, " ")
}

func commandReadsFile(cmd string) bool {
	if cmd == "" {
		return false
	}
	for _, seg := range splitShellSegments(cmd) {
		words := skipEnvAssignments(splitShellWords(seg))
		if len(words) == 0 {
			continue
		}
		base := filepath.Base(words[0])
		if (base == "sh" || base == "bash" || base == "zsh") && len(words) >= 3 && (words[1] == "-c" || words[1] == "-lc") {
			if commandReadsFile(words[2]) {
				return true
			}
			continue
		}
		if base == "cat" || base == "head" {
			return true
		}
		if base == "sed" {
			for _, a := range words[1:] {
				if a == "-n" || strings.HasPrefix(a, "-n") {
					return true
				}
			}
		}
	}
	return false
}
