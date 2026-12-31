package runner_test

import (
	"context"
	"errors"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestSendPeerMessageResolvesHostAliasByRemoteHostname(t *testing.T) {
	errUnreachable := errors.New("unreachable")
	cases := []struct {
		name       string
		hostnames  map[string]string
		wantRemote string
		wantErr    error
	}{
		{name: "matching alias", hostnames: map[string]string{"bot@studio": "remote-box.local\n"}, wantRemote: "studio"},
		{name: "match despite unreachable host", hostnames: map[string]string{"bot@studio": "remote-box.local"}, wantRemote: "studio"},
		{name: "no match stays local", hostnames: map[string]string{"bot@attic": "attic.local", "bot@studio": "other.local"}},
		{name: "unreachable host is reported", hostnames: map[string]string{"bot@studio": "other.local"}, wantErr: errUnreachable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openTestStore(t)
			if err := store.UpsertSession(ctx, runner.Session{ID: "peer", Harness: runner.HarnessClaude, Host: "remote-box.local"}); err != nil {
				t.Fatal(err)
			}
			ssh := &stubSSHRunner{handler: func(destination string, args []string, _ []byte) ([]byte, error) {
				hostname, reachable := tc.hostnames[destination]
				if !reachable {
					return nil, errUnreachable
				}
				if args[0] == "hostname" {
					return []byte(hostname), nil
				}
				return []byte("msg-remote\n"), nil
			}}
			cfg := runner.Config{Hosts: map[string]runner.HostConfig{
				"attic":  {SSH: "bot@attic"},
				"studio": {SSH: "bot@studio"},
			}}

			res, err := runner.SendPeerMessage(ctx, store, cfg, runner.PeerMessageOptions{
				LocalHost: "laptop.local",
				Target:    "peer",
				Body:      "hello",
				SSHRunner: ssh,
			})

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("SendPeerMessage error: got %v, want %v", err, tc.wantErr)
			}
			if res.RemoteHost != tc.wantRemote {
				t.Fatalf("remote host: got %q, want %q", res.RemoteHost, tc.wantRemote)
			}
		})
	}
}
