package runner

import (
	"context"
	"path/filepath"
	"testing"
)

func TestMCPFleetProbesHostsOnlyOnRefresh(t *testing.T) {
	cases := []struct {
		name  string
		args  map[string]any
		calls int
	}{
		{name: "no arguments", args: map[string]any{}, calls: 0},
		{name: "refresh false", args: map[string]any{"refresh": false}, calls: 0},
		{name: "refresh true", args: map[string]any{"refresh": true}, calls: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			t.Cleanup(func() { _ = store.Close() })
			ssh := &countingSSHRunner{reply: `{"type":"host","name":"farbox","capabilities":[]}` + "\n"}
			server := &MCPServer{
				Store:     store,
				Config:    Config{Hosts: map[string]HostConfig{"farbox": {Name: "farbox", SSH: "bot@farbox"}}},
				SSHRunner: ssh,
			}

			text, isError, _ := server.callTool(context.Background(), toolFleet, tc.args)

			if isError {
				t.Fatalf("relajo_fleet got error %q, want success", text)
			}
			if ssh.calls != tc.calls {
				t.Fatalf("ssh calls got %d, want %d", ssh.calls, tc.calls)
			}
		})
	}
}
