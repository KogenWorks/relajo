package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

const (
	defaultCLIProbeTimeout  = 5 * time.Second
	defaultHTTPProbeTimeout = 2 * time.Second
)

type HostSnapshot struct {
	Host             string   `json:"host"`
	OS               string   `json:"os"`
	Arch             string   `json:"arch"`
	CPUCores         int      `json:"cpu_cores"`
	TotalMemoryBytes int64    `json:"total_memory_bytes"`
	FreeMemoryBytes  int64    `json:"free_memory_bytes"`
	FreeDiskBytes    int64    `json:"free_disk_bytes"`
	LoadAverage      float64  `json:"load_average"`
	ActiveWorkers    int      `json:"active_workers"`
	RTTMillis        int64    `json:"rtt_millis"`
	AgentCLIs        []string `json:"agent_clis"`
	Runtimes         []string `json:"runtimes"`
	ProbedAt         int64    `json:"probed_at"`
}

type HostResources struct {
	TotalMemoryBytes      int64
	FreeMemoryBytes       int64
	FreeDiskBytes         int64
	LocalModelMemoryBytes int64
	LoadAverage           float64
}

type DispatchRefusal struct {
	ID         string
	Host       string
	JobID      string
	Capability string
	Reason     string
	CreatedAt  int64
}

type AgentCLIProbe struct {
	Name string
	Args []string
}

type RuntimeProbe struct {
	Name        string
	Binary      string
	HealthURL   string
	CheckArgs   []string
	Heavy       bool
	Concurrency int
}

