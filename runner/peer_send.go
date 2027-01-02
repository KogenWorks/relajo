package runner

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
)

const (
	claudeSendTool          = "SendMessage"
	agySendTool             = "send_message"
	GuardRuleNativePeerSend = "native_peer_send"
)

type camelPreToolUseResponse struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

func nativeSendRecipient(in HookInput) (string, bool) {
	var key string
	switch {
	case !in.CamelCase && in.ToolName == claudeSendTool:
		key = "to"
	case in.CamelCase && in.ToolName == agySendTool:
		key = "Recipient"
	default:
		return "", false
	}
	recipient, _ := in.ToolInput[key].(string)
	return recipient, true
}

func nativeSendRefusal(ctx context.Context, store *Store, in HookInput, recipient string) (string, error) {
	if store == nil || recipient == "" {
		return "", nil
	}
	sessionID, known, err := store.knownPeerSessionID(ctx, recipient)
	if err != nil || !known {
		return "", err
	}
	ownTree, err := inCallerTree(ctx, store, in, recipient, sessionID)
	if err != nil || ownTree {
		return "", err
	}
	if !in.CamelCase {
		child, err := claudeTranscriptNamesChild(in.TranscriptPath, recipient)
		if err != nil || child {
			return "", err
		}
	}
	return fmt.Sprintf("refused: %s to %q targets a Relajo peer; use relajo_message with target %q instead", in.ToolName, recipient, recipient), nil
}

func answerPreToolUse(in HookInput, refusal string) ([]byte, error) {
	if !in.CamelCase {
		if refusal == "" {
			return nil, nil
		}
		return denyPreToolUse(refusal)
	}
	if refusal == "" {
		return json.Marshal(camelPreToolUseResponse{Decision: camelDecisionAllow})
	}
	return json.Marshal(camelPreToolUseResponse{Decision: camelDecisionDeny, Reason: refusal})
}

func (s *Store) knownPeerSessionID(ctx context.Context, recipient string) (string, bool, error) {
	alias, err := lookupAlias(ctx, s.DB, recipient)
	if err == nil && !alias.Cleared {
		return alias.SessionID, true, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	_, err = s.GetSession(ctx, recipient)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = s.cachedSessionHost(ctx, recipient)
	}
	if errors.Is(err, sql.ErrNoRows) {
		_, _, err = s.remoteJobForSession(ctx, recipient)
	}
	if err == nil {
		return recipient, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	job, err := s.GetJob(ctx, recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return job.SessionID, err == nil, err
}

func inCallerTree(ctx context.Context, store *Store, in HookInput, recipient, sessionID string) (bool, error) {
	caller := in.EffectiveSessionID("")
	root := in.RootConversationID
	if root == "" {
		root = caller
	}
	own := []string{caller, root}
	if slices.Contains(own, recipient) || sessionID != "" && slices.Contains(own, sessionID) {
		return true, nil
	}
	recipientRoot, err := store.conversationRoot(ctx, sessionID)
	return recipientRoot != "" && recipientRoot == root, err
}

func (s *Store) recordConversationRoot(ctx context.Context, conversationID, rootID string) error {
	if rootID == "" || rootID == conversationID {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO conversation_roots (conversation_id, root_id) VALUES (?, ?)
		ON CONFLICT(conversation_id) DO UPDATE SET root_id = excluded.root_id`,
		conversationID, rootID,
	)
	return err
}

func (s *Store) conversationRoot(ctx context.Context, conversationID string) (string, error) {
	var root string
	err := s.DB.QueryRowContext(ctx, `SELECT root_id FROM conversation_roots WHERE conversation_id = ?`, conversationID).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return root, err
}

type claudeTranscriptEntry struct {
	Type    string `json:"type"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeToolUse struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Input struct {
		Name any `json:"name"`
	} `json:"input"`
}

func claudeTranscriptNamesChild(path, name string) (found bool, err error) {
	if path == "" {
		return false, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	reader := bufio.NewReader(f)
	for {
		line, readErr := reader.ReadBytes('\n')
		if errors.Is(readErr, io.EOF) {
			return claudeLineNamesChild(line, name), nil
		}
		if readErr != nil {
			return false, readErr
		}
		if claudeLineNamesChild(line, name) {
			return true, nil
		}
	}
}

func claudeLineNamesChild(line []byte, name string) bool {
	var entry claudeTranscriptEntry
	if json.Unmarshal(line, &entry) != nil || entry.Type != "assistant" {
		return false
	}
	var uses []claudeToolUse
	if json.Unmarshal(entry.Message.Content, &uses) != nil {
		return false
	}
	return slices.ContainsFunc(uses, func(use claudeToolUse) bool {
		return use.Type == "tool_use" && isNativeSubagentTool(use.Name) && use.Input.Name == name
	})
}
