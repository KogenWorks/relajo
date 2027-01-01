package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	agyRunStateIdle    = "RUN_STATE_IDLE"
	agyRunStateTimeout = 5 * time.Second
	agyGetConversation = "/jetski.product.v1.ConversationService/GetConversation"
)

type agyServerInfo struct {
	Port      int    `json:"port"`
	CSRFToken string `json:"csrfToken"`
}

func readAgyRunState(ctx context.Context, conversationID string) (state string, served bool, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "daemon", "cli-server.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var info agyServerInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return "", false, fmt.Errorf("read antigravity server file: %w", err)
	}
	body, err := json.Marshal(map[string]string{"conversationId": conversationID})
	if err != nil {
		return "", false, err
	}
	ctx, cancel := context.WithTimeout(ctx, agyRunStateTimeout)
	defer cancel()
	url := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(info.Port)) + agyGetConversation
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Codeium-Csrf-Token", info.CSRFToken)
	response, err := http.DefaultClient.Do(request)
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return "", false, nil
	}
	if err != nil {
		return "", true, fmt.Errorf("read antigravity run state: %w", err)
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return "", true, fmt.Errorf("read antigravity run state: server answered %s", response.Status)
	}
	var conversation struct {
		State struct {
			RunState string `json:"runState"`
		} `json:"state"`
	}
	if err := json.NewDecoder(response.Body).Decode(&conversation); err != nil {
		return "", true, fmt.Errorf("read antigravity run state: %w", err)
	}
	if conversation.State.RunState == "" {
		return "", true, errors.New("read antigravity run state: server answered without a run state")
	}
	return conversation.State.RunState, true, nil
}
