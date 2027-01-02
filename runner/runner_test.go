package runner_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

type stubWakeRunner struct {
	mu    sync.Mutex
	calls []runner.HarnessCommand
}

const childStartHangGuard = time.Minute

func (s *stubWakeRunner) RunResume(_ context.Context, hc runner.HarnessCommand) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, hc)
	return nil
}

func (s *stubWakeRunner) Calls() []runner.HarnessCommand {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]runner.HarnessCommand, len(s.calls))
	copy(cp, s.calls)
	return cp
}

func openTestStore(t *testing.T) *runner.Store {
	t.Helper()
	store, err := runner.OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStoreOnCurrentSchemaCopy() error = %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("store.Close() error = %v", err)
		}
	})
	return store
}

func TestStoreHasSevenTablesAndWAL(t *testing.T) {
	store := openTestStore(t)
	var mode string
	if err := store.DB.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode query error = %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	var busy int
	if err := store.DB.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("busy_timeout query error = %v", err)
	}
	if busy != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busy)
	}
	wantTables := []string{"capabilities", "catalog_sync", "commitments", "conversation_roots", "dispatch_refusals", "events", "guard_overrides", "handoffs", "host_snapshots", "hosts", "jobs", "messages", "meters", "promises", "session_aliases", "session_hosts", "sessions", "sessions_fts", "sessions_fts_config", "sessions_fts_content", "sessions_fts_data", "sessions_fts_docsize", "sessions_fts_idx", "transcript_scans", "usage_errors", "usage_readings"}
	rows, err := store.DB.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		t.Fatalf("sqlite_master query error = %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan error = %v", err)
		}
		got = append(got, name)
	}
	if strings.Join(got, ",") != strings.Join(wantTables, ",") {
		t.Fatalf("tables = %v, want %v", got, wantTables)
	}
}

func TestMaxConcurrencyOneAcrossClaim(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "worker", 1); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.AddJob(ctx, runner.AddJobParams{
				Capability: "worker",
				Command:    []string{"true"},
				Cwd:        t.TempDir(),
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("AddJob error = %v", err)
		}
	}
	jobs, err := store.ListJobs(ctx, "")
	if err != nil {
		t.Fatalf("ListJobs error = %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}
	first, err := store.ClaimNextJob(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("first ClaimNextJob = %v, %v", first, err)
	}
	second, err := store.ClaimNextJob(ctx, time.Minute)
	if err != nil {
		t.Fatalf("second ClaimNextJob error = %v", err)
	}
	if second != nil {
		t.Fatalf("second ClaimNextJob = %v, want nil while first running", second)
	}
	if err := store.FinishJob(ctx, first.ID, 0, "ok"); err != nil {
		t.Fatalf("FinishJob error = %v", err)
	}
	next, err := store.ClaimNextJob(ctx, time.Minute)
	if err != nil || next == nil {
		t.Fatalf("next ClaimNextJob = %v, %v", next, err)
	}
	if next.ID != jobs[1].ID {
		t.Fatalf("next.ID = %q, want %q", next.ID, jobs[1].ID)
	}
}

func TestJobExitCodeAndStopProcessGroup(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "sh", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	failJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "sh",
		Command:    []string{"sh", "-c", "exit 3"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob fail error = %v", err)
	}
	srv := &runner.Server{Store: store, LeaseDuration: 5 * time.Second, PollInterval: 50 * time.Millisecond}
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick error = %v", err)
	}
	gotFail, err := store.GetJob(ctx, failJob.ID)
	if err != nil {
		t.Fatalf("GetJob error = %v", err)
	}
	if gotFail.Status != runner.JobStatusFailed {
		t.Fatalf("status = %q, want %q", gotFail.Status, runner.JobStatusFailed)
	}
	if !gotFail.ExitCode.Valid || gotFail.ExitCode.Int64 != 3 {
		t.Fatalf("exit_code = %v, want 3", gotFail.ExitCode)
	}

	pidFile := filepath.Join(t.TempDir(), "child.pid")
	longJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "sh",
		Command:    []string{"sh", "-c", fmt.Sprintf("sleep 60 & echo $! > %s; wait", pidFile)},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob long error = %v", err)
	}
	var wg sync.WaitGroup
	if err := srv.Tick(ctx, &wg); err != nil {
		t.Fatalf("Tick long error = %v", err)
	}
	deadline := time.Now().Add(childStartHangGuard)
	var childPID int
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil && strings.TrimSpace(string(data)) != "" {
			_, _ = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &childPID)
			if childPID > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatalf("child pid was not recorded")
	}
	stopped, err := store.StopJob(ctx, longJob.ID)
	if err != nil {
		t.Fatalf("StopJob error = %v", err)
	}
	if stopped.Status != runner.JobStatusFailed {
		t.Fatalf("stopped status = %q, want failed", stopped.Status)
	}
	wg.Wait()
	if err := syscall.Kill(childPID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("child process %d still alive after stop: err=%v", childPID, err)
	}
}

