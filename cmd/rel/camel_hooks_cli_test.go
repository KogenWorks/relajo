package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCLICamelCaseHooksWithNothingPending(t *testing.T) {
	cases := []struct {
		name         string
		event        string
		wantDecision string
	}{
		{name: "pre-invocation is empty", event: "pre-invocation", wantDecision: ""},
		{name: "stop allows stopping", event: "stop", wantDecision: "allow"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RELAJO_SESSION", "")
			dbPath := filepath.Join(t.TempDir(), "relajo.db")
			code, stdout, stderr := runWithStdin(t, `{"conversationId":"camel-empty"}`, []string{"--db", dbPath, "hook", "run", tc.event})
			if code != 0 {
				t.Fatalf("got exit %d stderr %q, want 0", code, stderr)
			}
			var response map[string]any
			if err := json.Unmarshal([]byte(stdout), &response); err != nil {
				t.Fatalf("got output %q, want JSON: %v", stdout, err)
			}
			decision, _ := response["decision"].(string)
			if decision != tc.wantDecision {
				t.Errorf("got decision %q, want %q", decision, tc.wantDecision)
			}
			if _, ok := response["injectSteps"]; ok {
				t.Errorf("got output %q, want no injectSteps", stdout)
			}
		})
	}
}

func TestCLIGlobalAgyInstallWritesNamedFlatHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	configPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"mine":{"Stop":[{"command":"echo mine"}]},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"rel hook run stop"}]}]}}`
	if err := os.WriteFile(configPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		code, stdout, stderr := runWithStdin(t, "", []string{"--db", filepath.Join(home, "relajo.db"), "hook", "install", "agy", "--global"})
		if code != 0 {
			t.Fatalf("got exit %d stdout %q stderr %q, want 0", code, stdout, stderr)
		}
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]map[string][]map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("got config %s, want named hooks with flat arrays: %v", data, err)
	}
	if len(config) != 2 || len(config["mine"]["Stop"]) != 1 {
		t.Fatalf("got config %s, want only the mine and relajo hooks", data)
	}
	if groups := config["relajo"]["PreToolUse"]; len(groups) != 1 || groups[0]["matcher"] != "send_message|invoke_subagent|run_command" {
		t.Errorf("got PreToolUse groups %v, want one send_message|invoke_subagent|run_command matcher group", groups)
	}
	for _, event := range []string{"PreInvocation", "Stop"} {
		handlers := config["relajo"][event]
		if len(handlers) != 1 || handlers[0]["type"] != "command" || handlers[0]["command"] == nil {
			t.Errorf("got %s handlers %v, want one command handler", event, handlers)
		}
	}
}
