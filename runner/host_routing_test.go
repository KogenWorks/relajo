package runner

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordingProbeSSH struct {
	mu        sync.Mutex
	responses map[string][]byte
	errs      map[string]error
	calls     []string
}

func (r *recordingProbeSSH) RunSSH(_ context.Context, destination string, args []string, _ io.Reader) ([]byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, destination+":"+strings.Join(args, " "))
	resp := r.responses[destination]
	err := r.errs[destination]
	r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func (r *recordingProbeSSH) probeCalls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		if strings.Contains(c, "fleet --local") {
			out = append(out, c)
		}
	}
	return out
}

func TestScoreHostCandidate(t *testing.T) {
	gb := int64(1024 * 1024 * 1024)
	mb := int64(1024 * 1024)
	cases := []struct {
		name   string
		better HostScoreInput
		worse  HostScoreInput
	}{
		{
			name: "lower load and healthier free memory wins",
			better: HostScoreInput{
				LoadAverage:      1.0,
				CPUCores:         8,
				ActiveWorkers:    2,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  5 * gb,
				RTTMillis:        20,
				QuotaRemaining:   0.8,
				HasQuota:         true,
			},
			worse: HostScoreInput{
				LoadAverage:      8.0,
				CPUCores:         8,
				ActiveWorkers:    12,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  56 * mb,
				RTTMillis:        20,
				QuotaRemaining:   0.8,
				HasQuota:         true,
			},
		},
		{
			name: "lower RTT breaks equal load and memory",
			better: HostScoreInput{
				LoadAverage:      1.0,
				CPUCores:         8,
				ActiveWorkers:    2,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  4 * gb,
				RTTMillis:        10,
				QuotaRemaining:   0.8,
				HasQuota:         true,
			},
			worse: HostScoreInput{
				LoadAverage:      1.0,
				CPUCores:         8,
				ActiveWorkers:    2,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  4 * gb,
				RTTMillis:        500,
				QuotaRemaining:   0.8,
				HasQuota:         true,
			},
		},
		{
			name: "higher quota headroom wins when other metrics match",
			better: HostScoreInput{
				LoadAverage:      1.0,
				CPUCores:         8,
				ActiveWorkers:    2,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  4 * gb,
				RTTMillis:        20,
				QuotaRemaining:   0.9,
				HasQuota:         true,
			},
			worse: HostScoreInput{
				LoadAverage:      1.0,
				CPUCores:         8,
				ActiveWorkers:    2,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  4 * gb,
				RTTMillis:        20,
				QuotaRemaining:   0.1,
				HasQuota:         true,
			},
		},
		{
			name: "unknown memory is neutral rather than zero",
			better: HostScoreInput{
				LoadAverage:   0,
				CPUCores:      8,
				ActiveWorkers: 0,
			},
			worse: HostScoreInput{
				LoadAverage:      0,
				CPUCores:         8,
				ActiveWorkers:    0,
				TotalMemoryBytes: 8 * gb,
				FreeMemoryBytes:  0,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			betterScore := ScoreHostCandidate(tc.better)
			worseScore := ScoreHostCandidate(tc.worse)
			if betterScore <= worseScore {
				t.Fatalf("got better score %.4f <= worse score %.4f, want better > worse", betterScore, worseScore)
			}
		})
	}
}

func TestFindEligibleHostsForCapability(t *testing.T) {
	cfg := Config{
		Hosts: map[string]HostConfig{
			"zeta":  {SSH: "user@zeta", Capabilities: []string{"linux", "gpu"}},
			"alpha": {SSH: "user@alpha", Capabilities: []string{"linux"}},
			"local": {SSH: "", Capabilities: []string{"linux"}},
			"mac":   {SSH: "user@mac", Capabilities: []string{"darwin"}},
		},
	}
	got := FindEligibleHostsForCapability(cfg, "linux")
	names := make([]string, len(got))
	for i, h := range got {
		names[i] = h.Name
	}
	want := []string{"alpha", "zeta"}
	if !slices.Equal(names, want) {
		t.Fatalf("got eligible hosts %v, want %v", names, want)
	}
}

func TestHostSnapshotLoadMetricsRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	want := HostSnapshot{
		Host:             "beta",
		OS:               "linux",
		Arch:             "amd64",
		CPUCores:         8,
		TotalMemoryBytes: 8 * 1024 * 1024 * 1024,
		FreeMemoryBytes:  5 * 1024 * 1024 * 1024,
		FreeDiskBytes:    100 * 1024 * 1024 * 1024,
		LoadAverage:      1.25,
		ActiveWorkers:    2,
		RTTMillis:        18,
		AgentCLIs:        []string{"claude"},
		Runtimes:         []string{},
		ProbedAt:         1700000000,
	}
	if err := store.SaveHostSnapshot(ctx, want); err != nil {
		t.Fatalf("SaveHostSnapshot: %v", err)
	}
	got, err := store.GetHostSnapshot(ctx, "beta")
	if err != nil {
		t.Fatalf("GetHostSnapshot: %v", err)
	}
	if got.FreeMemoryBytes != want.FreeMemoryBytes ||
		got.LoadAverage != want.LoadAverage ||
		got.ActiveWorkers != want.ActiveWorkers ||
		got.RTTMillis != want.RTTMillis {
		t.Fatalf("got snapshot %+v, want %+v", got, want)
	}
}

func TestRouteSelectsHealthierHostFromFreshCacheWithoutSSHProbes(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1700000000, 0)
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	store.Now = func() time.Time { return now }
	defer store.Close()

	cfg := Config{
		Hosts: map[string]HostConfig{
			"alpha": {SSH: "u@alpha", Capabilities: []string{"repo-checkout"}},
			"beta":  {SSH: "u@beta", Capabilities: []string{"repo-checkout"}},
			"gamma": {SSH: "u@gamma", Capabilities: []string{"darwin"}},
		},
	}

	gb := int64(1024 * 1024 * 1024)
	mb := int64(1024 * 1024)
	if err := store.SaveHostSnapshot(ctx, HostSnapshot{
		Host:             "alpha",
		OS:               "linux",
		Arch:             "amd64",
		CPUCores:         8,
		TotalMemoryBytes: 8 * gb,
		FreeMemoryBytes:  56 * mb,
		LoadAverage:      9.5,
		ActiveWorkers:    12,
		RTTMillis:        40,
		ProbedAt:         now.Unix(),
	}); err != nil {
		t.Fatalf("SaveHostSnapshot alpha: %v", err)
	}
	if err := store.SaveHostSnapshot(ctx, HostSnapshot{
		Host:             "beta",
		OS:               "linux",
		Arch:             "amd64",
		CPUCores:         8,
		TotalMemoryBytes: 8 * gb,
		FreeMemoryBytes:  5 * gb,
		LoadAverage:      1.2,
		ActiveWorkers:    2,
		RTTMillis:        25,
		ProbedAt:         now.Unix(),
	}); err != nil {
		t.Fatalf("SaveHostSnapshot beta: %v", err)
	}
	if err := store.SaveHostSnapshot(ctx, HostSnapshot{
		Host:             "gamma",
		OS:               "darwin",
		Arch:             "arm64",
		CPUCores:         16,
		TotalMemoryBytes: 64 * gb,
		FreeMemoryBytes:  50 * gb,
		LoadAverage:      0.1,
		ActiveWorkers:    0,
		RTTMillis:        5,
		ProbedAt:         now.Unix(),
	}); err != nil {
		t.Fatalf("SaveHostSnapshot gamma: %v", err)
	}

	ssh := &recordingProbeSSH{}
	spawner := Spawner{Store: store, Config: cfg, SSHRunner: ssh}

	route, err := spawner.Route(ctx, "repo-checkout", "")
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if !route.Remote || route.Host.Name != "beta" {
		t.Fatalf("got route host %q (remote=%v), want %q (remote=true)", route.Host.Name, route.Remote, "beta")
	}
	if probes := ssh.probeCalls(); len(probes) != 0 {
		t.Fatalf("got SSH probes %v, want 0 probes with fresh cache", probes)
	}
}

