package runner_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

const (
	messageCallerID = "11111111-1111-4111-8111-111111111111"
	messageTargetID = "22222222-2222-4222-8222-222222222222"
)

func TestMCPMessageToolOffersWakeAndNotifyMe(t *testing.T) {
	t.Parallel()
	_, srv := newConcurrentTestMCP(t, &blockingSSHRunner{}, time.Second)
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var out strings.Builder
	if err := srv.Serve(t.Context(), in, &out); err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	schema := listedInputSchema(t, out.String(), "relajo_message")

	cases := []struct {
		name      string
		parameter string
	}{
		{name: "wake", parameter: "wake"},
		{name: "notify me", parameter: "notify-me"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]any{"type": "boolean"}
			if got := schema.Properties[tc.parameter]; !reflect.DeepEqual(got, want) {
				t.Fatalf("got property %v, want %v", got, want)
			}
		})
	}
	if want := []string{"session", "message"}; !reflect.DeepEqual(schema.Required, want) {
		t.Fatalf("got required %v, want %v", schema.Required, want)
	}
}

func TestMCPMessageWakeAndNotifyMe(t *testing.T) {
	cases := []struct {
		name         string
		caller       string
		args         map[string]any
		turnSeconds  string
		toolTimeout  time.Duration
		wantError    string
		wantResumed  bool
		wantMessages int
		wantHandoffs int
		answersFirst bool
	}{
		{name: "omitted flags only queue", caller: messageCallerID, turnSeconds: "0", wantMessages: 1},
		{name: "false flags only queue", args: map[string]any{"wake": false, "notify-me": false}, turnSeconds: "0", wantMessages: 1},
		{name: "wake resumes an idle target", caller: messageCallerID, args: map[string]any{"wake": true}, turnSeconds: "0", wantResumed: true, wantMessages: 1},
		{name: "woken turn outlasts tool timeout", caller: messageCallerID, args: map[string]any{"wake": true}, turnSeconds: "0.5", toolTimeout: 100 * time.Millisecond, wantResumed: true, wantMessages: 1},
		{name: "notify me opens a handoff", caller: messageCallerID, args: map[string]any{"notify-me": true}, turnSeconds: "0", wantMessages: 1, wantHandoffs: 1},
		{name: "reply without wake outlasts tool timeout", caller: messageCallerID, turnSeconds: "0.5", toolTimeout: 100 * time.Millisecond, wantResumed: true, wantMessages: 1, answersFirst: true},
		{name: "notify me without caller is refused", args: map[string]any{"notify-me": true, "wake": true}, turnSeconds: "0", wantError: "RELAJO_SESSION"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			finished := filepath.Join(bin, "finished")
			script := "#!/bin/sh\nsleep " + tc.turnSeconds + "\necho \"$*\" >> \"" + finished + "\"\n"
			if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
				t.Fatalf("WriteFile error = %v", err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			timeout := tc.toolTimeout
			if timeout == 0 {
				timeout = 5 * time.Second
			}
			store, srv := newConcurrentTestMCP(t, &blockingSSHRunner{}, timeout)
			srv.HasEnvFunc = func(string) (string, bool) { return tc.caller, tc.caller != "" }
			for _, id := range []string{messageCallerID, messageTargetID} {
				if err := store.UpsertSession(t.Context(), runner.Session{ID: id, Harness: runner.HarnessClaude, Model: "stub-model", Cwd: bin, LastActivityAt: time.Now().Unix()}); err != nil {
					t.Fatalf("UpsertSession error = %v", err)
				}
			}
			if tc.answersFirst {
				if _, err := store.CreateHandoff(t.Context(), runner.Handoff{FromSessionID: messageTargetID, ToSessionID: messageCallerID, ThenNotifySessionID: messageTargetID}); err != nil {
					t.Fatalf("CreateHandoff error = %v", err)
				}
			}
			args := map[string]any{"session": messageTargetID, "message": "review"}
			for key, value := range tc.args {
				args[key] = value
			}

			inW, responses, done := startMCPStream(t, srv)
			writeRPC(t, inW, 1, "relajo_message", args)
			resp := readResponse(t, responses, tc.name)
			_ = inW.Close()
			if err := <-done; err != nil {
				t.Fatalf("Serve error = %v", err)
			}

			if len(resp.Result.Content) != 1 {
				t.Fatalf("got content %+v, want one item", resp.Result.Content)
			}
			text := resp.Result.Content[0].Text
			if resp.Result.IsError != (tc.wantError != "") || !strings.Contains(text, tc.wantError) {
				t.Fatalf("got isError=%v text=%q, want error containing %q", resp.Result.IsError, text, tc.wantError)
			}

			log, err := os.ReadFile(finished)
			if tc.wantResumed {
				if want := "--resume " + messageTargetID; err != nil || !strings.Contains(string(log), want) {
					t.Fatalf("got turns %q err %v, want %q", log, err, want)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("got turns %q err %v, want no harness launched", log, err)
			}

			undelivered, err := store.ListUndeliveredMessages(t.Context())
			if err != nil {
				t.Fatalf("ListUndeliveredMessages error = %v", err)
			}
			wantUndelivered := tc.wantMessages
			if tc.wantResumed {
				wantUndelivered = 0
			}
			if len(undelivered) != wantUndelivered {
				t.Fatalf("got %d undelivered messages, want %d", len(undelivered), wantUndelivered)
			}

			handoffs, err := store.ListHandoffs(t.Context(), runner.HandoffStatusOpen)
			if err != nil {
				t.Fatalf("ListHandoffs error = %v", err)
			}
			if len(handoffs) != tc.wantHandoffs {
				t.Fatalf("got %d handoffs, want %d", len(handoffs), tc.wantHandoffs)
			}
			for _, h := range handoffs {
				if h.FromSessionID != messageCallerID || h.ToSessionID != messageTargetID || h.ThenNotifySessionID != messageCallerID {
					t.Fatalf("got handoff %+v, want from and notify %s, to %s", h, messageCallerID, messageTargetID)
				}
				if want := "\nhandoff=" + h.ID; !strings.Contains(text, want) {
					t.Fatalf("got text %q, want %q", text, want)
				}
			}
		})
	}
}

type toolInputSchema struct {
	Properties map[string]map[string]any `json:"properties"`
	Required   []string                  `json:"required"`
}

func listedInputSchema(t *testing.T, response, tool string) toolInputSchema {
	t.Helper()
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string          `json:"name"`
				InputSchema toolInputSchema `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(response), &listed); err != nil {
		t.Fatalf("Unmarshal tools/list error = %v", err)
	}
	for _, candidate := range listed.Result.Tools {
		if candidate.Name == tool {
			return candidate.InputSchema
		}
	}
	t.Fatalf("got tools %+v, want %s", listed.Result.Tools, tool)
	return toolInputSchema{}
}
