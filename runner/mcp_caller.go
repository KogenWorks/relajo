package runner

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

type callerMeta struct {
	CodexThreadID     string `json:"threadId"`
	AgyConversationID string `json:"antigravity.google/conversation_id"`
}

type callerMetaKey struct{}

func withCallerMeta(ctx context.Context, meta callerMeta) context.Context {
	return context.WithValue(ctx, callerMetaKey{}, meta)
}

func (m *MCPServer) callerSession(ctx context.Context) (string, error) {
	if m.ParentEnv != "" {
		return m.ParentEnv, nil
	}
	relajoSession, _ := m.lookupEnv("RELAJO_SESSION")
	claudeStartSession, _ := m.lookupEnv(claudeSessionEnvKey)
	if relajoSession != "" && relajoSession != claudeStartSession {
		fromWorkerJob, err := m.isWorkerJobParent(ctx, relajoSession)
		if err != nil {
			return "", err
		}
		if !fromWorkerJob {
			return relajoSession, nil
		}
	}
	detected, err := m.detectSession(ctx, claudeStartSession)
	if err != nil {
		return "", err
	}
	return cmp.Or(detected, relajoSession), nil
}

func (m *MCPServer) isWorkerJobParent(ctx context.Context, sessionID string) (bool, error) {
	jobID, _ := m.lookupEnv(JobEnvKey)
	if jobID == "" {
		return false, nil
	}
	job, err := m.Store.GetJob(ctx, jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read worker job %q: %w", jobID, err)
	}
	return job.ParentSessionID == sessionID, nil
}

func (m *MCPServer) detectSession(ctx context.Context, claudeStartSession string) (string, error) {
	meta, _ := ctx.Value(callerMetaKey{}).(callerMeta)
	if id := cmp.Or(meta.CodexThreadID, meta.AgyConversationID); id != "" {
		return id, nil
	}
	if claudeStartSession == "" {
		return "", nil
	}
	return m.claudeCurrentSession(claudeStartSession)
}

func (m *MCPServer) claudeCurrentSession(startSession string) (string, error) {
	configDir, _ := m.lookupEnv("CLAUDE_CONFIG_DIR")
	if configDir == "" {
		home, _ := m.lookupEnv("HOME")
		if home == "" {
			return "", errors.New("find Claude Code session record: neither CLAUDE_CONFIG_DIR nor HOME is set")
		}
		configDir = filepath.Join(home, ".claude")
	}
	path := filepath.Join(configDir, "sessions", strconv.Itoa(os.Getppid())+".json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return startSession, nil
	}
	if err != nil {
		return "", fmt.Errorf("read Claude Code session record: %w", err)
	}
	var record struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return "", fmt.Errorf("parse Claude Code session record %s: %w", path, err)
	}
	if record.SessionID == "" {
		return "", fmt.Errorf("parse Claude Code session record %s: no sessionId", path)
	}
	return record.SessionID, nil
}