func TestLeaseExpiryAndStartTimeProtection(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "sh", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	now := time.Now()
	store.Now = func() time.Time { return now }

	nonIdemp, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "sh",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob nonIdemp error = %v", err)
	}
	idemp, err := store.AddJob(ctx, runner.AddJobParams{
		Capability: "sh",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Idempotent: true,
	})
	if err != nil {
		t.Fatalf("AddJob idemp error = %v", err)
	}
	decoy := exec.Command("sleep", "60")
	if err := decoy.Start(); err != nil {
		t.Fatalf("start decoy error = %v", err)
	}
	t.Cleanup(func() {
		_ = decoy.Process.Kill()
		_ = decoy.Wait()
	})
	decoyPID := decoy.Process.Pid

	if _, err := store.ClaimNextJob(ctx, 2*time.Second); err != nil {
		t.Fatalf("claim 1 error = %v", err)
	}
	if _, err := store.ClaimNextJob(ctx, 2*time.Second); err != nil {
		t.Fatalf("claim 2 error = %v", err)
	}
	if err := store.RecordJobProcess(ctx, nonIdemp.ID, decoyPID, decoyPID, "wrong-start-time"); err != nil {
		t.Fatalf("RecordJobProcess error = %v", err)
	}

	now = now.Add(5 * time.Second)
	reaped, err := store.ReapExpiredLeases(ctx)
	if err != nil {
		t.Fatalf("ReapExpiredLeases error = %v", err)
	}
	if reaped != 2 {
		t.Fatalf("reaped = %d, want 2", reaped)
	}
	gotNon, err := store.GetJob(ctx, nonIdemp.ID)
	if err != nil {
		t.Fatalf("GetJob nonIdemp error = %v", err)
	}
	if gotNon.Status != runner.JobStatusFailed {
		t.Fatalf("non-idempotent status = %q, want failed", gotNon.Status)
	}
	gotIdemp, err := store.GetJob(ctx, idemp.ID)
	if err != nil {
		t.Fatalf("GetJob idemp error = %v", err)
	}
	if gotIdemp.Status != runner.JobStatusQueued {
		t.Fatalf("idempotent status = %q, want queued", gotIdemp.Status)
	}
	if err := syscall.Kill(decoyPID, 0); err != nil {
		t.Fatalf("decoy process %d was signalled despite mismatched start time: %v", decoyPID, err)
	}
}

