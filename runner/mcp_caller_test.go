package runner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

const callerReceiver = "receiver-session"

func newCallerTestMCP(t *testing.T, env map[string]string) *runner.MCPServer {
	t.Helper()
	store, srv := newConcurrentTestMCP(t, nil, 0)
	if err := store.UpsertSession(t.Context(), runner.Session{ID: callerReceiver, Harness: runner.HarnessClaude}); err != nil {
		t.Fatalf("UpsertSession error = %v", err)
	}
	srv.HasEnvFunc = func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
	return srv
}

func writeClaudeSessionRecord(t *testing.T, configDir, content string) {
	t.Helper()
	sessions := filepath.Join(configDir, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatalf("MkdirAll error = %v", err)
	}
	path := filepath.Join(sessions, strconv.Itoa(os.Getppid())+".json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}
}

func sendAsCaller(t *testing.T, srv *runner.MCPServer, meta map[string]any) (sender, reply string, isError bool) {
	t.Helper()
	return sendArgumentsAsCaller(t, srv, map[string]any{"session": callerReceiver, "message": "hello"}, meta)
}

func sendArgumentsAsCaller(t *testing.T, srv *runner.MCPServer, arguments, meta map[string]any) (sender, reply string, isError bool) {
	t.Helper()
	request, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "relajo_message",
			"arguments": arguments,
			"_meta":     meta,
		},
	})
	if err != nil {
		t.Fatalf("Marshal error = %v", err)
	}
	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(string(request)+"\n"), &out); err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	var response struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || len(response.Result.Content) == 0 {
		t.Fatalf("got response %q (error %v), want tool content", out.String(), err)
	}
	reply = response.Result.Content[0].Text
	if response.Result.IsError {
		return "", reply, true
	}
	messages, err := srv.Store.ListMessages(t.Context(), callerReceiver)
	if err != nil || len(messages) == 0 {
		t.Fatalf("got %d messages (error %v), want at least one", len(messages), err)
	}
	return messages[len(messages)-1].SenderSessionID, reply, false
}

func TestMCPCallerIdentifiedFromHarnessSignalOnEveryCall(t *testing.T) {
	t.Parallel()
	codexMeta := func(id string) map[string]any { return map[string]any{"threadId": id, "sessionId": "codex-root"} }
	agyMeta := func(id string) map[string]any {
		return map[string]any{"antigravity.google/conversation_id": id, "antigravity.google/root_conversation_id": "agy-root"}
	}
	cases := []struct {
		name  string
		env   map[string]string
		metas []map[string]any
		want  []string
	}{
		{name: "claude without record", env: map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-conv"}, metas: []map[string]any{nil, nil}, want: []string{"claude-conv", "claude-conv"}},
		{name: "codex", metas: []map[string]any{codexMeta("thread-one"), codexMeta("thread-two")}, want: []string{"thread-one", "thread-two"}},
		{name: "antigravity", env: map[string]string{"CLAUDE_CODE_SESSION_ID": "outer-claude", "ANTIGRAVITY_CONVERSATION_ID": "outer-agy"}, metas: []map[string]any{agyMeta("agy-one"), agyMeta("agy-two")}, want: []string{"agy-one", "agy-two"}},
		{name: "no signal", env: map[string]string{"ANTIGRAVITY_CONVERSATION_ID": "outer-agy"}, metas: []map[string]any{{"progressToken": 1}}, want: []string{""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"HOME": t.TempDir()}
			for key, value := range tc.env {
				env[key] = value
			}
			srv := newCallerTestMCP(t, env)
			for i, meta := range tc.metas {
				got, reply, isError := sendAsCaller(t, srv, meta)
				if isError || got != tc.want[i] {
					t.Fatalf("call %d got sender %q (reply %q), want %q", i, got, reply, tc.want[i])
				}
			}
		})
	}
}

