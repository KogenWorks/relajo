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
	store, err := runner.OpenStore(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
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
	wantTables := []string{"capabilities", "hosts", "jobs", "messages", "meters", "promises", "sessions"}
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
	deadline := time.Now().Add(3 * time.Second)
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
			hc, err := runner.BuildResumeCommand(tc.harness, "s1", "")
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

	cSafe, err := runner.BuildStartCommand(runner.HarnessClaude, "m1", "hi", "sid-1", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	gotCSafe := cSafe.Format()
	for _, part := range []string{"ENABLE_PROMPT_CACHING_1H=1", "RELAJO_SESSION=sid-1", "--disallowedTools Agent", "--permission-mode default", "--model m1", "--session-id sid-1"} {
		if !strings.Contains(gotCSafe, part) {
			t.Fatalf("claude safe command %q missing %q", gotCSafe, part)
		}
	}
	cBypass, err := runner.BuildStartCommand(runner.HarnessClaude, "", "hi", "sid-1", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cBypass.Format(), "--permission-mode bypassPermissions") {
		t.Fatalf("claude bypass command %q missing bypassPermissions", cBypass.Format())
	}

	xSafe, err := runner.BuildStartCommand(runner.HarnessCodex, "", "hi", "", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xSafe.Format(), "features.multi_agent=false") || !strings.Contains(xSafe.Format(), "--ask-for-approval on-request") {
		t.Fatalf("codex safe command = %q", xSafe.Format())
	}
	xBypass, err := runner.BuildStartCommand(runner.HarnessCodex, "", "hi", "", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xBypass.Format(), "--dangerously-bypass-approvals-and-sandbox") {
		t.Fatalf("codex bypass command = %q", xBypass.Format())
	}

	aSafe, err := runner.BuildStartCommand(runner.HarnessAgy, "", "hi", "", safeCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aSafe.Format(), "--mode auto") || len(aSafe.Warnings) == 0 {
		t.Fatalf("agy safe command = %q warnings=%v", aSafe.Format(), aSafe.Warnings)
	}
	aBypass, err := runner.BuildStartCommand(runner.HarnessAgy, "", "hi", "", bypassCfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aBypass.Format(), "--dangerously-skip-permissions") {
		t.Fatalf("agy bypass command = %q", aBypass.Format())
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
	if msg, isErr := mcp.CallSpawn(ctx, map[string]any{"task": "do it", "extra": true}); !isErr || !strings.Contains(msg, cfg.Path) {
		t.Fatalf("extra arg got (%q, %v), want refusal naming %q", msg, isErr, cfg.Path)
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

func TestWakeOnJobEndAndIdlePing(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }

	if err := store.AddCapability(ctx, "sh", 2); err != nil {
		t.Fatal(err)
	}

	idleTranscript := filepath.Join(t.TempDir(), "idle.jsonl")
	oldTS := now.Add(-56 * time.Minute).Format(time.RFC3339)
	if err := os.WriteFile(idleTranscript, []byte(fmt.Sprintf(`{"type":"assistant","timestamp":"%s"}`+"\n", oldTS)), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "parent-wake",
		Harness:    runner.HarnessClaude,
		Transcript: idleTranscript,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:         "solo-idle",
		Harness:    runner.HarnessClaude,
		Transcript: idleTranscript,
	}); err != nil {
		t.Fatal(err)
	}

	job, err := store.AddJob(ctx, runner.AddJobParams{
		Capability:      "sh",
		Command:         []string{"sh", "-c", "echo done"},
		Cwd:             t.TempDir(),
		ParentSessionID: "parent-wake",
	})
	if err != nil {
		t.Fatal(err)
	}

	waker := &stubWakeRunner{}
	srv := &runner.Server{
		Store:      store,
		Config:     runner.Config{WarmAfterMinutes: 55},
		WakeRunner: waker,
	}

	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("first Tick error = %v", err)
	}
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("second Tick error = %v", err)
	}

	calls := waker.Calls()
	wakeCount := 0
	pingParent := 0
	pingSolo := 0
	for _, c := range calls {
		joined := c.Format()
		if strings.Contains(joined, "parent-wake") && strings.Contains(joined, job.ID) {
			wakeCount++
		}
		if strings.Contains(joined, "parent-wake") && strings.Contains(joined, "Ping:") {
			pingParent++
		}
		if strings.Contains(joined, "solo-idle") && strings.Contains(joined, "Ping:") {
			pingSolo++
		}
	}
	if wakeCount != 1 {
		t.Fatalf("parent wake count = %d, want 1 (calls=%v)", wakeCount, calls)
	}
	if pingParent != 0 {
		t.Fatalf("parent with ended job ping count = %d, want 0", pingParent)
	}
	if pingSolo != 1 {
		t.Fatalf("solo idle ping count = %d, want 1", pingSolo)
	}
}