func TestParseTranscriptHarnessesAndStuckPatterns(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-2 * time.Minute).Format(time.RFC3339)
	old := now.Add(-10 * time.Minute).Format(time.RFC3339)

	cases := []struct {
		name      string
		harness   string
		lines     []string
		wantState string
		prevStuck bool
		cleared   int
	}{
		{
			name:    "claude working",
			harness: runner.HarnessClaude,
			lines: []string{
				fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"content":[{"type":"tool_use","name":"bash","input":{"cmd":"ls"}}]}}`, recent),
			},
			wantState: runner.StateWorking,
		},
		{
			name:    "codex idle",
			harness: runner.HarnessCodex,
			lines: []string{
				fmt.Sprintf(`{"timestamp":"%s","ordinal":1,"type":"function_call","payload":{"name":"shell","arguments":"pwd"},"metadata":{}}`, old),
			},
			wantState: runner.StateIdle,
		},
		{
			name:    "agy working",
			harness: runner.HarnessAgy,
			lines: []string{
				fmt.Sprintf(`{"step_index":1,"source":"agent","type":"tool","status":"completed","created_at":"%s","tool_calls":[{"name":"read"}]}`, recent),
			},
			wantState: runner.StateWorking,
		},
		{
			name:    "claude stuck same tool error three times",
			harness: runner.HarnessClaude,
			lines: []string{
				fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"content":[{"type":"tool_use","name":"bash","input":{"cmd":"bad"}}]}}`, recent),
				fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":[{"type":"tool_result","is_error":true,"content":"boom"}]},"toolUseResult":{"error":"boom"}}`, recent),
				fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"content":[{"type":"tool_use","name":"bash","input":{"cmd":"bad"}}]}}`, recent),
				fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":[{"type":"tool_result","is_error":true,"content":"boom"}]},"toolUseResult":{"error":"boom"}}`, recent),
				fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"content":[{"type":"tool_use","name":"bash","input":{"cmd":"bad"}}]}}`, recent),
				fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":[{"type":"tool_result","is_error":true,"content":"boom"}]},"toolUseResult":{"error":"boom"}}`, recent),
			},
			wantState: runner.StateStuck,
		},
		{
			name:    "claude stuck three compactions",
			harness: runner.HarnessClaude,
			lines: []string{
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
			},
			wantState: runner.StateStuck,
		},
		{
			name:    "stuck cleared by checked pass",
			harness: runner.HarnessClaude,
			lines: []string{
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
				fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","timestamp":"%s"}`, recent),
			},
			cleared:   3,
			wantState: runner.StateWorking,
		},
		{
			name:    "stuck cleared by later tool progress",
			harness: runner.HarnessAgy,
			lines: []string{
				fmt.Sprintf(`{"step_index":1,"source":"agent","type":"tool","status":"error","created_at":"%s","tool_calls":[{"name":"sh","args":"x"}],"error":"fail"}`, recent),
				fmt.Sprintf(`{"step_index":2,"source":"agent","type":"tool","status":"error","created_at":"%s","tool_calls":[{"name":"sh","args":"x"}],"error":"fail"}`, recent),
				fmt.Sprintf(`{"step_index":3,"source":"agent","type":"tool","status":"error","created_at":"%s","tool_calls":[{"name":"sh","args":"x"}],"error":"fail"}`, recent),
				fmt.Sprintf(`{"step_index":4,"source":"agent","type":"tool","status":"completed","created_at":"%s","tool_calls":[{"name":"sh","args":"y"}]}`, recent),
			},
			wantState: runner.StateWorking,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatalf("WriteFile error = %v", err)
			}
			sum, err := runner.ParseTranscript(tc.harness, path, now, tc.cleared, tc.prevStuck)
			if err != nil {
				t.Fatalf("ParseTranscript error = %v", err)
			}
			if sum.State != tc.wantState {
				t.Fatalf("state = %q, want %q (reason=%q)", sum.State, tc.wantState, sum.StuckReason)
			}
		})
	}
}

