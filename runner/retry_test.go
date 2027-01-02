package runner

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"testing"
)

type retrySSHStub struct{ args []string }

func (s *retrySSHStub) RunSSH(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, error) {
	s.args = args
	return []byte("job-remote-new\n"), nil
}

func TestRetryJob(t *testing.T) {
	cases := []struct {
		name    string
		host    string
		fail    bool
		wantErr error
		wantSSH []string
	}{
		{name: "failed local job", fail: true},
		{name: "failed remote job", host: "box", fail: true, wantSSH: []string{"rel", "job", "retry", "job-old"}},
		{name: "queued job is refused", wantErr: ErrJobNotFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := store.AddCapability(ctx, "local", 1); err != nil {
				t.Fatal(err)
			}
			cfg := Config{Hosts: map[string]HostConfig{"box": {SSH: "box.example"}}}
			if _, err := store.AddJob(ctx, AddJobParams{
				ID: "job-old", Capability: "local", Command: []string{"echo", "hi"}, Cwd: "/work",
				Tier: "cheap", Host: tc.host, Env: map[string]string{"KEY": "value"},
			}); err != nil {
				t.Fatal(err)
			}
			if tc.fail {
				if _, err := store.StopJob(ctx, "job-old"); err != nil {
					t.Fatal(err)
				}
			}
			ssh := &retrySSHStub{}
			got, err := RetryJob(ctx, store, cfg, ssh, "job-old")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error: got %v, want %v", err, tc.wantErr)
			}
			if !slices.Equal(ssh.args, tc.wantSSH) {
				t.Fatalf("ssh args: got %q, want %q", ssh.args, tc.wantSSH)
			}
			if tc.wantErr != nil {
				return
			}
			stored, err := store.GetJob(ctx, got.ID)
			if err != nil {
				t.Fatal(err)
			}
			if stored.ID == "job-old" || stored.Status != JobStatusQueued || stored.Host != tc.host ||
				!slices.Equal(stored.Command, []string{"echo", "hi"}) || stored.Cwd != "/work" ||
				stored.Tier != "cheap" || stored.Capability != "local" || stored.Env["KEY"] != "value" {
				t.Fatalf("retried job: got %+v, want a queued copy of job-old", stored)
			}
		})
	}
}
