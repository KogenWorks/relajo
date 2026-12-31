package runner_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

type sshCall struct {
	destination string
	args        []string
	stdin       []byte
}

type stubSSHRunner struct {
	mu      sync.Mutex
	calls   []sshCall
	handler func(destination string, args []string, stdin []byte) ([]byte, error)
}

func (s *stubSSHRunner) RunSSH(_ context.Context, destination string, args []string, stdin io.Reader) ([]byte, error) {
	var data []byte
	if stdin != nil {
		var err error
		data, err = io.ReadAll(stdin)
		if err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, sshCall{
		destination: destination,
		args:        append([]string(nil), args...),
		stdin:       data,
	})
	h := s.handler
	s.mu.Unlock()
	if h != nil {
		return h(destination, args, data)
	}
	return nil, nil
}

func (s *stubSSHRunner) Calls() []sshCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sshCall, len(s.calls))
	copy(out, s.calls)
	return out
}

func TestConfigParseHostsAndFindFirstByName(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := `
[hosts.zeta]
ssh = "user@zeta.local"
capabilities = ["browser", "gpu"]

[hosts.alpha]
ssh = 'user@alpha.local'
capabilities = ['browser']

[hosts.empty]
ssh = "user@empty.local"
capabilities = []
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	cfg, err := runner.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if len(cfg.Hosts) != 3 {
		t.Fatalf("len(cfg.Hosts) = %d, want 3", len(cfg.Hosts))
	}
	h, ok := runner.FindHostForCapability(cfg, "browser")
	if !ok {
		t.Fatalf("FindHostForCapability(browser) = false, want true")
	}
	if h.Name != "alpha" || h.SSH != "user@alpha.local" {
		t.Fatalf("got host %+v, want alpha / user@alpha.local", h)
	}
	h, ok = runner.FindHostForCapability(cfg, "gpu")
	if !ok || h.Name != "zeta" {
		t.Fatalf("FindHostForCapability(gpu) = (%+v, %v), want (zeta, true)", h, ok)
	}
	if _, ok := runner.FindHostForCapability(cfg, "missing"); ok {
		t.Fatalf("FindHostForCapability(missing) = true, want false")
	}
}

func TestParseJobListMessageAndJSONL(t *testing.T) {
	cases := []struct {
		name     string
		msg      string
		status   string
		hasExit  bool
		exitCode int
		result   string
	}{
		{
			name:   "queued job",
			msg:    "status=queued capability=browser namespace=default cwd=/tmp/work host=mini",
			status: "queued",
		},
		{
			name:     "finished job with quoted result",
			msg:      `status=finished capability=browser namespace=default cwd=/tmp/work exit_code=0 result="hello \"world\"\nline2"`,
			status:   "finished",
			hasExit:  true,
			exitCode: 0,
			result:   "hello \"world\"\nline2",
		},
		{
			name:     "failed job with nonzero exit",
			msg:      `status=failed capability=browser namespace=default cwd= exit_code=2 result="boom here"`,
			status:   "failed",
			hasExit:  true,
			exitCode: 2,
			result:   "boom here",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := runner.ParseJobListMessage(tc.msg)
			status, hasExit, exitCode, result := state.Status, state.HasExit, state.ExitCode, state.Result
			if status != tc.status || hasExit != tc.hasExit || exitCode != tc.exitCode || result != tc.result {
				t.Fatalf("got (%q, %v, %d, %q), want (%q, %v, %d, %q)",
					status, hasExit, exitCode, result,
					tc.status, tc.hasExit, tc.exitCode, tc.result)
			}
		})
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	_ = enc.Encode(runner.Finding{
		Path:    "job-123",
		Level:   runner.LevelNote,
		Message: `status=finished capability=browser namespace=default cwd=/work exit_code=0 result="ok"`,
	})
	_ = enc.Encode(runner.Counts{Notes: 1})
	states := runner.ParseRemoteJobListJSONL(buf.Bytes())
	if len(states) != 1 {
		t.Fatalf("len(states) = %d, want 1", len(states))
	}
	st := states["job-123"]
	if st.Status != "finished" || !st.HasExit || st.ExitCode != 0 || st.Result != "ok" {
		t.Fatalf("got state %+v, want finished exit=0 result=ok", st)
	}
}

func TestAttachmentsTarRoundTrip(t *testing.T) {
	srcDir := t.TempDir()
	imgBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff, 0xfe}
	txtBytes := []byte("notes content\n")
	imgPath := filepath.Join(srcDir, "shot.png")
	txtPath := filepath.Join(srcDir, "notes.txt")
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatalf("WriteFile(img) error = %v", err)
	}
	if err := os.WriteFile(txtPath, txtBytes, 0o644); err != nil {
		t.Fatalf("WriteFile(txt) error = %v", err)
	}

	tarData, err := runner.PackAttachmentsTar([]string{imgPath, txtPath})
	if err != nil {
		t.Fatalf("PackAttachmentsTar() error = %v", err)
	}
	dstDir := filepath.Join(t.TempDir(), "attachments", "job-abc")
	if err := runner.ExtractAttachmentsTar(dstDir, bytes.NewReader(tarData)); err != nil {
		t.Fatalf("ExtractAttachmentsTar() error = %v", err)
	}
	gotImg, err := os.ReadFile(filepath.Join(dstDir, "shot.png"))
	if err != nil {
		t.Fatalf("ReadFile(shot.png) error = %v", err)
	}
	if !bytes.Equal(gotImg, imgBytes) {
		t.Fatalf("shot.png bytes = %x, want %x", gotImg, imgBytes)
	}
	gotTxt, err := os.ReadFile(filepath.Join(dstDir, "notes.txt"))
	if err != nil {
		t.Fatalf("ReadFile(notes.txt) error = %v", err)
	}
	if !bytes.Equal(gotTxt, txtBytes) {
		t.Fatalf("notes.txt bytes = %q, want %q", gotTxt, txtBytes)
	}
}

func TestRemoteJobDispatchViaMCP(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	ssh := &stubSSHRunner{
		handler: func(_ string, _ []string, _ []byte) ([]byte, error) {
			return []byte("job-remote-1\n"), nil
		},
	}
	cfg := runner.Config{
		Path:      "config.toml",
		WarnDepth: 1,
		Tiers: map[string]runner.Tier{
			"cheap": {
				Name:       "cheap",
				Harness:    "claude",
				Model:      "claude-sonnet-4-6",
				Effort:     "low",
				Capability: "browser",
			},
			"review": {
				Name:       "review",
				Harness:    "claude",
				Model:      "claude-sonnet-4-6",
				Effort:     "low",
				Capability: "nowhere",
			},
		},
		Hosts: map[string]runner.HostConfig{
			"mini": {
				Name:         "mini",
				SSH:          "bot@mini.local",
				Capabilities: []string{"browser"},
			},
		},
	}
	mcp := &runner.MCPServer{
		Store:     store,
		Config:    cfg,
		Namespace: "default",
		ParentEnv: "sess-parent",
		SSHRunner: ssh,
	}

	out, isErr := mcp.CallSpawn(ctx, map[string]any{"task": "take screenshot", "tier": "cheap"})
	if isErr {
		t.Fatalf("CallSpawn(cheap) returned error: %s", out)
	}
	if out != "job-remote-1" {
		t.Fatalf("CallSpawn(cheap) = %q, want job-remote-1", out)
	}
	calls := ssh.Calls()
	if len(calls) != 1 {
		t.Fatalf("ssh call count = %d, want 1", len(calls))
	}
	if calls[0].destination != "bot@mini.local" {
		t.Fatalf("ssh destination = %q, want bot@mini.local", calls[0].destination)
	}
	job, err := store.GetJob(ctx, "job-remote-1")
	if err != nil {
		t.Fatalf("GetJob(job-remote-1) error = %v", err)
	}
	if job.Host != "mini" || job.ParentSessionID != "sess-parent" {
		t.Fatalf("got job %+v, want host=mini parent=sess-parent", job)
	}
	claimed, err := store.ClaimNextJob(ctx, time.Minute)
	if err != nil {
		t.Fatalf("ClaimNextJob() error = %v", err)
	}
	if claimed != nil {
		t.Fatalf("ClaimNextJob() claimed remote job %+v, want nil", claimed)
	}

	_, isErr = mcp.CallSpawn(ctx, map[string]any{"task": "nope", "tier": "review"})
	if !isErr {
		t.Fatalf("CallSpawn(review) with unknown capability succeeded, want error")
	}
}

func TestRemoteJobPollThrottlingAndWakeOnce(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	now := time.Unix(1700000000, 0)
	store.Now = func() time.Time { return now }

	if err := store.UpsertSession(ctx, runner.Session{
		ID:          "sess-parent",
		Harness:     "claude",
		LastEntryAt: now.Unix(),
		StartedAt:   now.Unix(),
	}); err != nil {
		t.Fatalf("UpsertSession() error = %v", err)
	}
	if _, err := store.AddJob(ctx, runner.AddJobParams{
		ID:              "job-rem-wake",
		Namespace:       "default",
		Capability:      "browser",
		Command:         []string{"echo", "ok"},
		Host:            "mini",
		ParentSessionID: "sess-parent",
	}); err != nil {
		t.Fatalf("AddJob() error = %v", err)
	}

	mu := &sync.Mutex{}
	remoteStatus := `status=running capability=browser namespace=default cwd=/work`
	ssh := &stubSSHRunner{
		handler: func(_ string, _ []string, _ []byte) ([]byte, error) {
			mu.Lock()
			msg := remoteStatus
			mu.Unlock()
			line, _ := json.Marshal(runner.Finding{Path: "job-rem-wake", Level: runner.LevelNote, Message: msg})
			return append(line, '\n'), nil
		},
	}
	wake := &stubWakeRunner{}
	srv := &runner.Server{
		Store: store,
		Config: runner.Config{
			Tiers: cheapClaudeTiers(),
			Hosts: map[string]runner.HostConfig{
				"mini": {Name: "mini", SSH: "bot@mini.local", Capabilities: []string{"browser"}},
			},
		},
		WakeRunner: wake,
		SSHRunner:  ssh,
	}

	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick 1 error = %v", err)
	}
	if got := len(ssh.Calls()); got != 1 {
		t.Fatalf("after tick 1 ssh calls = %d, want 1", got)
	}
	if got := len(wake.Calls()); got != 0 {
		t.Fatalf("after tick 1 wake calls = %d, want 0", got)
	}

	now = now.Add(30 * time.Second)
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick 2 error = %v", err)
	}
	if got := len(ssh.Calls()); got != 1 {
		t.Fatalf("after tick 2 (+30s) ssh calls = %d, want 1", got)
	}

	mu.Lock()
	remoteStatus = `status=finished capability=browser namespace=default cwd=/work exit_code=0 result="screenshot saved"`
	mu.Unlock()
	now = now.Add(30 * time.Second)
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick 3 error = %v", err)
	}
	if got := len(ssh.Calls()); got != 2 {
		t.Fatalf("after tick 3 (+60s) ssh calls = %d, want 2", got)
	}
	wakes := wake.Calls()
	if len(wakes) != 1 {
		t.Fatalf("after tick 3 wake calls = %d, want 1", len(wakes))
	}
	joined := strings.Join(wakes[0].Args, " ")
	if !strings.Contains(joined, "job-rem-wake") || !strings.Contains(joined, "screenshot saved") {
		t.Fatalf("wake command = %q, want job id and result", joined)
	}

	now = now.Add(60 * time.Second)
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick 4 error = %v", err)
	}
	if got := len(ssh.Calls()); got != 2 {
		t.Fatalf("after tick 4 ssh calls = %d, want 2 (no pending remote jobs)", got)
	}
	if got := len(wake.Calls()); got != 1 {
		t.Fatalf("after tick 4 wake calls = %d, want 1", got)
	}
}

func TestLocalJobAttachmentsEnv(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()
	if err := store.AddCapability(ctx, "browser", 1); err != nil {
		t.Fatalf("AddCapability() error = %v", err)
	}
	attachDir := filepath.Join(t.TempDir(), "attachments", "job-local-att")
	if err := os.MkdirAll(attachDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if _, err := store.AddJob(ctx, runner.AddJobParams{
		ID:             "job-local-att",
		Namespace:      "default",
		Capability:     "browser",
		Command:        []string{"sh", "-c", "printf '%s' \"$RELAJO_ATTACHMENTS\""},
		AttachmentsDir: attachDir,
	}); err != nil {
		t.Fatalf("AddJob() error = %v", err)
	}
	srv := &runner.Server{Store: store}
	if err := srv.Tick(ctx, nil); err != nil {
		t.Fatalf("Tick() error = %v", err)
	}
	job, err := store.GetJob(ctx, "job-local-att")
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if job.Status != runner.JobStatusFinished {
		t.Fatalf("job.Status = %q, want finished (result=%q)", job.Status, job.Result)
	}
	if job.Result != attachDir {
		t.Fatalf("RELAJO_ATTACHMENTS = %q, want %q", job.Result, attachDir)
	}
}

func TestEnsureJobColumnsMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	_, err = db.Exec(`CREATE TABLE jobs (
		id TEXT PRIMARY KEY,
		namespace TEXT NOT NULL DEFAULT 'default',
		capability TEXT NOT NULL,
		command_json TEXT NOT NULL,
		cwd TEXT NOT NULL,
		status TEXT NOT NULL,
		exit_code INTEGER,
		result TEXT NOT NULL DEFAULT '',
		idempotent INTEGER NOT NULL DEFAULT 0,
		parent_session_id TEXT NOT NULL DEFAULT '',
		session_id TEXT NOT NULL DEFAULT '',
		tier TEXT NOT NULL DEFAULT '',
		depth INTEGER NOT NULL DEFAULT 0,
		warn_depth_exceeded INTEGER NOT NULL DEFAULT 0,
		pid INTEGER,
		pgid INTEGER,
		proc_start_time TEXT NOT NULL DEFAULT '',
		lease_expires_at INTEGER,
		wake_sent INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		started_at INTEGER,
		finished_at INTEGER,
		updated_at INTEGER NOT NULL
	)`)
	if err != nil {
		_ = db.Close()
		t.Fatalf("CREATE TABLE error = %v", err)
	}
	_ = db.Close()

	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer store.Close()

	if err := store.AddCapability(context.Background(), "fast", 1); err != nil {
		t.Fatalf("AddCapability() error = %v", err)
	}
	j, err := store.AddJob(context.Background(), runner.AddJobParams{
		ID:             "job-migrated",
		Capability:     "fast",
		Command:        []string{"true"},
		Host:           "mini",
		AttachmentsDir: fmt.Sprintf("%s/attachments/job-migrated", filepath.Dir(dbPath)),
	})
	if err != nil {
		t.Fatalf("AddJob() error = %v", err)
	}
	got, err := store.GetJob(context.Background(), j.ID)
	if err != nil {
		t.Fatalf("GetJob() error = %v", err)
	}
	if got.Host != "mini" {
		t.Fatalf("got.Host = %q, want mini", got.Host)
	}
}