func TestResumeCommandModelSelection(t *testing.T) {
	cases := []struct {
		name    string
		sess    runner.Session
		message string
		effort  string
		want    string
	}{
		{"claude stored", runner.Session{ID: "s1", Harness: runner.HarnessClaude, Model: "m1"}, "", "", "claude --model m1 --resume s1"},
		{"codex effort", runner.Session{ID: "s1", Harness: runner.HarnessCodex, Model: "m1"}, "", "high", "codex resume --model m1 -c model_reasoning_effort=high s1"},
		{"agy headless stored", runner.Session{ID: "s1", Harness: runner.HarnessAgy, Model: "m1"}, "go", "", "agy --print go --conversation s1 --model m1 --effort low"},
		{"claude headless configured cheap", runner.Session{ID: "s1", Harness: runner.HarnessClaude}, "go", "", "claude --print --resume s1 go --model cheap-model --effort low"},
		{"codex headless cheap tier for claude only", runner.Session{ID: "s1", Harness: runner.HarnessCodex}, "go", "", "codex exec resume --skip-git-repo-check -c model_reasoning_effort=low s1 go"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := runner.Config{Tiers: map[string]runner.Tier{"cheap": {Harness: runner.HarnessClaude, Model: "cheap-model"}}}
			hc, err := runner.BuildResumeCommand(cfg, tc.sess, tc.message, tc.effort)
			if err != nil {
				t.Fatalf("BuildResumeCommand error = %v", err)
			}
			if got := hc.Format(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResumeCommandClaudeWithCheapTierForCodexOnlyUsesCLIDefault(t *testing.T) {
	cfg := runner.Config{Tiers: map[string]runner.Tier{"cheap": {Harness: runner.HarnessCodex, Model: "cheap-model"}}}
	hc, err := runner.BuildResumeCommand(cfg, runner.Session{ID: "s1", Harness: runner.HarnessClaude}, "go", "")
	if err != nil {
		t.Fatalf("BuildResumeCommand error = %v", err)
	}
	if got, want := hc.Format(), "claude --print --resume s1 go --effort low"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResumeCommandBypass(t *testing.T) {
	const claudeEnv = "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1 "
	cases := []struct {
		name    string
		harness string
		message string
		allow   bool
		want    string
	}{
		{"claude interactive allowed", runner.HarnessClaude, "", true, claudeEnv + "claude --model m1 --permission-mode bypassPermissions --resume s1"},
		{"claude interactive refused", runner.HarnessClaude, "", false, "claude --model m1 --resume s1"},
		{"claude headless allowed", runner.HarnessClaude, "go", true, claudeEnv + "claude --print --resume s1 go --model m1 --effort low --permission-mode bypassPermissions"},
		{"claude headless refused", runner.HarnessClaude, "go", false, "claude --print --resume s1 go --model m1 --effort low"},
		{"codex interactive allowed", runner.HarnessCodex, "", true, "codex resume --model m1 --dangerously-bypass-approvals-and-sandbox s1"},
		{"codex interactive refused", runner.HarnessCodex, "", false, "codex resume --model m1 s1"},
		{"codex headless allowed", runner.HarnessCodex, "go", true, "codex exec resume --skip-git-repo-check --model m1 -c model_reasoning_effort=low --dangerously-bypass-approvals-and-sandbox s1 go"},
		{"codex headless refused", runner.HarnessCodex, "go", false, "codex exec resume --skip-git-repo-check --model m1 -c model_reasoning_effort=low s1 go"},
		{"agy interactive allowed", runner.HarnessAgy, "", true, "agy --conversation s1 --model m1 --dangerously-skip-permissions"},
		{"agy interactive refused", runner.HarnessAgy, "", false, "agy --conversation s1 --model m1"},
		{"agy headless allowed", runner.HarnessAgy, "go", true, "agy --print go --conversation s1 --model m1 --effort low --dangerously-skip-permissions"},
		{"agy headless refused", runner.HarnessAgy, "go", false, "agy --print go --conversation s1 --model m1 --effort low"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := runner.Session{ID: "s1", Harness: tc.harness, Model: "m1", Kind: runner.KindWorker, RelajoMCP: true}
			hc, err := runner.BuildResumeCommand(runner.Config{AllowBypass: tc.allow}, sess, tc.message, "")
			if err != nil {
				t.Fatalf("BuildResumeCommand error = %v", err)
			}
			if got := hc.Format(); got != tc.want {
				t.Fatalf("command: got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStartCommandClaudeBypassEnv(t *testing.T) {
	cases := []struct {
		name  string
		allow bool
		want  bool
	}{
		{"allowed", true, true},
		{"refused", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hc, err := runner.BuildStartCommand(runner.HarnessClaude, "m1", "", "hi", "sid-1", runner.Config{AllowBypass: tc.allow})
			if err != nil {
				t.Fatalf("BuildStartCommand error = %v", err)
			}
			if got := slices.Contains(hc.Env, "CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1"); got != tc.want {
				t.Fatalf("bypass environment flag: got %t, want %t (%v)", got, tc.want, hc.Env)
			}
		})
	}
}

func TestResumeOnOwningHostKeepsBypassEnvInsideTmuxScript(t *testing.T) {
	cases := []struct {
		name    string
		hasTmux bool
	}{
		{"with tmux", true},
		{"without tmux", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			seen := filepath.Join(t.TempDir(), "seen")
			tmuxSeen := filepath.Join(t.TempDir(), "tmux")
			if err := os.Symlink("/usr/bin/env", filepath.Join(bin, "env")); err != nil {
				t.Fatal(err)
			}
			scripts := map[string]string{
				"claude":      `printf '%s' "$CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS" > ` + seen,
				"login-shell": `exec /bin/sh -c "$2"`,
			}
			if tc.hasTmux {
				scripts["tmux"] = ": > " + tmuxSeen + "\nwhile [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\""
			}
			for name, body := range scripts {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cfg := runner.Config{AllowBypass: true, Hosts: map[string]runner.HostConfig{"studio": {Name: "studio", SSH: "studio-ssh"}}}
			sess := runner.Session{ID: "s1", Harness: runner.HarnessClaude, Host: "studio"}
			resume, err := runner.BuildResumeCommand(cfg, sess, "", "")
			if err != nil {
				t.Fatalf("BuildResumeCommand error = %v", err)
			}
			hc, err := runner.ResumeOnOwningHost(t.Context(), nil, cfg, sess, resume, runner.TmuxSession{Name: "rel-claude-s1", Title: "s1 · claude (#H)"})
			if err != nil {
				t.Fatalf("ResumeOnOwningHost error = %v", err)
			}
			remote := exec.CommandContext(t.Context(), "/bin/sh", "-c", hc.Args[len(hc.Args)-1])
			remote.Env = []string{"PATH=" + bin, "SHELL=" + filepath.Join(bin, "login-shell")}
			if out, err := remote.CombinedOutput(); err != nil {
				t.Fatalf("remote script error = %v: %s", err, out)
			}
			got, err := os.ReadFile(seen)
			if err != nil {
				t.Fatalf("claude was not run: %v", err)
			}
			if string(got) != "1" {
				t.Errorf("bypass environment flag: got %q, want %q", got, "1")
			}
			_, err = os.Stat(tmuxSeen)
			if usedTmux := err == nil; usedTmux != tc.hasTmux {
				t.Errorf("ran through tmux: got %t, want %t", usedTmux, tc.hasTmux)
			}
		})
	}
}

func TestResumeAndStartCommands(t *testing.T) {
	resumeCases := []struct {
		harness string
		want    string
	}{
		{runner.HarnessClaude, "claude --resume s1"},
		{runner.HarnessCodex, "codex resume s1"},
		{runner.HarnessAgy, "agy --conversation s1"},
	}
	for _, tc := range resumeCases {
		t.Run("resume/"+tc.harness, func(t *testing.T) {
			hc, err := runner.BuildResumeCommand(runner.Config{}, runner.Session{ID: "s1", Harness: tc.harness}, "", "")
			if err != nil {
				t.Fatalf("BuildResumeCommand error = %v", err)
			}
			if got := hc.Format(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	safeCfg := runner.Config{AllowBypass: false}
	bypassCfg := runner.Config{AllowBypass: true}

	cSafe, err := runner.BuildStartCommand(runner.HarnessClaude, "m1", "", "hi", "sid-1", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	gotCSafe := cSafe.Format()
	for _, part := range []string{
		"ENABLE_PROMPT_CACHING_1H=1",
		"RELAJO_SESSION=sid-1",
		"--tools Bash,Read,Edit,Write",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--system-prompt",
		"--disallowedTools Agent",
		"--permission-mode auto",
		"--effort low",
		"--model m1",
		"--session-id sid-1",
	} {
		if !strings.Contains(gotCSafe, part) {
			t.Fatalf("claude safe command %q missing %q", gotCSafe, part)
		}
	}
	if strings.Contains(gotCSafe, "CLAUDE_CODE_AUTO_COMPACT_WINDOW") {
		t.Fatalf("non-haiku claude command should not set compact window: %q", gotCSafe)
	}
	cHaiku, err := runner.BuildStartCommand(runner.HarnessClaude, "claude-haiku-4-5", "medium", "hi", "sid-2", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	gotCHaiku := cHaiku.Format()
	if !strings.Contains(gotCHaiku, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=100000") || !strings.Contains(gotCHaiku, "--effort medium") {
		t.Fatalf("claude haiku command = %q", gotCHaiku)
	}
	if strings.Contains(gotCSafe, "--mcp-config") {
		t.Fatalf("got %q, want no MCP server for an unrequested claude worker", gotCSafe)
	}
	cWithMCP, err := runner.BuildStartCommand(runner.HarnessClaude, "m1", "", "hi", "sid-1", safeCfg, runner.WithRelajoMCP("/opt/rel", "/data/rel.db"))
	if err != nil {
		t.Fatal(err)
	}
	gotCWithMCP := cWithMCP.Format()
	for _, part := range []string{
		"--strict-mcp-config",
		`--mcp-config '{"mcpServers":{"relajo":{"args":["--db","/data/rel.db","mcp"],"command":"/opt/rel","type":"stdio"}}}' --disable-slash-commands`,
	} {
		if !strings.Contains(gotCWithMCP, part) {
			t.Fatalf("got %q, want it to contain %q", gotCWithMCP, part)
		}
	}
	cBypass, err := runner.BuildStartCommand(runner.HarnessClaude, "", "", "hi", "sid-1", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cBypass.Format(), "--permission-mode bypassPermissions") {
		t.Fatalf("claude bypass command %q missing bypassPermissions", cBypass.Format())
	}

	xSafe, err := runner.BuildStartCommand(runner.HarnessCodex, "", "", "hi", "", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	gotXSafe := xSafe.Format()
	for _, part := range []string{"codex exec --json", "features.multi_agent=false", "model_reasoning_effort=low", "--approve-for-me", "-c mcp_servers.relajo.enabled=false", `-c 'mcp_servers.relajo.command="rel"'`} {
		if !strings.Contains(gotXSafe, part) {
			t.Fatalf("codex safe command %q missing %q", gotXSafe, part)
		}
	}
	for _, forbidden := range []string{"--tools", "--strict-mcp-config", "--disable-slash-commands", "--system-prompt", "CLAUDE_CODE_AUTO_COMPACT_WINDOW"} {
		if strings.Contains(gotXSafe, forbidden) {
			t.Fatalf("codex command should not contain lean flag %q: %q", forbidden, gotXSafe)
		}
	}
	xWithMCP, err := runner.BuildStartCommand(runner.HarnessCodex, "", "", "hi", "", safeCfg, runner.WithRelajoMCP("/opt/rel", "/data/rel.db"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(xWithMCP.Format(), "mcp_servers") {
		t.Fatalf("got %q, want no MCP override for a requested codex worker", xWithMCP.Format())
	}
	xBypass, err := runner.BuildStartCommand(runner.HarnessCodex, "", "high", "hi", "", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xBypass.Format(), "--dangerously-bypass-approvals-and-sandbox") || !strings.Contains(xBypass.Format(), "model_reasoning_effort=high") {
		t.Fatalf("codex bypass command = %q", xBypass.Format())
	}

	aSafe, err := runner.BuildStartCommand(runner.HarnessAgy, "", "", "hi", "", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	gotASafe := aSafe.Format()
	for _, part := range []string{"agy --print hi --output-format stream-json", "--mode auto", "--effort low"} {
		if !strings.Contains(gotASafe, part) {
			t.Fatalf("agy safe command %q missing %q", gotASafe, part)
		}
	}
	if len(aSafe.Warnings) == 0 {
		t.Fatalf("agy safe command missing subagent warning")
	}
	for _, forbidden := range []string{"--tools", "--strict-mcp-config", "--disable-slash-commands", "--system-prompt", "CLAUDE_CODE_AUTO_COMPACT_WINDOW"} {
		if strings.Contains(gotASafe, forbidden) {
			t.Fatalf("agy command should not contain lean flag %q: %q", forbidden, gotASafe)
		}
	}
	aBypass, err := runner.BuildStartCommand(runner.HarnessAgy, "", "", "hi", "", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aBypass.Format(), "--dangerously-skip-permissions") {
		t.Fatalf("agy bypass command = %q", aBypass.Format())
	}

	for _, badEffort := range []string{"xhigh", "max"} {
		for _, h := range []string{runner.HarnessClaude, runner.HarnessCodex, runner.HarnessAgy} {
			if _, err := runner.BuildStartCommand(h, "", badEffort, "hi", "", safeCfg); err == nil {
				t.Fatalf("expected error for harness=%s effort=%s, got nil", h, badEffort)
			}
		}
	}
}

func TestConfigRefusesBadTierEffort(t *testing.T) {
	for _, bad := range []string{"xhigh", "max"} {
		t.Run(bad, func(t *testing.T) {
			cfgPath := filepath.Join(t.TempDir(), "config.toml")
			content := fmt.Sprintf("[tiers.cheap]\nharness = \"claude\"\nmodel = \"haiku\"\ncapability = \"c\"\neffort = %q\n", bad)
			if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := runner.LoadConfig(cfgPath); err == nil {
				t.Fatalf("LoadConfig allowed effort=%q, want error", bad)
			}
		})
	}
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := "[tiers.cheap]\nharness = \"claude\"\nmodel = \"haiku\"\ncapability = \"c\"\neffort = \"high\"\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig valid error = %v", err)
	}
	if got := cfg.Tiers["cheap"].Effort; got != "high" {
		t.Fatalf("tier effort = %q, want high", got)
	}
}

func TestMCPRelajoSpawn(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.AddCapability(ctx, "cap-cheap", 1); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{ID: "parent-1", Harness: runner.HarnessClaude, Depth: 1}); err != nil {
		t.Fatal(err)
	}
	cfg := runner.Config{
		Path:      filepath.Join(t.TempDir(), "config.toml"),
		WarnDepth: 1,
		Tiers: map[string]runner.Tier{
			"cheap": {Name: "cheap", Harness: "claude", Model: "haiku", Capability: "cap-cheap"},
		},
	}
	mcp := &runner.MCPServer{
		Store:     store,
		Config:    cfg,
		Namespace: "default",
		RelBinary: "rel",
		HasEnvFunc: func(k string) (string, bool) {
			if k == "RELAJO_SESSION" {
				return "parent-1", true
			}
			return "", false
		},
	}

	if _, isErr := mcp.CallSpawn(ctx, map[string]any{"task": "do it", "tier": "review"}); !isErr {
		t.Fatal("missing tier table was not refused")
	}
	if msg, isErr := mcp.CallSpawn(ctx, map[string]any{"task": "do it", "extra": true}); !isErr || !strings.Contains(msg, `unknown argument "extra"`) || strings.Contains(msg, "bypass") {
		t.Fatalf("extra arg got (%q, %v), want a plain unknown argument error", msg, isErr)
	}
	if msg, isErr := mcp.CallSpawn(ctx, map[string]any{"task": "do it", "permission_mode": "bypassPermissions"}); !isErr || !strings.Contains(msg, cfg.Path) {
		t.Fatalf("bypass arg got (%q, %v), want refusal naming %q", msg, isErr, cfg.Path)
	}

	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"relajo_spawn","arguments":{"task":"build feature"}}}` + "\n"
	var out bytes.Buffer
	if err := mcp.Serve(ctx, strings.NewReader(in), &out); err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	var resp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response error = %v, raw=%q", err, out.String())
	}
	if resp.Result.IsError || len(resp.Result.Content) == 0 {
		t.Fatalf("unexpected MCP response: %+v", resp)
	}
	text := resp.Result.Content[0].Text
	if !strings.Contains(text, "warning: spawn depth 2 exceeds warn_depth 1") {
		t.Fatalf("expected depth warning in reply, got %q", text)
	}
	jobs, err := store.ListJobs(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ParentSessionID != "parent-1" || !jobs[0].WarnDepthExceeded {
		t.Fatalf("unexpected jobs: %+v", jobs)
	}
}

func TestWakeOnJobEndAndWaitingPingsAndCacheExpiry(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }

	if err := store.AddCapability(ctx, "sh", 4); err != nil {
		t.Fatal(err)
	}

	waitingTranscript := filepath.Join(t.TempDir(), "waiting.jsonl")
	baseTS := now.Format(time.RFC3339)
	if err := os.WriteFile(waitingTranscript, []byte(fmt.Sprintf(`{"type":"assistant","timestamp":"%s"}`+"\n", baseTS)), 0o644); err != nil {
		t.Fatal(err)
	}

	expiredTranscript := filepath.Join(t.TempDir(), "expired.jsonl")
	expiredTS := now.Add(-61 * time.Minute).Format(time.RFC3339)
	if err := os.WriteFile(expiredTranscript, []byte(fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":"original task"}}`+"\n", expiredTS)), 0o644); err != nil {
		t.Fatal(err)
	}

	soloTranscript := filepath.Join(t.TempDir(), "solo.jsonl")
	soloTS := now.Add(-56 * time.Minute).Format(time.RFC3339)
	if err := os.WriteFile(soloTranscript, []byte(fmt.Sprintf(`{"type":"assistant","timestamp":"%s"}`+"\n", soloTS)), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "parent-waiting",
		Harness:    runner.HarnessClaude,
		Transcript: waitingTranscript,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:          "parent-expired",
		Harness:     runner.HarnessClaude,
		Transcript:  expiredTranscript,
		Cwd:         "/work/repo",
		FirstPrompt: "fix the widget",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "solo-idle",
		Harness:    runner.HarnessClaude,
		Transcript: soloTranscript,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "waiting-expired",
		Harness:    runner.HarnessClaude,
		Transcript: expiredTranscript,
	}); err != nil {
		t.Fatal(err)
	}

	unfinishedJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability:      "sh",
		Command:         []string{"sleep", "60"},
		Cwd:             t.TempDir(),
		ParentSessionID: "parent-waiting",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddJob(ctx, runner.AddJobParams{
		Capability:      "sh",
		Command:         []string{"sleep", "60"},
		Cwd:             t.TempDir(),
		ParentSessionID: "waiting-expired",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimNextJob(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClaimNextJob(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}

	finishedJob, err := store.AddJob(ctx, runner.AddJobParams{
		Capability:      "sh",
		Command:         []string{"sh", "-c", "echo done"},
		Cwd:             t.TempDir(),
		ParentSessionID: "parent-expired",
	})
	if err != nil {
		t.Fatal(err)
	}

	waker := &stubWakeRunner{}
	srv := &runner.Server{
		Store:      store,
		Config:     runner.Config{WarmAfterMinutes: 55, Tiers: cheapClaudeTiers()},
		WakeRunner: waker,
	}

	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("first Tick error = %v", err)
	}
	now = now.Add(55 * time.Minute)
	if err := srv.ProcessIdlePings(ctx); err != nil {
		t.Fatalf("55m ProcessIdlePings error = %v", err)
	}
	replyTS := now.Format(time.RFC3339)
	if err := os.WriteFile(waitingTranscript, []byte(
		fmt.Sprintf(`{"type":"assistant","timestamp":"%s"}`+"\n"+`{"type":"assistant","timestamp":"%s"}`+"\n", baseTS, replyTS),
	), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(54 * time.Minute)
	if err := srv.ProcessIdlePings(ctx); err != nil {
		t.Fatalf("109m ProcessIdlePings error = %v", err)
	}
	now = now.Add(1 * time.Minute)
	if err := srv.ProcessIdlePings(ctx); err != nil {
		t.Fatalf("110m ProcessIdlePings error = %v", err)
	}
	_ = unfinishedJob

	calls := waker.Calls()
	pingWaiting := 0
	pingSolo := 0
	pingWaitingExpired := 0
	expiredResumed := 0
	freshStarted := 0
	for _, c := range calls {
		joined := c.Format()
		if strings.Contains(joined, "parent-waiting") && strings.Contains(joined, "Ping:") {
			pingWaiting++
		}
		if strings.Contains(joined, "solo-idle") && strings.Contains(joined, "Ping:") {
			pingSolo++
		}
		if strings.Contains(joined, "waiting-expired") {
			pingWaitingExpired++
		}
		if strings.Contains(joined, "--resume parent-expired") {
			expiredResumed++
		}
		if strings.Contains(joined, "claude") && strings.Contains(joined, "--session-id") && strings.Contains(joined, finishedJob.ID) {
			for _, want := range []string{"fix the widget", "/work/repo", expiredTranscript, finishedJob.ID, "done"} {
				if !strings.Contains(joined, want) {
					t.Fatalf("fresh session prompt missing %q: %s", want, joined)
				}
			}
			freshStarted++
		}
	}
	if pingWaiting != 2 {
		t.Fatalf("waiting parent ping count = %d, want 2 (calls=%v)", pingWaiting, calls)
	}
	if pingSolo != 0 {
		t.Fatalf("solo idle ping count = %d, want 0 (calls=%v)", pingSolo, calls)
	}
	if pingWaitingExpired != 0 {
		t.Fatalf("waiting expired ping count = %d, want 0 (calls=%v)", pingWaitingExpired, calls)
	}
	if expiredResumed != 0 {
		t.Fatalf("expired parent resumed count = %d, want 0", expiredResumed)
	}
	if freshStarted != 1 {
		t.Fatalf("fresh session start count = %d, want 1 (calls=%v)", freshStarted, calls)
	}
}

func TestHasSuccessfulToolResultByHarness(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ts := now.Format(time.RFC3339)

	cases := []struct {
		name    string
		harness string
		line    string
		want    bool
	}{
		{
			name:    "claude tool_result without is_error",
			harness: runner.HarnessClaude,
			line:    fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":[{"type":"tool_result","content":"ok"}]}}`, ts),
			want:    true,
		},
		{
			name:    "claude tool_result with is_error",
			harness: runner.HarnessClaude,
			line:    fmt.Sprintf(`{"type":"user","timestamp":"%s","message":{"content":[{"type":"tool_result","is_error":true,"content":"fail"}]}}`, ts),
			want:    false,
		},
		{
			name:    "codex command_execution exit 0",
			harness: runner.HarnessCodex,
			line:    fmt.Sprintf(`{"timestamp":"%s","type":"item.completed","item":{"type":"command_execution","command":"ls","exit_code":0,"status":"completed"}}`, ts),
			want:    true,
		},
		{
			name:    "codex command_execution exit 1",
			harness: runner.HarnessCodex,
			line:    fmt.Sprintf(`{"timestamp":"%s","type":"item.completed","item":{"type":"command_execution","command":"false","exit_code":1,"status":"failed"}}`, ts),
			want:    false,
		},
		{
			name:    "codex function_call_output exit 0",
			harness: runner.HarnessCodex,
			line:    fmt.Sprintf(`{"timestamp":"%s","type":"function_call_output","payload":{"exit_code":0,"output":"done"}}`, ts),
			want:    true,
		},
		{
			name:    "codex function_call_output exit 2",
			harness: runner.HarnessCodex,
			line:    fmt.Sprintf(`{"timestamp":"%s","type":"function_call_output","payload":{"exit_code":2,"output":"err"}}`, ts),
			want:    false,
		},
		{
			name:    "agy DONE with tool_calls",
			harness: runner.HarnessAgy,
			line:    fmt.Sprintf(`{"type":"tool","status":"DONE","created_at":"%s","tool_calls":[{"name":"bash"}]}`, ts),
			want:    true,
		},
		{
			name:    "agy DONE without tool_calls",
			harness: runner.HarnessAgy,
			line:    fmt.Sprintf(`{"type":"assistant","status":"DONE","created_at":"%s"}`, ts),
			want:    false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "t.jsonl")
			if err := os.WriteFile(p, []byte(tc.line+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			sum, err := runner.ParseTranscript(tc.harness, p, now, 0, false)
			if err != nil {
				t.Fatalf("ParseTranscript error = %v", err)
			}
			if sum.HasSuccessfulToolResult != tc.want {
				t.Fatalf("HasSuccessfulToolResult = %v, want %v", sum.HasSuccessfulToolResult, tc.want)
			}
		})
	}
}
