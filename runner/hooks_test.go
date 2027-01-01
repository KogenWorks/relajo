package runner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestInstallClaudeHooksPreservesExistingAndDeduplicates(t *testing.T) {
	projectDir := t.TempDir()
	claudeDir := filepath.Join(projectDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(claudeDir, "settings.local.json")
	existing := `{
  "permissions": {"allow": ["Read"]},
  "hooks": {
    "PreToolUse": [
      {"matcher": "Edit", "hooks": [{"type": "command", "command": "echo keep-me"}]}
    ]
  }
}`
	if err := os.WriteFile(settingsPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runner.InstallClaudeHooks(projectDir, "/usr/local/bin/rel", ""); err != nil {
		t.Fatalf("InstallClaudeHooks() error = %v", err)
	}
	if err := runner.InstallClaudeHooks(projectDir, "/usr/local/bin/rel", ""); err != nil {
		t.Fatalf("second InstallClaudeHooks() error = %v", err)
	}

	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal settings error = %v", err)
	}
	if _, ok := parsed["permissions"]; !ok {
		t.Fatalf("existing permissions key was lost: %s", string(data))
	}
	hooks, ok := parsed["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("hooks missing: %s", string(data))
	}
	preList, ok := hooks["PreToolUse"].([]any)
	if !ok || len(preList) != 2 {
		t.Fatalf("PreToolUse len = %d, want 2: %s", len(preList), string(data))
	}
	for _, ev := range []string{"PostToolUse", "PreCompact", "Stop"} {
		list, ok := hooks[ev].([]any)
		if !ok || len(list) != 1 {
			t.Fatalf("%s len = %d, want 1: %s", ev, len(list), string(data))
		}
	}
}

func TestHandlePreToolUse(t *testing.T) {
	cases := []struct {
		name     string
		role     string
		toolName string
		cmd      string
		wantDeny bool
		wantText string
	}{
		{"coordinator without tag refused", "coordinator", "Bash", "make deploy", true, "# direct"},
		{"coordinator routine read allowed", "coordinator", "Bash", "ls -la", false, ""},
		{"coordinator routine chain allowed", "coordinator", "Bash", "git status && go test ./... 2>&1 | tail -5", false, ""},
		{"coordinator own command allowed", "coordinator", "Bash", "rel sessions start claude -- 'fix it'", false, ""},
		{"coordinator redirect to file refused", "coordinator", "Bash", "echo x > main.go", true, "# direct"},
		{"coordinator substitution refused", "coordinator", "Bash", "echo \"$(rm -rf build)\"", true, "# direct"},
		{"coordinator background refused", "coordinator", "Bash", "ls & rm -rf build", true, "# direct"},
		{"coordinator quote in comment refused", "coordinator", "Bash", "ls # '\nrm -rf build", true, "# direct"},
		{"coordinator find delete refused", "coordinator", "Bash", "find . -delete", true, "# direct"},
		{"coordinator git pager config refused", "coordinator", "Bash", "git -c core.pager=x log", true, "# direct"},
		{"coordinator hard reset refused", "coordinator", "Bash", "git reset --hard HEAD~1 # direct", true, "destructive"},
		{"coordinator wrapped launch refused", "coordinator", "Bash", "nohup claude -p hi & # direct", true, "relajo_spawn"},
		{"coordinator shell launch refused", "coordinator", "Bash", "bash -c 'claude -p hi' # direct", true, "relajo_spawn"},
		{"coordinator prompt launch refused", "coordinator", "Bash", "claude 'fix it' # direct", true, "relajo_spawn"},
		{"coordinator agy print refused", "coordinator", "Bash", "agy --print hi # direct", true, "relajo_spawn"},
		{"worker hard reset allowed", "worker", "Bash", "git reset --hard", false, ""},
		{"coordinator with tag allowed", "coordinator", "Bash", "ls -la # direct", false, ""},
		{"interactive without tag allowed", "", "Bash", "ls -la", false, ""},
		{"worker without tag allowed", "worker", "Bash", "ls -la", false, ""},
		{"coordinator claude -p refused", "coordinator", "Bash", "claude -p 'hi' # direct", true, "relajo_spawn"},
		{"worker claude -p refused", "worker", "Bash", "claude -p 'hi'", true, "relajo_spawn"},
		{"worker codex refused", "worker", "Bash", "FOO=1 codex exec 'hi'", true, "relajo_spawn"},
		{"worker agy new-conversation refused", "worker", "Bash", "agy agentapi new-conversation 'hi'", true, "relajo_spawn"},
		{"coordinator chained claude -p refused", "coordinator", "Bash", "echo ok && claude -p hi # direct", true, "relajo_spawn"},
		{"non-bash tool allowed", "", "Read", "", false, ""},
		{"worker mentioning codex in echo allowed", "worker", "Bash", "echo codex", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := runner.HookInput{
				ToolName:  tc.toolName,
				ToolInput: map[string]any{"command": tc.cmd},
			}
			out, err := runner.HandlePreToolUse(in, tc.role)
			if err != nil {
				t.Fatalf("HandlePreToolUse() error = %v", err)
			}
			if !tc.wantDeny {
				if len(out) != 0 {
					t.Fatalf("got output %q, want empty", string(out))
				}
				return
			}
			if len(out) == 0 {
				t.Fatalf("got empty output, want denial containing %q", tc.wantText)
			}
			var parsed struct {
				HookSpecificOutput struct {
					PermissionDecision       string `json:"permissionDecision"`
					PermissionDecisionReason string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(out, &parsed); err != nil {
				t.Fatalf("unmarshal error = %v, raw=%s", err, string(out))
			}
			if parsed.HookSpecificOutput.PermissionDecision != "deny" {
				t.Fatalf("permissionDecision = %q, want deny", parsed.HookSpecificOutput.PermissionDecision)
			}
			if !strings.Contains(parsed.HookSpecificOutput.PermissionDecisionReason, tc.wantText) {
				t.Fatalf("reason = %q, want substring %q", parsed.HookSpecificOutput.PermissionDecisionReason, tc.wantText)
			}
		})
	}
}

func TestHandlePostToolUseSpooling(t *testing.T) {
	spoolDir := t.TempDir()
	cfg := runner.Config{SpoolBytes: runner.DefaultSpoolBytes}

	small := strings.Repeat("a", 100_000)
	out, err := runner.HandlePostToolUse(runner.HookInput{
		ToolName:     "Bash",
		ToolResponse: small,
	}, cfg, spoolDir)
	if err != nil {
		t.Fatalf("small output error = %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("small output got %q, want empty", string(out))
	}

	large := strings.Repeat("z", 2_000_000)
	out, err = runner.HandlePostToolUse(runner.HookInput{
		ToolName:     "Bash",
		ToolResponse: large,
	}, cfg, spoolDir)
	if err != nil {
		t.Fatalf("large output error = %v", err)
	}
	entries, err := os.ReadDir(spoolDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("spool dir entries = %d, want 1", len(entries))
	}
	spoolPath := filepath.Join(spoolDir, entries[0].Name())
	saved, err := os.ReadFile(spoolPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, []byte(large)) {
		t.Fatalf("saved bytes len=%d do not match original len=%d", len(saved), len(large))
	}
	if !strings.Contains(string(out), spoolPath) {
		t.Fatalf("reply %q missing spool path %q", string(out), spoolPath)
	}
	if !strings.Contains(string(out), "cannot replace") {
		t.Fatalf("reply %q missing note that hook cannot replace output", string(out))
	}

	mcpOut, err := runner.HandlePostToolUse(runner.HookInput{
		ToolName:     "mcp__srv__tool",
		ToolResponse: map[string]any{"stdout": large},
	}, cfg, spoolDir)
	if err != nil {
		t.Fatalf("mcp output error = %v", err)
	}
	var parsed struct {
		HookSpecificOutput struct {
			UpdatedMCPToolOutput string `json:"updatedMCPToolOutput"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(mcpOut, &parsed); err != nil {
		t.Fatalf("unmarshal mcp reply error = %v", err)
	}
	if parsed.HookSpecificOutput.UpdatedMCPToolOutput == "" {
		t.Fatalf("expected updatedMCPToolOutput for mcp tool, got %s", string(mcpOut))
	}
}

func TestConfigSpoolBytes(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig missing error = %v", err)
	}
	if cfg.SpoolBytes != runner.DefaultSpoolBytes {
		t.Fatalf("default SpoolBytes = %d, want %d", cfg.SpoolBytes, runner.DefaultSpoolBytes)
	}
	if err := os.WriteFile(cfgPath, []byte("spool_bytes = 4096\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig error = %v", err)
	}
	if cfg.SpoolBytes != 4096 {
		t.Fatalf("SpoolBytes = %d, want 4096", cfg.SpoolBytes)
	}
}

func TestBuildStartCommandSetsWorkerRole(t *testing.T) {
	cfg := runner.Config{}
	for _, h := range []string{runner.HarnessClaude, runner.HarnessCodex, runner.HarnessAgy} {
		t.Run(h, func(t *testing.T) {
			hc, err := runner.BuildStartCommand(h, "", "low", "hi", "sess-1", cfg)
			if err != nil {
				t.Fatalf("BuildStartCommand(%s) error = %v", h, err)
			}
			found := false
			for _, e := range hc.Env {
				if e == "RELAJO_ROLE=worker" {
					found = true
				}
			}
			if !found {
				t.Fatalf("BuildStartCommand(%s) env %v missing RELAJO_ROLE=worker", h, hc.Env)
			}
		})
	}
}

func TestParseTranscriptHasSuccessfulFileRead(t *testing.T) {
	ts := time.Now().UTC().Format(time.RFC3339)
	cases := []struct {
		name    string
		harness string
		lines   []string
		want    bool
	}{
		{
			name:    "claude read success",
			harness: runner.HarnessClaude,
			lines: []string{
				`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a.go"}}]}}`,
				`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"package main"}]}}`,
			},
			want: true,
		},
		{
			name:    "claude read error",
			harness: runner.HarnessClaude,
			lines: []string{
				`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"missing.go"}}]}}`,
				`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"not found"}]}}`,
			},
			want: false,
		},
		{
			name:    "claude bash only",
			harness: runner.HarnessClaude,
			lines: []string{
				`{"type":"assistant","timestamp":"` + ts + `","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`,
				`{"type":"user","timestamp":"` + ts + `","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"a.go"}]}}`,
			},
			want: false,
		},
		{
			name:    "agy view_file success",
			harness: runner.HarnessAgy,
			lines: []string{
				`{"type":"tool","status":"completed","created_at":"` + ts + `","tool_calls":[{"name":"view_file","arguments":{"path":"a.go"}}]}`,
			},
			want: true,
		},
		{
			name:    "agy view_file error",
			harness: runner.HarnessAgy,
			lines: []string{
				`{"type":"tool","status":"failed","created_at":"` + ts + `","tool_calls":[{"name":"view_file","arguments":{"path":"a.go"}}]}`,
			},
			want: false,
		},
		{
			name:    "codex item.completed cat success",
			harness: runner.HarnessCodex,
			lines: []string{
				`{"type":"item.completed","timestamp":"` + ts + `","item":{"type":"command_execution","command":"cat README.md","exit_code":0}}`,
			},
			want: true,
		},
		{
			name:    "codex item.completed head failure",
			harness: runner.HarnessCodex,
			lines: []string{
				`{"type":"item.completed","timestamp":"` + ts + `","item":{"type":"command_execution","command":"head -n 5 missing","exit_code":1}}`,
			},
			want: false,
		},
		{
			name:    "codex function_call sed -n success",
			harness: runner.HarnessCodex,
			lines: []string{
				`{"type":"function_call","timestamp":"` + ts + `","payload":{"name":"shell","call_id":"c1","arguments":"{\"command\":[\"bash\",\"-lc\",\"sed -n '1,10p' go.mod\"]}"}}`,
				`{"type":"function_call_output","timestamp":"` + ts + `","payload":{"call_id":"c1","exit_code":0,"output":"module x"}}`,
			},
			want: true,
		},
		{
			name:    "codex function_call echo not a read",
			harness: runner.HarnessCodex,
			lines: []string{
				`{"type":"function_call","timestamp":"` + ts + `","payload":{"name":"shell","call_id":"c1","arguments":"{\"command\":\"echo hi\"}"}}`,
				`{"type":"function_call_output","timestamp":"` + ts + `","payload":{"call_id":"c1","exit_code":0,"output":"hi"}}`,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sum, err := runner.ParseTranscript(tc.harness, path, time.Now(), 0, false)
			if err != nil {
				t.Fatalf("ParseTranscript() error = %v", err)
			}
			if sum.HasSuccessfulFileRead != tc.want {
				t.Fatalf("HasSuccessfulFileRead = %v, want %v", sum.HasSuccessfulFileRead, tc.want)
			}
		})
	}
}

func TestBuildForkCommand(t *testing.T) {
	hc, err := runner.BuildForkCommand(runner.HarnessClaude, "base-1", "fork-2")
	if err != nil {
		t.Fatalf("claude fork error = %v", err)
	}
	if got, want := hc.Format(), "claude --resume base-1 --fork-session --session-id fork-2"; got != want {
		t.Fatalf("claude fork = %q, want %q", got, want)
	}
	hc, err = runner.BuildForkCommand(runner.HarnessCodex, "codex-1", "")
	if err != nil {
		t.Fatalf("codex fork error = %v", err)
	}
	if got, want := hc.Format(), "codex fork codex-1"; got != want {
		t.Fatalf("codex fork = %q, want %q", got, want)
	}
	if _, err := runner.BuildForkCommand(runner.HarnessAgy, "agy-1", ""); err == nil {
		t.Fatal("agy fork succeeded, want error")
	}
}

func TestHandlePreCompactAndStop(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "worker", 1); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	jobFail, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "worker",
		Command:    []string{"echo", "agent"},
		Cwd:        cwd,
		SessionID:  "sess-fail",
		Checks:     []string{"exit 0", "exit 7"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "sess-fail",
		Harness: runner.HarnessClaude,
		JobID:   jobFail.ID,
		State:   runner.StateStuck,
	}); err != nil {
		t.Fatal(err)
	}
	p1, err := store.AddPromise(ctx, runner.DefaultNamespace, jobFail.ID, "Keep API backwards compatible")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := store.AddPromise(ctx, runner.DefaultNamespace, jobFail.ID, "Do not touch migrations")
	if err != nil {
		t.Fatal(err)
	}
	pDone, err := store.AddPromise(ctx, runner.DefaultNamespace, jobFail.ID, "Already finished item")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DonePromise(ctx, pDone.ID); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	text, err := runner.HandlePreCompact(ctx, store, runner.Config{}, runner.HookInput{SessionID: "sess-fail"}, now)
	if err != nil {
		t.Fatalf("HandlePreCompact() error = %v", err)
	}
	if !strings.Contains(text, p1.Body) || !strings.Contains(text, p2.Body) {
		t.Fatalf("pre-compact output %q missing open promises", text)
	}
	if strings.Contains(text, pDone.Body) {
		t.Fatalf("pre-compact output %q should not include done promise", text)
	}
	sess, err := store.GetSession(ctx, "sess-fail")
	if err != nil {
		t.Fatal(err)
	}
	if sess.LastCompactedAt != now.Unix() {
		t.Fatalf("LastCompactedAt = %d, want %d", sess.LastCompactedAt, now.Unix())
	}

	if err := runner.HandleStop(ctx, store, runner.HookInput{SessionID: "sess-fail", Cwd: cwd}); err != nil {
		t.Fatalf("HandleStop(fail) error = %v", err)
	}
	gotJob, err := store.GetJob(ctx, jobFail.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotJob.CheckStatus != runner.JobCheckFail {
		t.Fatalf("CheckStatus = %q, want %q", gotJob.CheckStatus, runner.JobCheckFail)
	}
	if len(gotJob.CheckResults) != 2 || gotJob.CheckResults[0].ExitCode != 0 || gotJob.CheckResults[1].ExitCode != 7 {
		t.Fatalf("CheckResults = %+v, want exit codes [0, 7]", gotJob.CheckResults)
	}

	jobPass, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "worker",
		Command:    []string{"echo", "agent"},
		Cwd:        cwd,
		SessionID:  "sess-pass",
		Checks:     []string{"true"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "sess-pass",
		Harness: runner.HarnessClaude,
		JobID:   jobPass.ID,
		State:   runner.StateStuck,
	}); err != nil {
		t.Fatal(err)
	}
	if err := runner.HandleStop(ctx, store, runner.HookInput{SessionID: "sess-pass", Cwd: cwd}); err != nil {
		t.Fatalf("HandleStop(pass) error = %v", err)
	}
	gotPass, err := store.GetJob(ctx, jobPass.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotPass.CheckStatus != runner.JobCheckPass {
		t.Fatalf("CheckStatus = %q, want %q", gotPass.CheckStatus, runner.JobCheckPass)
	}
	gotSess, err := store.GetSession(ctx, "sess-pass")
	if err != nil {
		t.Fatal(err)
	}
	if gotSess.State != runner.StateIdle {
		t.Fatalf("stuck session state after passing check = %q, want %q", gotSess.State, runner.StateIdle)
	}
}

func TestFormatMessagesReplyHint(t *testing.T) {
	peer := runner.Message{ID: "m1", SenderSessionID: "sess-peer", Kind: "message", Body: "please rebase"}
	senderless := runner.Message{ID: "m2", Kind: "message", Body: "build is green"}
	notification := runner.Message{ID: "m3", SenderSessionID: "sess-child", Kind: "child_summary", Body: "child done"}
	cases := []struct {
		name      string
		messages  []runner.Message
		wantHints int
	}{
		{"peer message", []runner.Message{peer}, 1},
		{"two peer messages", []runner.Message{peer, peer}, 1},
		{"mixed block", []runner.Message{senderless, peer}, 1},
		{"senderless and notification", []runner.Message{senderless, notification}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runner.FormatMessages(tc.messages)
			if hints := strings.Count(got, "relajo_message"); hints != tc.wantHints {
				t.Errorf("got %d hints in %q, want %d", hints, got, tc.wantHints)
			}
		})
	}
}

