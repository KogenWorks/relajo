package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func openBriefTestMCP(t *testing.T) (*MCPServer, *Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.AddCapability(context.Background(), "local", 4); err != nil {
		t.Fatalf("add capability: %v", err)
	}
	cfg := Config{
		Path: filepath.Join(dir, "config.toml"),
		Tiers: map[string]Tier{
			TierCheap: {
				Harness:    HarnessClaude,
				Model:      "haiku",
				Capability: "local",
			},
		},
	}
	srv := &MCPServer{
		Store:     store,
		Config:    cfg,
		RelBinary: "/bin/true",
		HasEnvFunc: func(string) (string, bool) {
			return "", false
		},
	}
	return srv, store, dir
}

func TestSpawnBriefFileAndValidation(t *testing.T) {
	srv, store, dir := openBriefTestMCP(t)
	ctx := context.Background()

	specialBrief := "--leading-flag\nline with 'single' and \"double\" quotes\n$HOME `uname -a` ; && ||\n"
	briefPath := filepath.Join(dir, "brief.txt")
	if err := os.WriteFile(briefPath, []byte(specialBrief), 0o600); err != nil {
		t.Fatalf("write brief file: %v", err)
	}
	symlinkPath := filepath.Join(dir, "brief-link.txt")
	if err := os.Symlink(briefPath, symlinkPath); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	emptyPath := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(emptyPath, []byte("   \n\t"), 0o600); err != nil {
		t.Fatalf("write empty file: %v", err)
	}

	jobID, isErr := srv.CallSpawn(ctx, map[string]any{
		"brief_file": briefPath,
		"cwd":        dir,
		"env": map[string]any{
			"STUDIO_TOKEN": "tok-123",
			"CUSTOM_FLAG":  "enabled",
		},
		"timeout": "60m",
	})
	if isErr {
		t.Fatalf("unexpected spawn error: %s", jobID)
	}
	jobID = strings.TrimSpace(jobID)
	job, err := store.GetJob(ctx, jobID)
	if err != nil {
		t.Fatalf("get job %s: %v", jobID, err)
	}
	if got := job.Command[len(job.Command)-1]; got != specialBrief {
		t.Fatalf("got prompt %q, want %q", got, specialBrief)
	}
	if got := job.Env["STUDIO_TOKEN"]; got != "tok-123" {
		t.Fatalf("got STUDIO_TOKEN %q, want %q", got, "tok-123")
	}
	if got := job.Env["CUSTOM_FLAG"]; got != "enabled" {
		t.Fatalf("got CUSTOM_FLAG %q, want %q", got, "enabled")
	}
	if got, want := job.Timeout, 60*time.Minute; got != want {
		t.Fatalf("got timeout %s, want %s", got, want)
	}

	cases := []struct {
		name string
		args map[string]any
	}{
		{name: "missing task and brief_file", args: map[string]any{}},
		{name: "both task and brief_file", args: map[string]any{"task": "hi", "brief_file": briefPath}},
		{name: "symlink brief_file", args: map[string]any{"brief_file": symlinkPath}},
		{name: "empty brief_file", args: map[string]any{"brief_file": emptyPath}},
		{name: "missing brief_file", args: map[string]any{"brief_file": filepath.Join(dir, "nope.txt")}},
		{name: "invalid env value type", args: map[string]any{"task": "hi", "env": map[string]any{"A": 1}}},
		{name: "invalid env key", args: map[string]any{"task": "hi", "env": map[string]any{"BAD=KEY": "v"}}},
		{name: "bypass env key", args: map[string]any{"task": "hi", "env": map[string]any{"RELAJO_ALLOW_BYPASS": "1"}}},
		{name: "invalid timeout", args: map[string]any{"task": "hi", "timeout": "notaduration"}},
		{name: "zero timeout", args: map[string]any{"task": "hi", "timeout": "0s"}},
		{name: "negative timeout", args: map[string]any{"task": "hi", "timeout": "-5m"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, isErr := srv.CallSpawn(ctx, tc.args)
			if !isErr {
				t.Fatalf("got success %q, want error", msg)
			}
		})
	}
}

