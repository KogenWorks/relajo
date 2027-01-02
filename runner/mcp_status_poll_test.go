package runner

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type recordingStatusSSH struct {
	calls atomic.Int32
	reply string
}

func (r *recordingStatusSSH) RunSSH(context.Context, string, []string, io.Reader) ([]byte, error) {
	r.calls.Add(1)
	return []byte(r.reply), nil
}

func TestStatusPollsRemoteHostOnlyWhenTargeted(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		args       map[string]any
		wantCalls  int32
		wantStatus string
	}{
		{name: "no arguments", args: map[string]any{}, wantStatus: "status=queued"},
		{name: "empty ids", args: map[string]any{"ids": []any{}}, wantStatus: "status=queued"},
		{name: "only full", args: map[string]any{"full": true}, wantStatus: "status=queued"},
		{name: "id", args: map[string]any{"id": "job-remote"}, wantCalls: 1, wantStatus: "status=finished"},
		{name: "ids", args: map[string]any{"ids": []any{"job-remote"}}, wantCalls: 1, wantStatus: "status=finished"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "status.db"))
			if err != nil {
				t.Fatalf("got OpenStore error %v, want nil", err)
			}
			t.Cleanup(func() { _ = store.Close() })
			for id, host := range map[string]string{"job-remote": "mini", "job-lost": "missing-host"} {
				if _, err := store.AddJob(t.Context(), AddJobParams{
					ID:         id,
					Namespace:  DefaultNamespace,
					Capability: "default",
					Command:    []string{"true"},
					Cwd:        t.TempDir(),
					Host:       host,
				}); err != nil {
					t.Fatalf("got AddJob error %v, want nil", err)
				}
			}
			ssh := &recordingStatusSSH{reply: `{"path":"job-remote","level":"note","message":"status=finished exit_code=0"}` + "\n"}
			server := &MCPServer{
				Store:     store,
				Config:    Config{Hosts: map[string]HostConfig{"mini": {Name: "mini", SSH: "bot@mini.local"}}},
				SSHRunner: ssh,
			}

			text, isError, _ := server.callTool(t.Context(), toolStatus, tc.args)
			if isError {
				t.Fatalf("got tool error %q, want a status reply", text)
			}
			if got := ssh.calls.Load(); got != tc.wantCalls {
				t.Fatalf("got %d ssh calls, want %d", got, tc.wantCalls)
			}
			if !strings.Contains(text, "job=job-remote ") || !strings.Contains(text, tc.wantStatus) {
				t.Fatalf("got reply %q, want job-remote with %s", text, tc.wantStatus)
			}
			if strings.Contains(text, "remote_poll_error=") {
				t.Fatalf("got reply %q, want no remote_poll_error", text)
			}
		})
	}
}

func TestStatusReadsShownStartTimeOfAnotherHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		startedAt string
	}{
		{name: "string", startedAt: `"2026-03-04T05:06:07Z"`},
		{name: "integer", startedAt: `1772600767`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "status.db"))
			if err != nil {
				t.Fatalf("got OpenStore error %v, want nil", err)
			}
			t.Cleanup(func() { _ = store.Close() })
			if err := store.UpsertSession(t.Context(), Session{ID: "sess-remote", Harness: HarnessClaude, Host: "mini"}); err != nil {
				t.Fatalf("got UpsertSession error %v, want nil", err)
			}
			server := &MCPServer{
				Store:     store,
				Config:    Config{Hosts: map[string]HostConfig{"mini": {Name: "mini", SSH: "bot@mini.local"}}},
				SSHRunner: &recordingStatusSSH{reply: `{"id":"sess-remote","harness":"claude","started_at":` + tc.startedAt + `}`},
			}

			text, isError, _ := server.callTool(t.Context(), toolStatus, map[string]any{"id": "sess-remote"})
			if isError {
				t.Fatalf("got tool error %q, want a status reply", text)
			}
			if !strings.HasPrefix(text, "session=sess-remote harness=claude ") {
				t.Fatalf("got reply %q, want session=sess-remote harness=claude", text)
			}
		})
	}
}
