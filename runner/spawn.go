package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	DefaultLocalCapability = "local"
	JobEnvKey              = "RELAJO_JOB"
	executorLogSuffix      = ".executor.log"
	mcpFlag                = "--mcp"
	profileFlag            = "--profile"
	reuseFlag              = "--reuse"
)

type Spawner struct {
	Store           *Store
	Config          Config
	DBPath          string
	Namespace       string
	RelBinary       string
	ParentSessionID string
	SSHRunner       SSHRunner
}

type Route struct {
	Capability string
	Remote     bool
	Host       HostConfig
}

type SpawnRequest struct {
	Task    string
	Harness string
	Model   string
	Effort  string
	Tier    string
	Cwd     string
	Route   Route
	Alias   string
	Env     map[string]string
	Timeout time.Duration
	MCP     bool
	Profile string
	Reuse   bool

	PoolHarness    string
	PoolCapability string
}

type SpawnResult struct {
	JobID             string
	Host              string
	Depth             int
	WarnDepth         int
	WarnDepthExceeded bool
}

func (r SpawnResult) Text() string {
	if r.WarnDepthExceeded {
		return fmt.Sprintf("%s\nwarning: spawn depth %d exceeds warn_depth %d", r.JobID, r.Depth, r.WarnDepth)
	}
	return r.JobID
}

func (c Config) TierNames() []string {
	return slices.Sorted(maps.Keys(c.Tiers))
}

func (c Config) tierNamesWithDescriptions() []string {
	entries := c.TierNames()
	for i, name := range entries {
		if description := c.Tiers[name].Description; description != "" {
			entries[i] = fmt.Sprintf("%s (%s)", name, description)
		}
	}
	return entries
}

func (c Config) LookupTier(name string) (Tier, error) {
	tier, ok := c.Tiers[name]
	if !ok {
		return Tier{}, fmt.Errorf("unknown tier %q: add a [tiers.%s] table to %s (defined tiers: %s)",
			name, name, c.Path, strings.Join(c.TierNames(), ", "))
	}
	if !tier.IsPool() && !ValidHarness(tier.Harness) {
		return Tier{}, fmt.Errorf("tier %q has invalid or missing harness in %s", name, c.Path)
	}
	return tier, nil
}

