package runner

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type switchableSSH struct {
	err   error
	reply string
}

func (s *switchableSSH) RunSSH(context.Context, string, []string, io.Reader) ([]byte, error) {
	return []byte(s.reply), s.err
}

func TestRemoteJobsFollowHostReachability(t *testing.T) {
	t.Parallel()
	polls := []struct {
		name string
		poll func(context.Context, *Store, Config, SSHRunner) error
	}{
		{name: "sync", poll: func(ctx context.Context, store *Store, cfg Config, ssh SSHRunner) error {
			jobs, err := store.ListJobs(ctx, "")
			if err != nil {
				return err
			}
			_, err = SyncRemoteJobs(ctx, store, cfg, ssh, jobs)
			return err
		}},
		{name: "serve", poll: func(ctx context.Context, store *Store, cfg Config, ssh SSHRunner) error {
			server := &Server{Store: store, Config: cfg, SSHRunner: ssh}
			return server.PollRemoteHosts(ctx)
		}},
		{name: "status by id", poll: func(ctx context.Context, store *Store, cfg Config, ssh SSHRunner) error {
			server := &MCPServer{Store: store, Config: cfg, SSHRunner: ssh}
			_, err := server.status(ctx, cfg, map[string]any{"id": "job-running"})
			return err
		}},
		{name: "status by ids", poll: func(ctx context.Context, store *Store, cfg Config, ssh SSHRunner) error {
			server := &MCPServer{Store: store, Config: cfg, SSHRunner: ssh}
			_, err := server.status(ctx, cfg, map[string]any{"ids": []any{"job-running"}})
			return err
		}},
	}
	for _, tc := range polls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
			if err != nil {
				t.Fatalf("got OpenStore error %v, want nil", err)
			}
			t.Cleanup(func() { _ = store.Close() })
			if _, err := store.AddJob(t.Context(), AddJobParams{
				ID: "job-running", Namespace: DefaultNamespace, Capability: "default",
				Command: []string{"true"}, Cwd: t.TempDir(), Host: "mini",
			}); err != nil {
				t.Fatalf("got AddJob error %v, want nil", err)
			}
			if err := store.UpdateRemoteJob(t.Context(), "job-running", RemoteJobState{Status: JobStatusRunning}); err != nil {
				t.Fatalf("got UpdateRemoteJob error %v, want nil", err)
			}
			cfg := Config{Hosts: map[string]HostConfig{"mini": {Name: "mini", SSH: "bot@mini.local"}}}
			job := func() Job {
				got, err := store.GetJob(t.Context(), "job-running")
				if err != nil {
					t.Fatalf("got GetJob error %v, want nil", err)
				}
				return got
			}

			if err := tc.poll(t.Context(), store, cfg, &switchableSSH{err: errors.New("connection refused")}); err != nil {
				t.Fatalf("got poll error %v, want nil", err)
			}
			if got := job(); got.Status != "unreachable" || !strings.Contains(got.PendingReason(), `host "mini" is unreachable`) {
				t.Fatalf("got status %q reason %q, want unreachable naming mini", got.Status, got.PendingReason())
			}

			recovered := &switchableSSH{reply: `{"path":"job-running","level":"note","message":"status=running"}` + "\n"}
			server := &Server{Store: store, Config: cfg, SSHRunner: recovered}
			if err := server.PollRemoteHosts(t.Context()); err != nil {
				t.Fatalf("got poll error %v, want nil", err)
			}
			if got := job(); got.Status != "running" || got.PendingReason() != "" {
				t.Fatalf("got status %q reason %q, want running without reason", got.Status, got.PendingReason())
			}
		})
	}
}

func TestWaitReturnsWhenOnlyUnreachableJobsArePending(t *testing.T) {
	t.Parallel()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("got OpenStore error %v, want nil", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.AddJob(t.Context(), AddJobParams{
		ID: "job-running", Namespace: DefaultNamespace, Capability: "default",
		Command: []string{"true"}, Cwd: t.TempDir(), Host: "mini",
	}); err != nil {
		t.Fatalf("got AddJob error %v, want nil", err)
	}
	if err := store.UpdateRemoteJob(t.Context(), "job-running", RemoteJobState{Status: JobStatusRunning}); err != nil {
		t.Fatalf("got UpdateRemoteJob error %v, want nil", err)
	}
	wait := JobWait{
		Store:     store,
		Config:    Config{Hosts: map[string]HostConfig{"mini": {Name: "mini", SSH: "bot@mini.local"}}},
		SSHRunner: &switchableSSH{err: errors.New("connection refused")},
		IDs:       []string{"job-running"},
		Timeout:   time.Hour,
	}
	summary, err := wait.Run(t.Context())
	if !errors.Is(err, ErrJobUnreachable) {
		t.Fatalf("got error %v, want %v", err, ErrJobUnreachable)
	}
	if !strings.Contains(summary, "job=job-running status=unreachable") {
		t.Fatalf("got summary %q, want job-running unreachable", summary)
	}
}
