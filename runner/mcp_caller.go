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
	return chooseCallerSession(ctx, m.Store, m.lookupEnv, func(claudeStartSession string) (string, error) {
		return m.detectSession(ctx, claudeStartSession)
	})
}

func CallerSessionFromEnv(ctx context.Context, store *Store, lookupEnv func(string) (string, bool)) (string, error) {
	return chooseCallerSession(ctx, store, lookupEnv, func(string) (string, error) {
		for _, key := range harnessSessionEnvKeys() {
			if id, _ := lookupEnv(key); id != "" {
				return id, nil
			}
		}
		return "", nil
	})
}

func harnessSessionEnvKeys() []string {
	return []string{"ANTIGRAVITY_CONVERSATION_ID", "CODEX_THREAD_ID", claudeSessionEnvKey}
}

func chooseCallerSession(ctx context.Context, store *Store, lookupEnv func(string) (string, bool), detect func(claudeStartSession string) (string, error)) (string, error) {
	relajoSession, _ := lookupEnv("RELAJO_SESSION")
	claudeStartSession, _ := lookupEnv(claudeSessionEnvKey)
	if relajoSession != "" && relajoSession != claudeStartSession {
		jobID, _ := lookupEnv(JobEnvKey)
		fromWorkerJob, err := isWorkerJobParent(ctx, store, jobID, relajoSession)
		if err != nil {
			return "", err
		}
		if !fromWorkerJob {
			return relajoSession, nil
		}
	}
	detected, err := detect(claudeStartSession)
	if err != nil {
		return "", err
	}
	return cmp.Or(detected, relajoSession), nil
}

func isWorkerJobParent(ctx context.Context, store *Store, jobID, sessionID string) (bool, error) {
	if jobID == "" {
		return false, nil
	}
	job, err := store.GetJob(ctx, jobID)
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
