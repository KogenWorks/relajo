package runner

import (
	"context"
	"io"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type countingAliasSSH struct{ calls atomic.Int32 }

func (c *countingAliasSSH) RunSSH(context.Context, string, []string, io.Reader) ([]byte, error) {
	c.calls.Add(1)
	return []byte("[]"), nil
}

func TestSessionsToolContactsHostsOnlyOnRefresh(t *testing.T) {
	cases := []struct {
		name  string
		args  map[string]any
		calls int32
	}{
		{name: "default", args: map[string]any{}, calls: 0},
		{name: "refresh false", args: map[string]any{"refresh": false}, calls: 0},
		{name: "refresh true", args: map[string]any{"refresh": true}, calls: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			ssh := &countingAliasSSH{}
			store.AliasPeers = &AliasPeers{Hosts: map[string]HostConfig{"farbox": {SSH: "bot@farbox"}}, SSH: ssh, Warnings: io.Discard}
			server := &MCPServer{Store: store}
			if _, err := server.sessions(t.Context(), Config{}, tc.args); err != nil {
				t.Fatal(err)
			}
			if got := ssh.calls.Load(); got != tc.calls {
				t.Fatalf("got %d ssh calls, want %d", got, tc.calls)
			}
		})
	}
}