func ResolveWorkDir(cwd string) (string, error) {
	absolute, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("cwd %q: %w", cwd, err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("cwd %q is not usable: %w", cwd, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("cwd %q is not a directory", cwd)
	}
	return absolute, nil
}

func (s Spawner) Route(ctx context.Context, capability, host string) (Route, error) {
	route := Route{Capability: capability}
	if route.Capability == "" {
		route.Capability = DefaultLocalCapability
	}
	localName, err := os.Hostname()
	if err != nil {
		return Route{}, err
	}
	if host != "" && host != localName {
		configured, ok := s.Config.Hosts[host]
		if !ok || configured.SSH == "" {
			return Route{}, fmt.Errorf("host %q is not configured with ssh in %s", host, s.Config.Path)
		}
		configured.Name = host
		route.Remote, route.Host = true, configured
		return route, nil
	}
	_, err = s.Store.GetLocalCapability(ctx, route.Capability)
	switch {
	case err == nil:
		return route, nil
	case !errors.Is(err, sql.ErrNoRows):
		return Route{}, err
	case route.Capability == DefaultLocalCapability:
		return route, s.Store.EnsureCapability(ctx, route.Capability)
	}
	if host == "" {
		found, ok, err := s.selectRemoteHost(ctx, route.Capability)
		if err != nil {
			return Route{}, err
		}
		if ok {
			route.Remote, route.Host = true, found
			return route, nil
		}
	}
	if ValidHarness(route.Capability) {
		return route, s.Store.EnsureCapability(ctx, route.Capability)
	}
	registered, err := s.registeredCapabilities(ctx, localName)
	if err != nil {
		return Route{}, err
	}
	return Route{}, fmt.Errorf("capability %q %w (registered capabilities: %s)",
		route.Capability, errCapabilityMissing, registered)
}

func (s Spawner) registeredCapabilities(ctx context.Context, localName string) (string, error) {
	var names []string
	for _, host := range []string{"", localName} {
		local, err := s.Store.ListHostCapabilities(ctx, host)
		if err != nil {
			return "", err
		}
		for _, capability := range local {
			names = append(names, capability.Name)
		}
	}
	for name, host := range s.Config.Hosts {
		if host.SSH == "" {
			continue
		}
		for _, capability := range host.Capabilities {
			names = append(names, fmt.Sprintf("%s (host %s)", capability, name))
		}
	}
	if len(names) == 0 {
		return "none", nil
	}
	slices.Sort(names)
	return strings.Join(slices.Compact(names), ", "), nil
}

func (s *Store) EnsureCapability(ctx context.Context, name string) error {
	_, err := s.GetLocalCapability(ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return s.AddCapability(ctx, name, runtime.NumCPU())
	}
	return err
}

func (s Spawner) relBinary() (string, error) {
	if s.RelBinary != "" {
		return s.RelBinary, nil
	}
	return os.Executable()
}

func (s Spawner) depth(ctx context.Context) (int, error) {
	if s.ParentSessionID == "" {
		return 0, nil
	}
	parent, err := s.Store.GetSession(ctx, s.ParentSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	return parent.Depth + 1, nil
}

func (s Spawner) Spawn(ctx context.Context, req SpawnRequest) (SpawnResult, error) {
	if req.Alias != "" {
		if err := ValidateAliasName(req.Alias); err != nil {
			return SpawnResult{}, err
		}
	}
	depth, err := s.depth(ctx)
	if err != nil {
		return SpawnResult{}, err
	}
	warnDepth := s.Config.WarnDepth
	if warnDepth < 0 {
		warnDepth = DefaultWarnDepth
	}
	result := SpawnResult{Depth: depth, WarnDepth: warnDepth, WarnDepthExceeded: depth > warnDepth}

	namespace := s.Namespace
	if namespace == "" {
		namespace = DefaultNamespace
	}
	relBin, err := s.relBinary()
	if err != nil {
		return SpawnResult{}, err
	}
	dbPath := s.DBPath
	if dbPath != "" {
		if dbPath, err = filepath.Abs(dbPath); err != nil {
			return SpawnResult{}, err
		}
	}

	command := []string{relBin}
	if req.Route.Remote {
		command = []string{"rel"}
	} else if dbPath != "" {
		command = append(command, "--db", dbPath)
	}
	command = append(command, "--namespace", namespace, "sessions", "start", req.Harness)
	if req.PoolHarness != "" {
		command = append(command, "--harness", req.PoolHarness)
	}
	if req.PoolCapability != "" {
		command = append(command, "--capability", req.PoolCapability)
	}
	if req.Effort != "" {
		command = append(command, "--effort", req.Effort)
	}
	if req.Model != "" {
		command = append(command, "--model", req.Model)
	}
	if req.Alias != "" {
		command = append(command, "--alias", req.Alias)
	}
	if req.Reuse {
		command = append(command, reuseFlag)
	}
	if req.Profile != "" {
		command = append(command, profileFlag, req.Profile)
	}
	if req.MCP {
		command = append(command, mcpFlag)
	}
	command = append(command, "--", req.Task)

	params := AddJobParams{
		Namespace:         namespace,
		Capability:        req.Route.Capability,
		Command:           command,
		Cwd:               req.Cwd,
		ParentSessionID:   s.ParentSessionID,
		Tier:              req.Tier,
		Depth:             depth,
		WarnDepthExceeded: result.WarnDepthExceeded,
		Env:               req.Env,
		Timeout:           req.Timeout,
	}
	if req.Route.Remote {
		remoteID, err := DispatchRemoteJob(ctx, s.SSHRunner, req.Route.Host, RemoteJobParams{
			Namespace:  namespace,
			Capability: req.Route.Capability,
			Command:    command,
			Cwd:        req.Cwd,
			Tier:       req.Tier,
			Depth:      depth,
		})
		if err != nil {
			return SpawnResult{}, err
		}
		params.ID = remoteID
		params.Host = req.Route.Host.Name
		result.Host = req.Route.Host.Name
	}

	job, err := s.Store.AddJob(ctx, params)
	if err != nil {
		return SpawnResult{}, err
	}
	result.JobID = job.ID
	if req.Route.Remote || dbPath == "" {
		return result, nil
	}
	if err := ensureExecutor(relBin, dbPath, job.ID); err != nil {
		return SpawnResult{}, fmt.Errorf("job %s is queued but no executor could be started: %w", job.ID, err)
	}
	return result, nil
}

func ensureExecutor(relBin, dbPath, jobID string) (err error) {
	running, err := ServeRunning(dbPath)
	if err != nil || running {
		return err
	}
	log, err := os.OpenFile(dbPath+executorLogSuffix, os.O_CREATE|os.O_WRONLY|os.O_APPEND, privateFileMode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	return startDetached(relBin, []string{"--db", dbPath, "job", "run", jobID}, log)
}