func TestMCPCallerFollowsReplacedClaudeConversation(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	srv := newCallerTestMCP(t, map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-start", "CLAUDE_CONFIG_DIR": configDir})
	for _, want := range []string{"claude-before", "claude-after"} {
		writeClaudeSessionRecord(t, configDir, `{"sessionId":"`+want+`"}`)
		if got, reply, isError := sendAsCaller(t, srv, nil); isError || got != want {
			t.Fatalf("got sender %q (reply %q), want %q", got, reply, want)
		}
	}
}

func TestMCPCallerBrokenClaudeRecordFailsTheCall(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		content string
	}{
		{name: "not JSON", content: "{"},
		{name: "no sessionId", content: `{"pid":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			writeClaudeSessionRecord(t, filepath.Join(home, ".claude"), tc.content)
			srv := newCallerTestMCP(t, map[string]string{"CLAUDE_CODE_SESSION_ID": "claude-start", "HOME": home})
			if _, reply, isError := sendAsCaller(t, srv, nil); !isError {
				t.Fatalf("got success %q, want a tool error", reply)
			}
		})
	}
}

func TestMCPCallerIsNotifiedByNotifyMe(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "detected caller", want: "notify-thread"},
		{name: "chosen sender", env: map[string]string{"RELAJO_SESSION": "chosen"}, want: "chosen"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newCallerTestMCP(t, tc.env)
			arguments := map[string]any{"session": callerReceiver, "message": "hello", "notify-me": true}
			if got, reply, isError := sendArgumentsAsCaller(t, srv, arguments, map[string]any{"threadId": "notify-thread"}); isError || got != tc.want {
				t.Fatalf("got sender %q (reply %q), want %q", got, reply, tc.want)
			}
			handoffs, err := srv.Store.ListHandoffs(t.Context(), runner.HandoffStatusOpen)
			if err != nil || len(handoffs) != 1 {
				t.Fatalf("got handoffs %+v (error %v), want one", handoffs, err)
			}
			if got := handoffs[0]; got.FromSessionID != tc.want || got.ThenNotifySessionID != tc.want {
				t.Fatalf("got handoff from %q notifying %q, want %q for both", got.FromSessionID, got.ThenNotifySessionID, tc.want)
			}
		})
	}
}

func TestMCPCallerChosenSessionOverride(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		env       map[string]string
		workerJob bool
		parentEnv string
		meta      map[string]any
		want      string
	}{
		{name: "chosen wins", env: map[string]string{"RELAJO_SESSION": "chosen", "CLAUDE_CODE_SESSION_ID": "claude-conv"}, meta: map[string]any{"threadId": "thread"}, want: "chosen"},
		{name: "repeats claude session", env: map[string]string{"RELAJO_SESSION": "launch", "CLAUDE_CODE_SESSION_ID": "launch"}, meta: map[string]any{"threadId": "thread"}, want: "thread"},
		{name: "repeats worker job parent", env: map[string]string{"RELAJO_SESSION": "worker-parent"}, workerJob: true, meta: map[string]any{"threadId": "thread"}, want: "thread"},
		{name: "repeats worker job parent with nothing detected", env: map[string]string{"RELAJO_SESSION": "worker-parent"}, workerJob: true, want: "worker-parent"},
		{name: "chosen in worker", env: map[string]string{"RELAJO_SESSION": "chosen"}, workerJob: true, meta: map[string]any{"threadId": "thread"}, want: "chosen"},
		{name: "ParentEnv wins", env: map[string]string{"RELAJO_SESSION": "chosen"}, parentEnv: "parent-env", meta: map[string]any{"threadId": "thread"}, want: "parent-env"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := map[string]string{"HOME": t.TempDir()}
			for key, value := range tc.env {
				env[key] = value
			}
			srv := newCallerTestMCP(t, env)
			srv.ParentEnv = tc.parentEnv
			if tc.workerJob {
				if err := srv.Store.AddCapability(t.Context(), "cap", 1); err != nil {
					t.Fatalf("AddCapability error = %v", err)
				}
				job, err := srv.Store.AddJob(t.Context(), runner.AddJobParams{Capability: "cap", Command: []string{"true"}, ParentSessionID: "worker-parent"})
				if err != nil {
					t.Fatalf("AddJob error = %v", err)
				}
				env[runner.JobEnvKey] = job.ID
			}
			if got, reply, isError := sendAsCaller(t, srv, tc.meta); isError || got != tc.want {
				t.Fatalf("got sender %q (reply %q), want %q", got, reply, tc.want)
			}
		})
	}
}
