package runner

import (
	"context"
	"slices"
	"sort"
	"time"
)

const (
	DefaultHostSnapshotTTL = 60 * time.Second

	hostWeightLoad   = 0.35
	hostWeightMemory = 0.35
	hostWeightRTT    = 0.15
	hostWeightQuota  = 0.15

	hostLoadScale        = 4.0
	hostWorkerScale      = 16.0
	hostRTTScaleMillis   = 1000.0
	hostUnknownMemScale  = 4.0 * 1024 * 1024 * 1024
	hostNeutralPenalty   = 0.5
	hostSnapshotProbeTTL = 5 * time.Second
)

type HostScoreInput struct {
	LoadAverage      float64
	CPUCores         int
	ActiveWorkers    int
	TotalMemoryBytes int64
	FreeMemoryBytes  int64
	RTTMillis        int64
	QuotaRemaining   float64
	HasQuota         bool
}

func ScoreHostCandidate(in HostScoreInput) float64 {
	cores := float64(max(in.CPUCores, 1))
	loadNorm := clampUnit(max(in.LoadAverage, 0) / cores / hostLoadScale)
	workerNorm := clampUnit(float64(max(in.ActiveWorkers, 0)) / hostWorkerScale)
	loadPenalty := 0.5*loadNorm + 0.5*workerNorm

	var memPenalty float64
	switch {
	case in.TotalMemoryBytes > 0:
		memPenalty = 1.0 - clampUnit(float64(max(in.FreeMemoryBytes, 0))/float64(in.TotalMemoryBytes))
	case in.FreeMemoryBytes > 0:
		memPenalty = 1.0 - clampUnit(float64(in.FreeMemoryBytes)/hostUnknownMemScale)
	default:
		memPenalty = hostNeutralPenalty
	}

	rttPenalty := clampUnit(float64(max(in.RTTMillis, 0)) / hostRTTScaleMillis)

	quotaPenalty := hostNeutralPenalty
	if in.HasQuota {
		quotaPenalty = 1.0 - clampUnit(in.QuotaRemaining)
	}

	cost := hostWeightLoad*loadPenalty +
		hostWeightMemory*memPenalty +
		hostWeightRTT*rttPenalty +
		hostWeightQuota*quotaPenalty
	return 1.0 - cost
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func FindEligibleHostsForCapability(cfg Config, capability string) []HostConfig {
	if capability == "" || len(cfg.Hosts) == 0 {
		return nil
	}
	var names []string
	for name, h := range cfg.Hosts {
		if h.SSH == "" {
			continue
		}
		if slices.Contains(h.Capabilities, capability) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	eligible := make([]HostConfig, 0, len(names))
	for _, name := range names {
		h := cfg.Hosts[name]
		h.Name = name
		eligible = append(eligible, h)
	}
	return eligible
}

func fleetHostSnapshot(name string, host FleetHost) HostSnapshot {
	return HostSnapshot{
		Host:             name,
		OS:               host.OS,
		Arch:             host.Arch,
		CPUCores:         host.CPUCores,
		TotalMemoryBytes: host.TotalMemoryBytes,
		FreeMemoryBytes:  host.FreeMemoryBytes,
		FreeDiskBytes:    host.FreeDiskBytes,
		LoadAverage:      host.LoadAverage,
		ActiveWorkers:    host.ActiveWorkers,
		RTTMillis:        host.RTTMillis,
		ProbedAt:         host.ProbedAt,
	}
}

func hostSnapshotFresh(snap HostSnapshot, now time.Time, maxAge time.Duration) bool {
	if snap.ProbedAt <= 0 {
		return false
	}
	age := now.Sub(time.Unix(snap.ProbedAt, 0))
	return age <= maxAge
}

func (s Spawner) selectRemoteHost(ctx context.Context, capability string) (HostConfig, bool, error) {
	eligible := FindEligibleHostsForCapability(s.Config, capability)
	if len(eligible) == 0 {
		return HostConfig{}, false, nil
	}
	if len(eligible) == 1 {
		return eligible[0], true, nil
	}

	now := time.Now()
	if s.Store != nil {
		now = s.Store.nowTime()
	}
	quotaRemaining, hasQuota := s.quotaHeadroom(ctx, now)

	bestHost := eligible[0]
	bestScore := -1.0
	bestReachable := false
	for _, host := range eligible {
		var snap HostSnapshot
		fresh := false
		haveCached := false
		if s.Store != nil {
			cached, err := s.Store.GetHostSnapshot(ctx, host.Name)
			if err == nil {
				snap = cached
				haveCached = true
				fresh = hostSnapshotFresh(cached, now, DefaultHostSnapshotTTL)
			}
		}
		reachable := fresh
		if !fresh {
			probed, err := s.probeAndCacheHostSnapshot(ctx, host, now)
			if err == nil {
				snap = probed
				reachable = true
			}
		}
		input := HostScoreInput{
			QuotaRemaining: quotaRemaining,
			HasQuota:       hasQuota,
		}
		if reachable || haveCached {
			input.LoadAverage = snap.LoadAverage
			input.CPUCores = snap.CPUCores
			input.ActiveWorkers = snap.ActiveWorkers
			input.TotalMemoryBytes = snap.TotalMemoryBytes
			input.FreeMemoryBytes = snap.FreeMemoryBytes
			input.RTTMillis = snap.RTTMillis
		}
		score := ScoreHostCandidate(input)
		betterReachability := reachable && !bestReachable
		sameReachability := reachable == bestReachable
		if bestScore < 0 || betterReachability || (sameReachability && score > bestScore) {
			bestScore = score
			bestHost = host
			bestReachable = reachable
		}
	}
	return bestHost, true, nil
}

func (s Spawner) probeAndCacheHostSnapshot(ctx context.Context, host HostConfig, now time.Time) (HostSnapshot, error) {
	runner := s.SSHRunner
	if runner == nil {
		runner = ExecSSHRunner{}
	}
	probeCtx, cancel := context.WithTimeout(ctx, hostSnapshotProbeTTL)
	defer cancel()
	q := FleetQuery{
		Store:     s.Store,
		Config:    s.Config,
		SSHRunner: runner,
		Namespace: s.Namespace,
	}
	probed, _, _, err := q.inspectRemote(probeCtx, host)
	if err != nil {
		return HostSnapshot{}, err
	}
	probed.ProbedAt = now.Unix()
	snap := fleetHostSnapshot(host.Name, probed)
	if s.Store != nil {
		_ = s.Store.SaveHostSnapshot(ctx, snap)
		_ = s.Store.rememberHostName(ctx, host.Name, host.SSH, probed.Name)
	}
	return snap, nil
}

func (s Spawner) quotaHeadroom(ctx context.Context, now time.Time) (float64, bool) {
	if s.Store == nil {
		return 0, false
	}
	readings, err := s.Store.ListUsageReadings(ctx)
	if err != nil || len(readings) == 0 {
		return 0, false
	}
	best := 0.0
	found := false
	for _, r := range readings {
		rem := EffectiveRemaining(r, now)
		if !found || rem > best {
			best = rem
			found = true
		}
	}
	return best, found
}