type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type ResourceReader interface {
	ReadResources(ctx context.Context, workDir string) (HostResources, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

type DefaultResourceReader struct{}

func (DefaultResourceReader) ReadResources(ctx context.Context, workDir string) (HostResources, error) {
	if workDir == "" {
		workDir = "."
	}
	return readHostResources(ctx, workDir)
}

func DefaultAgentCLIProbes() []AgentCLIProbe {
	return []AgentCLIProbe{
		{Name: HarnessClaude, Args: []string{"--version"}},
		{Name: HarnessCodex, Args: []string{"--version"}},
		{Name: HarnessAgy, Args: []string{"--version"}},
	}
}

func DefaultRuntimeProbes() []RuntimeProbe {
	return []RuntimeProbe{
		{Name: "ollama", Binary: "ollama", HealthURL: "http://127.0.0.1:11434/api/tags", Heavy: true, Concurrency: 1},
		{Name: "lmstudio", Binary: "lms", HealthURL: "http://127.0.0.1:1234/v1/models", Heavy: true, Concurrency: 1},
		{Name: "chrome", Binary: "google-chrome", CheckArgs: []string{"--version"}, Heavy: true, Concurrency: 1},
		{Name: "chromium", Binary: "chromium", CheckArgs: []string{"--version"}, Heavy: true, Concurrency: 1},
		{Name: "playwright", Binary: "playwright", CheckArgs: []string{"--version"}, Heavy: true, Concurrency: 1},
	}
}

type HostProber struct {
	Host       string
	WorkDir    string
	LookPath   func(file string) (string, error)
	Commands   CommandRunner
	HTTPClient HTTPDoer
	Resources  ResourceReader
	AgentCLIs  []AgentCLIProbe
	Runtimes   []RuntimeProbe
	Now        func() time.Time
}

func (p HostProber) resolveHost() string {
	if p.Host != "" {
		return p.Host
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "localhost"
}

func (p HostProber) resolveWorkDir() string {
	if p.WorkDir != "" {
		return p.WorkDir
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	return "."
}

func (p HostProber) lookPath(file string) (string, error) {
	if p.LookPath != nil {
		return p.LookPath(file)
	}
	return exec.LookPath(file)
}

func (p HostProber) commands() CommandRunner {
	if p.Commands != nil {
		return p.Commands
	}
	return ExecCommandRunner{}
}

func (p HostProber) httpClient() HTTPDoer {
	if p.HTTPClient != nil {
		return p.HTTPClient
	}
	return &http.Client{Timeout: defaultHTTPProbeTimeout}
}

func (p HostProber) resources() ResourceReader {
	if p.Resources != nil {
		return p.Resources
	}
	return DefaultResourceReader{}
}

func (p HostProber) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p HostProber) Probe(ctx context.Context) (HostSnapshot, error) {
	host := p.resolveHost()
	workDir := p.resolveWorkDir()
	res, _ := p.resources().ReadResources(ctx, workDir)

	cliProbes := p.AgentCLIs
	if len(cliProbes) == 0 {
		cliProbes = DefaultAgentCLIProbes()
	}
	cliSeen := map[string]bool{}
	var clis []string
	for _, probe := range cliProbes {
		if probe.Name == "" || cliSeen[probe.Name] {
			continue
		}
		path, err := p.lookPath(probe.Name)
		if err != nil {
			continue
		}
		cliCtx, cancel := context.WithTimeout(ctx, defaultCLIProbeTimeout)
		_, runErr := p.commands().Run(cliCtx, path, probe.Args...)
		cancel()
		if runErr != nil {
			continue
		}
		cliSeen[probe.Name] = true
		clis = append(clis, probe.Name)
	}
	sort.Strings(clis)

	rtProbes := p.Runtimes
	if len(rtProbes) == 0 {
		rtProbes = DefaultRuntimeProbes()
	}
	rtSeen := map[string]bool{}
	var runtimes []string
	for _, probe := range rtProbes {
		if probe.Name == "" || rtSeen[probe.Name] {
			continue
		}
		if p.runtimeReachable(ctx, probe) {
			rtSeen[probe.Name] = true
			runtimes = append(runtimes, probe.Name)
		}
	}
	sort.Strings(runtimes)

	if clis == nil {
		clis = []string{}
	}
	if runtimes == nil {
		runtimes = []string{}
	}

	return HostSnapshot{
		Host:             host,
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		CPUCores:         runtime.NumCPU(),
		TotalMemoryBytes: res.TotalMemoryBytes,
		FreeMemoryBytes:  res.FreeMemoryBytes,
		FreeDiskBytes:    res.FreeDiskBytes,
		LoadAverage:      res.LoadAverage,
		AgentCLIs:        clis,
		Runtimes:         runtimes,
		ProbedAt:         p.now().Unix(),
	}, nil
}

func (p HostProber) runtimeReachable(ctx context.Context, probe RuntimeProbe) bool {
	if probe.HealthURL != "" {
		reqCtx, cancel := context.WithTimeout(ctx, defaultHTTPProbeTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probe.HealthURL, nil)
		if err != nil {
			return false
		}
		resp, err := p.httpClient().Do(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices
	}
	if probe.Binary != "" && len(probe.CheckArgs) > 0 {
		path, err := p.lookPath(probe.Binary)
		if err != nil {
			return false
		}
		cmdCtx, cancel := context.WithTimeout(ctx, defaultCLIProbeTimeout)
		defer cancel()
		_, err = p.commands().Run(cmdCtx, path, probe.CheckArgs...)
		return err == nil
	}
	return false
}

func DesiredHostCapabilities(cfg Config, snap HostSnapshot) map[string]int {
	desired := map[string]int{}
	runtimeDefaults := map[string]int{}
	for _, rt := range DefaultRuntimeProbes() {
		limit := rt.Concurrency
		if limit < 1 {
			limit = 1
		}
		runtimeDefaults[rt.Name] = limit
	}
	for _, name := range snap.Runtimes {
		limit := runtimeDefaults[name]
		if limit < 1 {
			limit = 1
		}
		desired[name] = limit
	}
	if h, ok := cfg.Hosts[snap.Host]; ok {
		for _, name := range h.Capabilities {
			if name == "" {
				continue
			}
			if _, exists := desired[name]; !exists {
				desired[name] = 1
			}
		}
		for name, limit := range h.CapabilityLimits {
			if name == "" || limit < 1 {
				continue
			}
			desired[name] = limit
		}
	}
	return desired
}

func SaveHostProbe(ctx context.Context, store *Store, cfg Config, snap HostSnapshot) ([]Capability, error) {
	if snap.Host == "" {
		return nil, fmt.Errorf("host name is required")
	}
	if err := store.UpsertHost(ctx, snap.Host); err != nil {
		return nil, err
	}
	if err := store.SaveHostSnapshot(ctx, snap); err != nil {
		return nil, err
	}
	desired := DesiredHostCapabilities(cfg, snap)
	names := make([]string, 0, len(desired))
	for name := range desired {
		names = append(names, name)
	}
	sort.Strings(names)
	declaredLimits := cfg.Hosts[snap.Host].CapabilityLimits
	out := make([]Capability, 0, len(names))
	for _, name := range names {
		limit := desired[name]
		if _, declared := declaredLimits[name]; !declared {
			existing, err := store.GetHostCapability(ctx, snap.Host, name)
			switch {
			case err == nil:
				limit = existing.MaxConcurrent
			case !errors.Is(err, sql.ErrNoRows):
				return nil, err
			}
		}
		if err := store.AddHostCapability(ctx, snap.Host, name, limit); err != nil {
			return nil, err
		}
		out = append(out, Capability{
			Host:          snap.Host,
			Name:          name,
			MaxConcurrent: limit,
		})
	}
	return out, nil
}

type HeadroomDecision struct {
	Allowed bool
	Floor   string
	Reason  string
}

func HasHeadroomFloors(cfg Config) bool {
	return cfg.MinFreeDiskBytes > 0 || cfg.MinFreeMemoryBytes > 0 || cfg.MaxLocalModelMemoryBytes > 0
}

func IsHeavyCapability(capName string, snap *HostSnapshot) bool {
	for _, rt := range DefaultRuntimeProbes() {
		if rt.Name == capName && rt.Heavy {
			return true
		}
	}
	if snap != nil {
		for _, name := range snap.Runtimes {
			if name == capName {
				return true
			}
		}
	}
	return false
}

func CheckHostHeadroom(cfg Config, res HostResources, isHeavy bool) HeadroomDecision {
	if !isHeavy {
		return HeadroomDecision{Allowed: true}
	}
	if cfg.MinFreeDiskBytes > 0 && res.FreeDiskBytes < cfg.MinFreeDiskBytes {
		return HeadroomDecision{
			Allowed: false,
			Floor:   "free disk",
			Reason:  fmt.Sprintf("free disk %d bytes below floor %d bytes", res.FreeDiskBytes, cfg.MinFreeDiskBytes),
		}
	}
	if cfg.MinFreeMemoryBytes > 0 && res.FreeMemoryBytes < cfg.MinFreeMemoryBytes {
		return HeadroomDecision{
			Allowed: false,
			Floor:   "free memory",
			Reason:  fmt.Sprintf("free memory %d bytes below floor %d bytes", res.FreeMemoryBytes, cfg.MinFreeMemoryBytes),
		}
	}
	if cfg.MaxLocalModelMemoryBytes > 0 && res.LocalModelMemoryBytes > cfg.MaxLocalModelMemoryBytes {
		return HeadroomDecision{
			Allowed: false,
			Floor:   "local model memory",
			Reason:  fmt.Sprintf("local model memory %d bytes exceeds limit %d bytes", res.LocalModelMemoryBytes, cfg.MaxLocalModelMemoryBytes),
		}
	}
	return HeadroomDecision{Allowed: true}
}

func DefaultConfigContent() string {
	return fmt.Sprintf("warn_depth = %d\nwarm_after_minutes = %d\nmin_remaining = %.1f\n",
		DefaultWarnDepth, DefaultWarmAfterMinutes, DefaultMinRemaining)
}

func InitConfigFile(path string) (bool, error) {
	if path == "" {
		var err error
		path, err = DefaultConfigPath()
		if err != nil {
			return false, err
		}
	}
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, []byte(DefaultConfigContent()), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
