package runner

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultTailTurns    = 4
	TailMaxBytes        = 4000
	tailMaxShownTurns   = 12
	tailCutMarker       = "\n…[cut]…\n"
	roleUser            = "user"
	roleAssistant       = "assistant"
	sshFailureExitCode  = 255
	tailHeadShareOfTurn = 3
)

type tailTurn struct {
	role string
	text string
	at   time.Time
}

func TailSession(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, target string, turns int) (string, error) {
	if turns < 1 {
		return "", fmt.Errorf("invalid turns %d: must be positive", turns)
	}
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	sess, err := FindSession(ctx, store, cfg, sshRunner, target)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New(MissingSessionMessage(target, fmt.Sprintf("session %q not found", target)))
	}
	if err != nil {
		return "", err
	}
	out, remote, err := tailOnOwningHost(ctx, store, sshRunner, cfg, sess, turns)
	if err != nil || remote {
		return out, err
	}
	transcript := cmp.Or(sess.Transcript, FindTranscript(sess.Harness, sess.ID))
	if transcript == "" {
		return "", fmt.Errorf("session %q has no transcript", sess.ID)
	}
	recent, err := readRecentTurns(sess.Harness, transcript, turns)
	if err != nil {
		return "", fmt.Errorf("cannot read transcript of session %q: %w", sess.ID, err)
	}
	if len(recent) == 0 {
		return "", fmt.Errorf("session %q has no user or assistant turns in %s", sess.ID, transcript)
	}
	return renderTail(sess, recent, turns), nil
}

func tailOnOwningHost(ctx context.Context, store *Store, sshRunner SSHRunner, cfg Config, sess Session, turns int) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, store, sshRunner, cfg, sess)
	if err != nil || !isRemote {
		return "", false, err
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, []string{"rel", "sessions", "tail", sess.ID, "--turns", strconv.Itoa(turns)}, nil)
	if err == nil {
		return strings.TrimRight(string(out), "\n"), true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() != sshFailureExitCode {
		return "", true, fmt.Errorf("host %q could not read session %q: %w", host.Name, sess.ID, err)
	}
	return "", true, fmt.Errorf("host %q unreachable: %w", host.Name, errors.Join(ctx.Err(), err))
}

func readRecentTurns(harness, path string, limit int) (turns []tailTurn, err error) {
	if !ValidHarness(harness) {
		return nil, fmt.Errorf("unsupported harness %q", harness)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	reader := bufio.NewReader(f)
	for lineNumber := 1; ; lineNumber++ {
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, readErr
		}
		if strings.TrimSpace(line) != "" {
			var raw map[string]any
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				return nil, fmt.Errorf("%s:%d: invalid json: %w", path, lineNumber, err)
			}
			turns = appendTurn(turns, spokenTurn(harness, raw))
			turns = turns[max(0, len(turns)-limit):]
		}
		if readErr != nil {
			return turns, nil
		}
	}
}

func appendTurn(turns []tailTurn, turn tailTurn) []tailTurn {
	if turn.text == "" || isTaskNotice(turn.text) {
		return turns
	}
	if last := len(turns) - 1; last >= 0 && turn.role == roleAssistant && turns[last].role == roleAssistant {
		turns[last].text += "\n\n" + turn.text
		turns[last].at = turn.at
		return turns
	}
	return append(turns, turn)
}

func spokenTurn(harness string, raw map[string]any) tailTurn {
	var turn tailTurn
	switch harness {
	case HarnessClaude:
		turn = claudeTurn(raw)
	case HarnessCodex:
		turn = codexTurn(raw)
	case HarnessAgy:
		turn = agyTurn(raw)
	}
	turn.text = strings.TrimSpace(turn.text)
	turn.at = extractEvent(harness, raw).Time
	return turn
}