func TestHandlePreToolUseNativePeerSend(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	for _, id := range []string{"caller", "peer", "namesake", "agy-child"} {
		if err := store.UpsertSession(ctx, runner.Session{ID: id, Harness: runner.HarnessClaude}); err != nil {
			t.Fatal(err)
		}
	}
	for name, id := range map[string]string{"reviewer": "peer", "helper": "namesake"} {
		if err := store.SetAlias(ctx, name, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.AddCapability(ctx, "dev", 1); err != nil {
		t.Fatal(err)
	}
	job, err := store.AddJob(ctx, runner.AddJobParams{Capability: "dev", Command: []string{"true"}, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	child := runner.HookInput{SessionID: "agy-child", RootConversationID: "caller", Harness: runner.HarnessAgy, CamelCase: true}
	if err := runner.RecordHookSessionActivity(ctx, store, child, "", false, false); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "caller.jsonl")
	spawn := `{"type":"user","message":{"content":"go"}}` + "\n" +
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Agent","input":{"name":"helper"}}]}}` + "\n"
	if err := os.WriteFile(transcript, []byte(spawn), 0o644); err != nil {
		t.Fatal(err)
	}
	claude := func(to string) runner.HookInput {
		return runner.HookInput{SessionID: "caller", TranscriptPath: transcript, ToolName: "SendMessage", ToolInput: map[string]any{"to": to}}
	}
	agy := func(recipient string) runner.HookInput {
		return runner.HookInput{SessionID: "caller", RootConversationID: "caller", Harness: runner.HarnessAgy, CamelCase: true, ToolName: "send_message", ToolInput: map[string]any{"Recipient": recipient}}
	}
	const claudeDeny, agyDeny, agyAllow = `"permissionDecision":"deny"`, `"decision":"deny"`, `{"decision":"allow"}`
	cases := []struct {
		name string
		role string
		in   runner.HookInput
		want string
	}{
		{"claude alias", runner.RoleOrchestrator, claude("reviewer"), claudeDeny},
		{"claude session id", runner.RoleDirect, claude("peer"), claudeDeny},
		{"claude job id", runner.RoleWorker, claude(job.ID), claudeDeny},
		{"claude unknown", runner.RoleOrchestrator, claude("researcher"), ""},
		{"claude child sharing an alias", runner.RoleOrchestrator, claude("helper"), ""},
		{"claude own session", runner.RoleOrchestrator, claude("caller"), ""},
		{"agy alias", runner.RoleDirect, agy("reviewer"), agyDeny},
		{"agy subagent", runner.RoleOrchestrator, agy("agy-child"), agyAllow},
		{"agy unknown", runner.RoleOrchestrator, agy("nobody"), agyAllow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runner.HandlePreToolUseWithStore(ctx, store, tc.in, tc.role, runner.DefaultNamespace)
			if err != nil {
				t.Fatalf("got error %v, want nil", err)
			}
			if tc.want == "" && len(out) != 0 || !strings.Contains(string(out), tc.want) {
				t.Fatalf("got %s, want %q", out, tc.want)
			}
			if strings.Contains(tc.want, "deny") && !strings.Contains(string(out), "relajo_message") {
				t.Errorf("got %s, want a pointer to relajo_message", out)
			}
		})
	}
}

func TestRepeatedPreCompactCountsOneCompaction(t *testing.T) {
	cases := []struct {
		name        string
		compactions int
		seen        bool
		want        int
	}{
		{name: "one compaction", compactions: 1, seen: true, want: 1},
		{name: "two compactions", compactions: 2, seen: true, want: 2},
		{name: "session first seen at compaction", compactions: 1, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openTestStore(t)
			in := runner.HookInput{SessionID: "sess-repeat", Harness: runner.HarnessClaude}
			if tc.seen {
				if err := runner.HandleSessionStart(ctx, store, in, ""); err != nil {
					t.Fatal(err)
				}
			}
			for range tc.compactions {
				for range 2 {
					if _, err := runner.HandlePreCompact(ctx, store, runner.Config{}, in, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := runner.HandlePostCompact(ctx, store, runner.Config{}, nil, in, ""); err != nil {
					t.Fatal(err)
				}
			}
			sess, err := store.GetSession(ctx, in.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			events, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventCompaction})
			if err != nil {
				t.Fatal(err)
			}
			if sess.CompactionCount != tc.want || len(events) != tc.want {
				t.Fatalf("got count %d and %d events, want %d", sess.CompactionCount, len(events), tc.want)
			}
		})
	}
}