func TestRunJobEnvTimeoutAndOutputFiles(t *testing.T) {
	srv, store, dir := openBriefTestMCP(t)
	ctx := context.Background()
	server := &Server{
		Store:       store,
		Config:      srv.Config,
		HangTimeout: 50 * time.Millisecond,
	}

	envJob, err := store.AddJob(ctx, AddJobParams{
		Capability: "local",
		Cwd:        dir,
		Command:    []string{"/bin/sh", "-c", "printf 'token=%s flag=%s' \"$STUDIO_TOKEN\" \"$CUSTOM_FLAG\""},
		Env: map[string]string{
			"STUDIO_TOKEN": "secret-xyz",
			"CUSTOM_FLAG":  "on",
		},
	})
	if err != nil {
		t.Fatalf("add env job: %v", err)
	}

	longTimeoutJob, err := store.AddJob(ctx, AddJobParams{
		Capability: "local",
		Cwd:        dir,
		Command:    []string{"/bin/sh", "-c", "sleep 0.15; printf 'completed-after-hang-window'"},
		Timeout:    60 * time.Minute,
	})
	if err != nil {
		t.Fatalf("add long timeout job: %v", err)
	}

	shortTimeoutJob, err := store.AddJob(ctx, AddJobParams{
		Capability: "local",
		Cwd:        dir,
		Command:    []string{"/bin/sh", "-c", "sleep 5"},
		Timeout:    150 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("add short timeout job: %v", err)
	}

	loudFailJob, err := store.AddJob(ctx, AddJobParams{
		Capability: "local",
		Cwd:        dir,
		Command:    []string{"/bin/sh", "-c", "i=0; while [ $i -lt 320 ]; do printf '0123456789'; i=$((i+1)); done; printf 'boom-err' >&2; exit 7"},
	})
	if err != nil {
		t.Fatalf("add loud fail job: %v", err)
	}

	var wg sync.WaitGroup
	if err := server.Tick(ctx, &wg); err != nil {
		t.Fatalf("tick: %v", err)
	}
	wg.Wait()

	gotEnv, err := store.GetJob(ctx, envJob.ID)
	if err != nil {
		t.Fatalf("get env job: %v", err)
	}
	if gotEnv.Status != JobStatusFinished || gotEnv.Result != "token=secret-xyz flag=on" {
		t.Fatalf("got env job status=%s result=%q, want finished token=secret-xyz flag=on", gotEnv.Status, gotEnv.Result)
	}

	gotLong, err := store.GetJob(ctx, longTimeoutJob.ID)
	if err != nil {
		t.Fatalf("get long timeout job: %v", err)
	}
	if gotLong.Status != JobStatusFinished || gotLong.Result != "completed-after-hang-window" {
		t.Fatalf("got long job status=%s exit=%d result=%q, want finished", gotLong.Status, gotLong.ExitCode.Int64, gotLong.Result)
	}

	gotShort, err := store.GetJob(ctx, shortTimeoutJob.ID)
	if err != nil {
		t.Fatalf("get short timeout job: %v", err)
	}
	if gotShort.Status != JobStatusFailed || gotShort.ExitCode.Int64 != timeoutExitCode {
		t.Fatalf("got short job status=%s exit=%d, want failed exit=%d", gotShort.Status, gotShort.ExitCode.Int64, timeoutExitCode)
	}

	answerPath := JobAnswerPath(store.Path, loudFailJob.ID)
	errorPath := JobErrorPath(store.Path, loudFailJob.ID)
	answerBytes, err := os.ReadFile(answerPath)
	if err != nil {
		t.Fatalf("read answer.txt: %v", err)
	}
	if got, want := len(answerBytes), 3200; got != want {
		t.Fatalf("got answer.txt length %d, want %d", got, want)
	}
	errorBytes, err := os.ReadFile(errorPath)
	if err != nil {
		t.Fatalf("read error.txt: %v", err)
	}
	if got, want := string(errorBytes), "boom-err"; got != want {
		t.Fatalf("got error.txt %q, want %q", got, want)
	}

	statusText, isErr, known := srv.callTool(ctx, toolStatus, map[string]any{"id": loudFailJob.ID})
	if !known || isErr {
		t.Fatalf("unexpected status error: known=%v isErr=%v text=%s", known, isErr, statusText)
	}
	if got := utf8.RuneCountInString(statusText); got > MaxJobSummaryRunes {
		t.Fatalf("got status length %d runes, want <= %d", got, MaxJobSummaryRunes)
	}
	for _, want := range []string{"status=failed", "exit_code=7", "answer_path=" + answerPath, "error_path=" + errorPath} {
		if !strings.Contains(statusText, want) {
			t.Fatalf("got status %q, want substring %q", statusText, want)
		}
	}

	waitText, isErr, known := srv.callTool(ctx, toolWait, map[string]any{"id": loudFailJob.ID, "timeout": "1s"})
	if !known || isErr {
		t.Fatalf("unexpected wait error: known=%v isErr=%v text=%s", known, isErr, waitText)
	}
	if got := utf8.RuneCountInString(waitText); got > MaxJobSummaryRunes {
		t.Fatalf("got wait length %d runes, want <= %d", got, MaxJobSummaryRunes)
	}
	for _, want := range []string{"status=failed", "exit_code=7", "answer_path=" + answerPath, "error_path=" + errorPath} {
		if !strings.Contains(waitText, want) {
			t.Fatalf("got wait %q, want substring %q", waitText, want)
		}
	}
}
