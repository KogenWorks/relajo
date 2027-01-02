package runner

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

type stubCommandRunner struct {
	results map[string]error
}

func (s stubCommandRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if err, ok := s.results[name]; ok {
		return nil, err
	}
	return []byte("1.0.0\n"), nil
}

type stubHTTPDoer struct {
	responses map[string]int
	errors    map[string]error
}

func (s stubHTTPDoer) Do(req *http.Request) (*http.Response, error) {
	url := req.URL.String()
	if err, ok := s.errors[url]; ok {
		return nil, err
	}
	code, ok := s.responses[url]
	if !ok {
		return nil, errors.New("connection refused")
	}
	return &http.Response{
		StatusCode: code,
		Body:       io.NopCloser(strings.NewReader("{}")),
		Header:     make(http.Header),
	}, nil
}

type stubAgyUsageRunner struct{}

func (stubAgyUsageRunner) RunAgyUsage(_ context.Context) ([]byte, error) {
	return nil, nil
}

type stubResourceReader struct {
	resources HostResources
	err       error
}

func (s stubResourceReader) ReadResources(_ context.Context, _ string) (HostResources, error) {
	return s.resources, s.err
}

func TestHostProberFiltersHealthyAndOverwritesSnapshot(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	binaries := map[string]string{
		"claude":        "/stub/claude",
		"codex":         "/stub/codex",
		"google-chrome": "/stub/google-chrome",
		"chromium":      "/stub/chromium",
		"ollama":        "/stub/ollama",
		"lms":           "/stub/lms",
	}
	lookPath := func(file string) (string, error) {
		p, ok := binaries[file]
		if !ok {
			return "", errors.New("not found")
		}
		return p, nil
	}
	cmds := stubCommandRunner{
		results: map[string]error{
			"/stub/claude":        nil,
			"/stub/codex":         errors.New("exit status 1"),
			"/stub/google-chrome": nil,
			"/stub/chromium":      errors.New("segfault"),
		},
	}
	httpClient := stubHTTPDoer{
		responses: map[string]int{
			"http://127.0.0.1:11434/api/tags": http.StatusOK,
			"http://127.0.0.1:1234/v1/models": http.StatusServiceUnavailable,
		},
	}
	t1 := time.Unix(1000, 0)
	prober := HostProber{
		Host:       "node-1",
		WorkDir:    t.TempDir(),
		LookPath:   lookPath,
		Commands:   cmds,
		HTTPClient: httpClient,
		Resources: stubResourceReader{
			resources: HostResources{
				TotalMemoryBytes: 16 << 30,
				FreeMemoryBytes:  8 << 30,
				FreeDiskBytes:    100 << 30,
			},
		},
		Now: func() time.Time { return t1 },
	}

	snap1, err := prober.Probe(ctx)
	if err != nil {
		t.Fatalf("Probe 1: %v", err)
	}
	wantCLIs := []string{"claude"}
	if !reflect.DeepEqual(snap1.AgentCLIs, wantCLIs) {
		t.Fatalf("AgentCLIs got %v, want %v", snap1.AgentCLIs, wantCLIs)
	}
	wantRuntimes := []string{"chrome", "ollama"}
	if !reflect.DeepEqual(snap1.Runtimes, wantRuntimes) {
		t.Fatalf("Runtimes got %v, want %v", snap1.Runtimes, wantRuntimes)
	}
	if _, err := SaveHostProbe(ctx, store, Config{}, snap1); err != nil {
		t.Fatalf("SaveHostProbe 1: %v", err)
	}

	httpClient.responses["http://127.0.0.1:11434/api/tags"] = http.StatusInternalServerError
	t2 := time.Unix(2000, 0)
	prober.Now = func() time.Time { return t2 }
	prober.HTTPClient = httpClient
	snap2, err := prober.Probe(ctx)
	if err != nil {
		t.Fatalf("Probe 2: %v", err)
	}
	if _, err := SaveHostProbe(ctx, store, Config{}, snap2); err != nil {
		t.Fatalf("SaveHostProbe 2: %v", err)
	}

	snaps, err := store.ListHostSnapshots(ctx)
	if err != nil {
		t.Fatalf("ListHostSnapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("snapshot count got %d, want 1", len(snaps))
	}
	if snaps[0].ProbedAt != 2000 {
		t.Fatalf("ProbedAt got %d, want 2000", snaps[0].ProbedAt)
	}
	if !reflect.DeepEqual(snaps[0].Runtimes, []string{"chrome"}) {
		t.Fatalf("updated Runtimes got %v, want [chrome]", snaps[0].Runtimes)
	}
}

func TestHostScopedCapabilitiesDoNotCollide(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := `
[hosts.alpha]
capabilities = ["gpu", "build"]

[hosts.alpha.limits]
gpu = 1
build = 2

[hosts.beta]
capabilities = ["gpu", "build"]

[hosts.beta.limits]
gpu = 4
build = 8
`
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}

	snapAlpha := HostSnapshot{Host: "alpha", OS: "linux", Arch: "amd64", CPUCores: 8, Runtimes: []string{"ollama"}}
	snapBeta := HostSnapshot{Host: "beta", OS: "darwin", Arch: "arm64", CPUCores: 16, Runtimes: []string{"ollama"}}
	if _, err := SaveHostProbe(ctx, store, cfg, snapAlpha); err != nil {
		t.Fatalf("SaveHostProbe alpha: %v", err)
	}
	if _, err := SaveHostProbe(ctx, store, cfg, snapBeta); err != nil {
		t.Fatalf("SaveHostProbe beta: %v", err)
	}

	cases := []struct {
		host string
		name string
		want int
	}{
		{"alpha", "gpu", 1},
		{"beta", "gpu", 4},
		{"alpha", "build", 2},
		{"beta", "build", 8},
		{"alpha", "ollama", 1},
		{"beta", "ollama", 1},
	}
	for _, tc := range cases {
		t.Run(tc.host+":"+tc.name, func(t *testing.T) {
			c, err := store.GetHostCapability(ctx, tc.host, tc.name)
			if err != nil {
				t.Fatalf("GetHostCapability(%s, %s): %v", tc.host, tc.name, err)
			}
			if c.MaxConcurrent != tc.want {
				t.Fatalf("got %d, want %d", c.MaxConcurrent, tc.want)
			}
		})
	}
}

