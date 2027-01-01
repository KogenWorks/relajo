package runner_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func TestMCPServerWaitExceedsDefaultToolTimeout(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		toolTimeout    time.Duration
		waitTimeout    string
		finishAfter    time.Duration
		wantStatus     string
		wantResult     string
		wantTimedOut   bool
		wantMinElapsed time.Duration
	}{
		{
			name:           "finishes after tool timeout returns completed result",
			toolTimeout:    100 * time.Millisecond,
			waitTimeout:    "450ms",
			finishAfter:    220 * time.Millisecond,
			wantStatus:     "status=finished",
			wantResult:     "done-after-tool-timeout",
			wantTimedOut:   false,
			wantMinElapsed: 180 * time.Millisecond,
		},
		{
			name:           "still running past wait timeout returns clean timeout status",
			toolTimeout:    100 * time.Millisecond,
			waitTimeout:    "300ms",
			finishAfter:    0,
			wantStatus:     "status=running",
			wantTimedOut:   true,
			wantMinElapsed: 260 * time.Millisecond,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, srv := newConcurrentTestMCP(t, &blockingSSHRunner{}, tc.toolTimeout)
			ctx := t.Context()
			if err := store.AddCapability(ctx, "default", 2); err != nil {
				t.Fatalf("AddCapability error = %v", err)
			}
			job, err := store.AddJob(ctx, runner.AddJobParams{
				Namespace:  runner.DefaultNamespace,
				Capability: "default",
				Command:    []string{"true"},
				Cwd:        t.TempDir(),
			})
			if err != nil {
				t.Fatalf("AddJob error = %v", err)
			}
			claimed, err := store.ClaimJob(ctx, job.ID, time.Minute, "")
			if err != nil || claimed == nil {
				t.Fatalf("ClaimJob = (%v, %v), want job", claimed, err)
			}
			if tc.finishAfter > 0 {
				go func() {
					time.Sleep(tc.finishAfter)
					_ = store.FinishJob(context.Background(), job.ID, 0, tc.wantResult)
				}()
			}

			inW, responses, done := startMCPStream(t, srv)
			start := time.Now()
			writeRPC(t, inW, 1, "relajo_wait", map[string]any{
				"id":      job.ID,
				"timeout": tc.waitTimeout,
			})
			resp := readResponse(t, responses, tc.name)
			elapsed := time.Since(start)

			if resp.ID != 1 {
				t.Fatalf("response id = %d, want 1", resp.ID)
			}
			if resp.Result.IsError {
				t.Fatalf("got isError=true content=%+v, want false", resp.Result.Content)
			}
			if len(resp.Result.Content) == 0 {
				t.Fatalf("got empty content, want wait output")
			}
			text := resp.Result.Content[0].Text
			if elapsed < tc.wantMinElapsed {
				t.Fatalf("wait returned in %s, want >= %s; text=%q", elapsed, tc.wantMinElapsed, text)
			}
			if !strings.Contains(text, tc.wantStatus) {
				t.Fatalf("got text %q, want substring %q", text, tc.wantStatus)
			}
			if tc.wantTimedOut {
				wantPrefix := "timed out after " + tc.waitTimeout
				if !strings.Contains(text, wantPrefix) {
					t.Fatalf("got text %q, want substring %q", text, wantPrefix)
				}
				if !strings.Contains(text, "still pending: "+job.ID) {
					t.Fatalf("got text %q, want still pending job id %q", text, job.ID)
				}
			} else if !strings.Contains(text, tc.wantResult) {
				t.Fatalf("got text %q, want substring %q", text, tc.wantResult)
			}

			_ = inW.Close()
			if err := <-done; err != nil {
				t.Fatalf("Serve error = %v", err)
			}
		})
	}
}

func TestMCPServerWaitValidationAndOtherToolsStillTimeout(t *testing.T) {
	t.Parallel()
	ssh := &ignoredCtxSSHRunner{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	t.Cleanup(func() { close(ssh.release) })

	store, srv := newConcurrentTestMCP(t, ssh, 120*time.Millisecond)
	remoteJob, err := store.AddJob(t.Context(), runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "slow-host",
	})
	if err != nil {
		t.Fatalf("AddJob error = %v", err)
	}

	inW, responses, done := startMCPStream(t, srv)

	writeRPC(t, inW, 1, "relajo_wait", map[string]any{})
	missingID := readResponse(t, responses, "missing id")
	if !missingID.Result.IsError || len(missingID.Result.Content) == 0 || !strings.Contains(missingID.Result.Content[0].Text, "id or ids") {
		t.Fatalf("got missing id response %+v, want error mentioning id or ids", missingID)
	}

	writeRPC(t, inW, 2, "relajo_wait", map[string]any{"id": remoteJob.ID, "timeout": "bad"})
	badTimeout := readResponse(t, responses, "bad timeout")
	if !badTimeout.Result.IsError || len(badTimeout.Result.Content) == 0 || !strings.Contains(badTimeout.Result.Content[0].Text, "invalid timeout") {
		t.Fatalf("got bad timeout response %+v, want invalid timeout error", badTimeout)
	}

	writeRPC(t, inW, 3, "relajo_wait", map[string]any{"id": remoteJob.ID, "timeout": "-1s"})
	negTimeout := readResponse(t, responses, "negative timeout")
	if !negTimeout.Result.IsError || len(negTimeout.Result.Content) == 0 || !strings.Contains(negTimeout.Result.Content[0].Text, "must not be negative") {
		t.Fatalf("got negative timeout response %+v, want non-negative timeout error", negTimeout)
	}

	writeRPC(t, inW, 4, "relajo_status", map[string]any{"id": remoteJob.ID})
	statusTimeout := readResponse(t, responses, "other tool timeout")
	if !statusTimeout.Result.IsError || len(statusTimeout.Result.Content) == 0 || !strings.Contains(statusTimeout.Result.Content[0].Text, `tool "relajo_status" timed out after 120ms`) {
		t.Fatalf("got status timeout response %+v, want tool timeout error", statusTimeout)
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}