func TestRouteProbesStaleSnapshotsAndCachesResult(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1700000000, 0)
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	store.Now = func() time.Time { return now }
	defer store.Close()

	cfg := Config{
		Hosts: map[string]HostConfig{
			"alpha": {SSH: "u@alpha", Capabilities: []string{"build"}},
			"beta":  {SSH: "u@beta", Capabilities: []string{"build"}},
		},
	}

	staleAt := now.Add(-10 * time.Minute).Unix()
	_ = store.SaveHostSnapshot(ctx, HostSnapshot{Host: "alpha", CPUCores: 8, ProbedAt: staleAt})
	_ = store.SaveHostSnapshot(ctx, HostSnapshot{Host: "beta", CPUCores: 8, ProbedAt: staleAt})

	gb := int64(1024 * 1024 * 1024)
	mb := int64(1024 * 1024)
	ssh := &recordingProbeSSH{
		responses: map[string][]byte{
			"u@alpha": []byte(fmt.Sprintf(
				`{"type":"host","name":"alpha","location":"local","reachable":true,"capabilities":[],"os":"linux","arch":"amd64","cpu_cores":8,"total_memory_bytes":%d,"free_memory_bytes":%d,"load_average":10.5,"active_workers":12}`+"\n",
				8*gb, 56*mb,
			)),
			"u@beta": []byte(fmt.Sprintf(
				`{"type":"host","name":"beta","location":"local","reachable":true,"capabilities":[],"os":"linux","arch":"amd64","cpu_cores":8,"total_memory_bytes":%d,"free_memory_bytes":%d,"load_average":0.8,"active_workers":2}`+"\n",
				8*gb, 5*gb,
			)),
		},
	}
	spawner := Spawner{Store: store, Config: cfg, SSHRunner: ssh}

	route, err := spawner.Route(ctx, "build", "")
	if err != nil {
		t.Fatalf("first Route: %v", err)
	}
	if route.Host.Name != "beta" {
		t.Fatalf("got first route host %q, want %q", route.Host.Name, "beta")
	}
	if probes := ssh.probeCalls(); len(probes) != 2 {
		t.Fatalf("got %d first-route probes (%v), want 2", len(probes), probes)
	}

	route, err = spawner.Route(ctx, "build", "")
	if err != nil {
		t.Fatalf("second Route: %v", err)
	}
	if route.Host.Name != "beta" {
		t.Fatalf("got second route host %q, want %q", route.Host.Name, "beta")
	}
	if probes := ssh.probeCalls(); len(probes) != 2 {
		t.Fatalf("got %d total probes after second route (%v), want 2", len(probes), probes)
	}
}

func TestRouteSingleEligibleHostSkipsProbe(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	cfg := Config{
		Hosts: map[string]HostConfig{
			"alpha": {SSH: "u@alpha", Capabilities: []string{"darwin"}},
			"beta":  {SSH: "u@beta", Capabilities: []string{"linux"}},
		},
	}
	ssh := &recordingProbeSSH{}
	spawner := Spawner{Store: store, Config: cfg, SSHRunner: ssh}

	route, err := spawner.Route(ctx, "darwin", "")
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if route.Host.Name != "alpha" {
		t.Fatalf("got route host %q, want %q", route.Host.Name, "alpha")
	}
	if probes := ssh.probeCalls(); len(probes) != 0 {
		t.Fatalf("got SSH probes %v, want 0", probes)
	}
}

func TestRoutePrefersReachableOverUnreachableHost(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1700000000, 0)
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	store.Now = func() time.Time { return now }
	defer store.Close()

	cfg := Config{
		Hosts: map[string]HostConfig{
			"alpha": {SSH: "u@alpha", Capabilities: []string{"build"}},
			"beta":  {SSH: "u@beta", Capabilities: []string{"build"}},
		},
	}
	ssh := &recordingProbeSSH{
		errs: map[string]error{
			"u@alpha": fmt.Errorf("connection refused"),
		},
		responses: map[string][]byte{
			"u@beta": []byte(`{"type":"host","name":"beta","location":"local","reachable":true,"capabilities":[],"cpu_cores":4,"total_memory_bytes":8589934592,"free_memory_bytes":1073741824,"load_average":3.5,"active_workers":6}` + "\n"),
		},
	}
	spawner := Spawner{Store: store, Config: cfg, SSHRunner: ssh}

	route, err := spawner.Route(ctx, "build", "")
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if route.Host.Name != "beta" {
		t.Fatalf("got route host %q, want %q", route.Host.Name, "beta")
	}
}