func TestLegacyCapabilitiesMigrationAddsHostColumn(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	_, err = db.Exec(`CREATE TABLE capabilities (
		name TEXT PRIMARY KEY,
		max_concurrent INTEGER NOT NULL,
		created_at INTEGER NOT NULL
	)`)
	if err != nil {
		_ = db.Close()
		t.Fatalf("create legacy table: %v", err)
	}
	_, err = db.Exec(`INSERT INTO capabilities (name, max_concurrent, created_at) VALUES ('build', 3, 1234)`)
	if err != nil {
		_ = db.Close()
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore migrated: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	legacy, err := store.GetCapability(ctx, "build")
	if err != nil {
		t.Fatalf("GetCapability legacy: %v", err)
	}
	if legacy.MaxConcurrent != 3 || legacy.Host != "" {
		t.Fatalf("legacy got %+v, want host='' max=3", legacy)
	}
	if err := store.AddHostCapability(ctx, "other-host", "build", 7); err != nil {
		t.Fatalf("AddHostCapability: %v", err)
	}
	other, err := store.GetHostCapability(ctx, "other-host", "build")
	if err != nil {
		t.Fatalf("GetHostCapability other: %v", err)
	}
	if other.MaxConcurrent != 7 {
		t.Fatalf("other got %d, want 7", other.MaxConcurrent)
	}
}

func TestDispatchHeadroomChecksAndRefusalOnlyRecording(t *testing.T) {
	cases := []struct {
		name       string
		capability string
		cfg        Config
		res        HostResources
		wantRun    bool
		wantReason string
	}{
		{
			name:       "low disk defers heavy job",
			capability: "ollama",
			cfg:        Config{MinFreeDiskBytes: 500},
			res:        HostResources{FreeDiskBytes: 100, FreeMemoryBytes: 1000},
			wantRun:    false,
			wantReason: "free disk 100 bytes below floor 500 bytes",
		},
		{
			name:       "low memory defers heavy job",
			capability: "ollama",
			cfg:        Config{MinFreeMemoryBytes: 1024},
			res:        HostResources{FreeDiskBytes: 1000, FreeMemoryBytes: 256},
			wantRun:    false,
			wantReason: "free memory 256 bytes below floor 1024 bytes",
		},
		{
			name:       "high local model memory defers heavy job",
			capability: "ollama",
			cfg:        Config{MaxLocalModelMemoryBytes: 2048},
			res:        HostResources{FreeDiskBytes: 1000, FreeMemoryBytes: 4096, LocalModelMemoryBytes: 4096},
			wantRun:    false,
			wantReason: "local model memory 4096 bytes exceeds limit 2048 bytes",
		},
		{
			name:       "sufficient headroom runs heavy job",
			capability: "ollama",
			cfg:        Config{MinFreeDiskBytes: 500, MinFreeMemoryBytes: 500},
			res:        HostResources{FreeDiskBytes: 1000, FreeMemoryBytes: 1000},
			wantRun:    true,
		},
		{
			name:       "non-heavy job ignores floors",
			capability: "shell",
			cfg:        Config{MinFreeDiskBytes: 500, MinFreeMemoryBytes: 500},
			res:        HostResources{FreeDiskBytes: 10, FreeMemoryBytes: 10},
			wantRun:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
			if err != nil {
				t.Fatalf("OpenStore: %v", err)
			}
			defer store.Close()

			if err := store.AddCapability(ctx, tc.capability, 1); err != nil {
				t.Fatalf("AddCapability: %v", err)
			}
			j, err := store.AddJob(ctx, AddJobParams{
				Capability: tc.capability,
				Command:    []string{"true"},
				Cwd:        t.TempDir(),
			})
			if err != nil {
				t.Fatalf("AddJob: %v", err)
			}

			srv := &Server{
				Store:          store,
				Config:         tc.cfg,
				Host:           "test-host",
				AgyUsageRunner: stubAgyUsageRunner{},
				ResourceReader: stubResourceReader{resources: tc.res},
			}
			if err := srv.Tick(ctx, nil); err != nil {
				t.Fatalf("Tick: %v", err)
			}

			gotJob, err := store.GetJob(ctx, j.ID)
			if err != nil {
				t.Fatalf("GetJob: %v", err)
			}
			refusals, err := store.ListDispatchRefusals(ctx, "test-host")
			if err != nil {
				t.Fatalf("ListDispatchRefusals: %v", err)
			}
			if tc.wantRun {
				if gotJob.Status != JobStatusFinished {
					t.Fatalf("status got %q, want %q", gotJob.Status, JobStatusFinished)
				}
				if len(refusals) != 0 {
					t.Fatalf("refusals got %d, want 0", len(refusals))
				}
			} else {
				if gotJob.Status != JobStatusQueued {
					t.Fatalf("status got %q, want %q", gotJob.Status, JobStatusQueued)
				}
				if gotJob.WaitReason != tc.wantReason {
					t.Fatalf("wait_reason got %q, want %q", gotJob.WaitReason, tc.wantReason)
				}
				if len(refusals) != 1 {
					t.Fatalf("refusals got %d, want 1", len(refusals))
				}
				if refusals[0].JobID != j.ID || refusals[0].Reason != tc.wantReason {
					t.Fatalf("refusal got %+v, want job=%s reason=%q", refusals[0], j.ID, tc.wantReason)
				}
			}

			var tableCount int
			if err := store.DB.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name LIKE '%telemetry%'`,
			).Scan(&tableCount); err != nil {
				t.Fatalf("query tables: %v", err)
			}
			if tableCount != 0 {
				t.Fatalf("telemetry tables got %d, want 0", tableCount)
			}
		})
	}
}

func TestDefaultConfigContentHasNoOwnerSpecificCapabilities(t *testing.T) {
	content := DefaultConfigContent()
	cfg, err := parseConfigTOML(Config{Path: "default.toml"}, content)
	if err != nil {
		t.Fatalf("parseConfigTOML: %v", err)
	}
	if len(cfg.Hosts) != 0 {
		t.Fatalf("default hosts got %d, want 0", len(cfg.Hosts))
	}
	if len(cfg.Tiers) != 0 {
		t.Fatalf("default tiers got %d, want 0", len(cfg.Tiers))
	}
	if len(cfg.Accounts) != 0 {
		t.Fatalf("default accounts got %d, want 0", len(cfg.Accounts))
	}
	for _, forbidden := range []string{"[hosts.", "[tiers.", "[accounts.", "capabilities", "almir", "kogen", "optimum"} {
		if strings.Contains(strings.ToLower(content), forbidden) {
			t.Fatalf("default config contains %q: %s", forbidden, content)
		}
	}
}

func TestHostScopedCapabilityClaimRespectsHostLimit(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()

	localHost, err := os.Hostname()
	if err != nil || localHost == "" {
		localHost = "localhost"
	}
	if _, err := SaveHostProbe(ctx, store, Config{}, HostSnapshot{
		Host:     localHost,
		OS:       "darwin",
		Arch:     "arm64",
		CPUCores: 8,
		Runtimes: []string{"ollama"},
	}); err != nil {
		t.Fatalf("SaveHostProbe localHost: %v", err)
	}
	if err := store.AddHostCapability(ctx, "other-host", "ollama", 4); err != nil {
		t.Fatalf("AddHostCapability other-host: %v", err)
	}

	j1, err := store.AddJob(ctx, AddJobParams{
		Capability: "ollama",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob j1: %v", err)
	}
	j2, err := store.AddJob(ctx, AddJobParams{
		Capability: "ollama",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob j2: %v", err)
	}

	claimed1, err := store.ClaimJobForHost(ctx, j1.ID, localHost, time.Minute, "")
	if err != nil {
		t.Fatalf("ClaimJobForHost j1: %v", err)
	}
	if claimed1 == nil {
		t.Fatalf("ClaimJobForHost j1 = nil, want claimed")
	}

	claimed2, err := store.ClaimJobForHost(ctx, j2.ID, localHost, time.Minute, "")
	if err != nil {
		t.Fatalf("ClaimJobForHost j2 on localHost: %v", err)
	}
	if claimed2 != nil {
		t.Fatalf("ClaimJobForHost j2 on localHost = %v, want nil while j1 running", claimed2)
	}

	claimedOther, err := store.ClaimJobForHost(ctx, j2.ID, "other-host", time.Minute, "")
	if err != nil {
		t.Fatalf("ClaimJobForHost j2 on other-host: %v", err)
	}
	if claimedOther == nil {
		t.Fatalf("ClaimJobForHost j2 on other-host = nil, want claimed")
	}
}

func TestSaveHostProbeKeepsCustomLimitsAndAppliesDeclaredOnes(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	cfg := Config{Hosts: map[string]HostConfig{"alpha": {Capabilities: []string{"gpu"}, CapabilityLimits: map[string]int{"build": 2}}}}
	for _, name := range []string{"gpu", "build", "ollama"} {
		if err := store.AddHostCapability(ctx, "alpha", name, 7); err != nil {
			t.Fatalf("AddHostCapability(%s): %v", name, err)
		}
	}
	if _, err := SaveHostProbe(ctx, store, cfg, HostSnapshot{Host: "alpha", Runtimes: []string{"ollama"}}); err != nil {
		t.Fatalf("SaveHostProbe: %v", err)
	}
	cases := []struct {
		name string
		want int
	}{
		{"gpu", 7},
		{"build", 2},
		{"ollama", 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := store.GetHostCapability(ctx, "alpha", tc.name)
			if err != nil {
				t.Fatalf("GetHostCapability: %v", err)
			}
			if c.MaxConcurrent != tc.want {
				t.Fatalf("host alpha capability %s has limit %d after probe; expected %d", tc.name, c.MaxConcurrent, tc.want)
			}
		})
	}
}

type sequenceResourceReader struct {
	readings []HostResources
	next     int
}

func (s *sequenceResourceReader) ReadResources(_ context.Context, _ string) (HostResources, error) {
	res := s.readings[min(s.next, len(s.readings)-1)]
	s.next++
	return res, nil
}

func TestDispatchRecordsHeadroomWaitOnlyWhenViolatedFloorChanges(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	if err := store.AddCapability(ctx, "ollama", 1); err != nil {
		t.Fatalf("AddCapability: %v", err)
	}
	job, err := store.AddJob(ctx, AddJobParams{Capability: "ollama", Command: []string{"true"}, Cwd: t.TempDir()})
	if err != nil {
		t.Fatalf("AddJob: %v", err)
	}
	reader := &sequenceResourceReader{}
	for free := range int64(30) {
		reader.readings = append(reader.readings, HostResources{FreeDiskBytes: 100 + free, FreeMemoryBytes: 1000})
	}
	for free := range int64(30) {
		reader.readings = append(reader.readings, HostResources{FreeDiskBytes: 1000, FreeMemoryBytes: 100 + free})
	}
	reader.readings = append(reader.readings, HostResources{FreeDiskBytes: 1000, FreeMemoryBytes: 1000})
	newServer := func() *Server {
		return &Server{
			Store:          store,
			Config:         Config{MinFreeDiskBytes: 500, MinFreeMemoryBytes: 500},
			Host:           "test-host",
			AgyUsageRunner: stubAgyUsageRunner{},
			ResourceReader: reader,
		}
	}
	srv := newServer()
	for range 60 {
		if err := srv.Tick(ctx, nil); err != nil {
			t.Fatalf("Tick: %v", err)
		}
	}
	events, err := store.ListEvents(ctx, EventFilter{Kind: EventHeadroomRefusal})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("events got %d, want 2", len(events))
	}
	refusals, err := store.ListDispatchRefusals(ctx, "test-host")
	if err != nil {
		t.Fatalf("ListDispatchRefusals: %v", err)
	}
	if len(refusals) != 2 {
		t.Fatalf("refusals got %d, want 2", len(refusals))
	}
	if err := newServer().Tick(ctx, nil); err != nil {
		t.Fatalf("Tick after restart: %v", err)
	}
	got, err := store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != JobStatusFinished {
		t.Fatalf("status got %q, want %q", got.Status, JobStatusFinished)
	}
}
