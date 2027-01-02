package runner

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

type countingSSHRunner struct {
	calls int
	reply string
	err   error
}

func (c *countingSSHRunner) RunSSH(_ context.Context, _ string, _ []string, _ io.Reader) ([]byte, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return []byte(c.reply), nil
}

func TestFleetSnapshotCachedVsRefresh(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	cfg := Config{
		Hosts: map[string]HostConfig{
			"farbox": {
				Name:             "farbox",
				SSH:              "bot@farbox",
				Capabilities:     []string{"ollama"},
				CapabilityLimits: map[string]int{"ollama": 3},
			},
		},
	}

	ssh := &countingSSHRunner{
		reply: `{"type":"host","name":"farbox","location":"remote","reachable":true,"capabilities":[{"name":"ollama","used":1,"max":4}],"os":"linux","arch":"arm64","cpu_cores":8}` + "\n",
	}

	unprobed, err := FleetQuery{Store: store, Config: cfg, SSHRunner: ssh}.Snapshot(ctx)
	if err != nil {
		t.Fatalf("unprobed snapshot: %v", err)
	}
	if ssh.calls != 0 {
		t.Fatalf("unprobed ssh calls got %d, want 0", ssh.calls)
	}
	farbox := findFleetHost(t, unprobed, "farbox")
	if farbox.Reachable {
		t.Fatalf("unprobed farbox reachable got true, want false")
	}
	if !strings.Contains(farbox.Error, "not probed") {
		t.Fatalf("unprobed farbox error got %q, want not probed", farbox.Error)
	}

	refreshed, err := FleetQuery{Store: store, Config: cfg, SSHRunner: ssh, Refresh: true}.Snapshot(ctx)
	if err != nil {
		t.Fatalf("refreshed snapshot: %v", err)
	}
	if ssh.calls != 1 {
		t.Fatalf("refreshed ssh calls got %d, want 1", ssh.calls)
	}
	farbox = findFleetHost(t, refreshed, "farbox")
	if !farbox.Reachable {
		t.Fatalf("refreshed farbox reachable got false, want true")
	}
	if farbox.OS != "linux" || farbox.CPUCores != 8 {
		t.Fatalf("refreshed farbox got os=%q cpu=%d, want linux/8", farbox.OS, farbox.CPUCores)
	}

	ssh.calls = 0
	cached, err := FleetQuery{Store: store, Config: cfg, SSHRunner: ssh}.Snapshot(ctx)
	if err != nil {
		t.Fatalf("cached snapshot: %v", err)
	}
	if ssh.calls != 0 {
		t.Fatalf("cached ssh calls got %d, want 0", ssh.calls)
	}
	farbox = findFleetHost(t, cached, "farbox")
	if !farbox.Reachable {
		t.Fatalf("cached farbox reachable got false, want true")
	}
	if farbox.OS != "linux" || farbox.CPUCores != 8 {
		t.Fatalf("cached farbox got os=%q cpu=%d, want linux/8", farbox.OS, farbox.CPUCores)
	}
	if len(farbox.Capabilities) != 1 || farbox.Capabilities[0].Name != "ollama" || farbox.Capabilities[0].Max == nil || *farbox.Capabilities[0].Max != 4 {
		t.Fatalf("cached farbox capabilities got %+v, want ollama max=4", farbox.Capabilities)
	}
	if farbox.Capabilities[0].Used == nil || *farbox.Capabilities[0].Used != 0 {
		t.Fatalf("cached farbox capability used got %v, want 0", farbox.Capabilities[0].Used)
	}
}

func findFleetHost(t *testing.T, snap FleetSnapshot, name string) FleetHost {
	t.Helper()
	for _, host := range snap.Hosts {
		if host.Name == name {
			return host
		}
	}
	t.Fatalf("host %q not found in %+v", name, snap.Hosts)
	return FleetHost{}
}