func claudeTurn(raw map[string]any) tailTurn {
	role := asString(raw["type"])
	message, _ := raw["message"].(map[string]any)
	isMeta, _ := raw["isMeta"].(bool)
	isCompactSummary, _ := raw["isCompactSummary"].(bool)
	if isMeta || isCompactSummary || (role != roleUser && role != roleAssistant) {
		return tailTurn{}
	}
	return tailTurn{role: role, text: messageText(message["content"])}
}

func codexTurn(raw map[string]any) tailTurn {
	payload, _ := raw["payload"].(map[string]any)
	item, _ := raw["item"].(map[string]any)
	typ, payloadType := asString(raw["type"]), asString(payload["type"])
	if typ == "item.completed" && asString(item["type"]) == "agent_message" {
		return tailTurn{role: roleAssistant, text: messageText(item["text"])}
	}
	var role string
	switch {
	case typ == "user" || typ == "user_message" || payloadType == "user_message":
		role = roleUser
	case typ == "assistant" || typ == "assistant_message" || payloadType == "assistant_message" || payloadType == "agent_message":
		role = roleAssistant
	default:
		return tailTurn{}
	}
	return tailTurn{role: role, text: cmp.Or(messageText(payload["message"]), messageText(raw["message"]), messageText(payload["content"]))}
}

func agyTurn(raw map[string]any) tailTurn {
	typ := asString(raw["type"])
	text := cmp.Or(messageText(raw["content"]), messageText(raw["text"]), messageText(raw["message"]))
	switch {
	case typ == agyUserInputType || typ == roleUser || strings.EqualFold(asString(raw["source"]), roleUser):
		if _, request, found := strings.Cut(text, "<USER_REQUEST>"); found {
			text, _, _ = strings.Cut(request, "</USER_REQUEST>")
		}
		return tailTurn{role: roleUser, text: text}
	case typ == "PLANNER_RESPONSE" || typ == roleAssistant:
		return tailTurn{role: roleAssistant, text: text}
	}
	return tailTurn{}
}

func messageText(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case []any:
		var parts []string
		for _, entry := range value {
			block, _ := entry.(map[string]any)
			switch asString(block["type"]) {
			case "text", "input_text", "output_text":
				if text, _ := block["text"].(string); text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func renderTail(sess Session, turns []tailTurn, requested int) string {
	shown := turns[max(0, len(turns)-tailMaxShownTurns):]
	header := fmt.Sprintf("session %s harness=%s turns=%d", sess.ID, sess.Harness, len(shown))
	if len(shown) < len(turns) {
		header += fmt.Sprintf(" (showing %d of %d requested; output is capped)", len(shown), requested)
	}
	labels := make([]string, len(shown))
	texts := make([]string, len(shown))
	remaining := TailMaxBytes - len(header) - len("\n")
	for i, turn := range shown {
		labels[i] = "\n\n[" + turn.role + "]\n"
		if !turn.at.IsZero() {
			labels[i] = "\n\n[" + turn.role + " " + turn.at.UTC().Format(time.RFC3339) + "]\n"
		}
		texts[i] = RedactSecrets(turn.text)
		remaining -= len(labels[i])
	}
	shortestFirst := make([]int, len(texts))
	for i := range shortestFirst {
		shortestFirst[i] = i
	}
	slices.SortStableFunc(shortestFirst, func(a, b int) int { return cmp.Compare(len(texts[a]), len(texts[b])) })
	for done, i := range shortestFirst {
		texts[i] = cutMiddle(texts[i], remaining/(len(texts)-done))
		remaining -= len(texts[i])
	}
	var out strings.Builder
	out.WriteString(header)
	for i, text := range texts {
		out.WriteString(labels[i] + text)
	}
	return out.String()
}

func cutMiddle(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	kept := max(0, limit-len(tailCutMarker))
	head := kept / tailHeadShareOfTurn
	return strings.ToValidUTF8(text[:head], "") + tailCutMarker + strings.ToValidUTF8(text[len(text)-(kept-head):], "")
}
