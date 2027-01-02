package runner

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	FleetLocationLocal  = "local"
	FleetLocationRemote = "remote"

	fleetKindHost      = "host"
	fleetKindTier      = "tier"
	fleetKindJob       = "job"
	fleetKindSession   = "session"
	fleetKindTruncated = "truncated"

	fleetHostTimeout         = 10 * time.Second
	fleetActiveSessionWindow = 24 * time.Hour
	recentSessionsLimit      = 10
	fleetMaxRecordBytes      = 4 * 1024 * 1024
	fleetMaxOutputBytes      = DefaultOutputMaxBytes
	fleetDescriptionRunes    = 40
	fleetHostErrorRunes      = 60
	fleetUnknown             = "unknown"
	fleetMinNodeJSONBytes    = 64
)

type FleetCapability struct {
	Name string `json:"name"`
	Used *int   `json:"used"`
	Max  *int   `json:"max"`
}

type FleetHost struct {
	Name             string            `json:"name"`
	Location         string            `json:"location"`
	SSH              string            `json:"ssh,omitempty"`
	Reachable        bool              `json:"reachable"`
	Error            string            `json:"error,omitempty"`
	Capabilities     []FleetCapability `json:"capabilities"`
	OS               string            `json:"os,omitempty"`
	Arch             string            `json:"arch,omitempty"`
	CPUCores         int               `json:"cpu_cores,omitempty"`
	TotalMemoryBytes int64             `json:"total_memory_bytes,omitempty"`
	FreeMemoryBytes  int64             `json:"free_memory_bytes,omitempty"`
	FreeDiskBytes    int64             `json:"free_disk_bytes,omitempty"`
	LoadAverage      float64           `json:"load_average,omitempty"`
	ActiveWorkers    int               `json:"active_workers,omitempty"`
	RTTMillis        int64             `json:"rtt_millis,omitempty"`
	ProbedAt         int64             `json:"probed_at,omitempty"`
}

type FleetMeter struct {
	Account   string   `json:"account"`
	Window    string   `json:"window,omitempty"`
	Remaining *float64 `json:"remaining"`
	ResetAt   string   `json:"reset_at,omitempty"`
}

type FleetTier struct {
	Name            string       `json:"name"`
	Harness         string       `json:"harness"`
	Model           string       `json:"model"`
	Effort          string       `json:"effort"`
	Capability      string       `json:"capability"`
	Description     string       `json:"description,omitempty"`
	Meters          []FleetMeter `json:"meters,omitempty"`
	SelectedAccount string       `json:"selected_account,omitempty"`
	SelectionReason string       `json:"selection_reason,omitempty"`

	Candidates []FleetCandidate `json:"candidates,omitempty"`
}

type FleetCandidate struct {
	Harness         string       `json:"harness"`
	Model           string       `json:"model"`
	Effort          string       `json:"effort"`
	Capability      string       `json:"capability"`
	Meters          []FleetMeter `json:"meters,omitempty"`
	SelectedAccount string       `json:"selected_account,omitempty"`
	SelectionReason string       `json:"selection_reason,omitempty"`
}

type FleetNode struct {
	Kind       string `json:"type"`
	ID         string `json:"id"`
	Parent     string `json:"parent,omitempty"`
	Role       string `json:"role"`
	Namespace  string `json:"namespace,omitempty"`
	Host       string `json:"host"`
	Harness    string `json:"harness,omitempty"`
	Tier       string `json:"tier,omitempty"`
	Model      string `json:"model,omitempty"`
	Capability string `json:"capability,omitempty"`
	Status     string `json:"status"`
	WaitReason string `json:"wait_reason,omitempty"`
	AgeSeconds int64  `json:"age_seconds"`
	SessionID  string `json:"session_id,omitempty"`
	Alias      string `json:"alias,omitempty"`
	FinishedAt int64  `json:"finished_at,omitempty"`
}

type FleetSnapshot struct {
	Hosts          []FleetHost
	Tiers          []FleetTier
	Nodes          []FleetNode
	OmittedNodes   int
	DetailsOmitted bool
}

type FleetQuery struct {
	Store     *Store
	Config    Config
	SSHRunner SSHRunner
	Namespace string
	LocalOnly bool
	Full      bool
	Refresh   bool
}

func (q FleetQuery) Snapshot(ctx context.Context) (FleetSnapshot, error) {
	now := time.Now()
	localName, err := os.Hostname()
	if err != nil {
		return FleetSnapshot{}, err
	}
	resources := q.startResourceReading(ctx)
	jobs, err := q.Store.listFleetJobs(ctx)
	if err != nil {
		return FleetSnapshot{}, err
	}
	hosts, remoteNodes, err := q.hosts(ctx, localName, jobs, resources)
	if err != nil {
		return FleetSnapshot{}, err
	}
	snapshot := FleetSnapshot{Hosts: hosts}

	jobNodes := map[string]FleetNode{}
	for _, job := range jobs {
		if q.Namespace != "" && job.Namespace != q.Namespace || q.LocalOnly && job.Host != "" {
			continue
		}
		node := jobNode(job, localName, now)
		if q.Refresh && node.Status == JobStatusRunning && probeFailed(hosts, job.Host) {
			node.Status = JobStatusUnreachable
		}
		jobNodes[node.ID] = node
	}

	remoteSessions := map[string]FleetNode{}
	for _, node := range remoteNodes {
		if node.Kind == fleetKindJob {
			jobNodes[node.ID] = mergeRemoteJob(jobNodes[node.ID], node)
		} else {
			remoteSessions[node.ID] = node
		}
	}
	if !q.LocalOnly {
		if q.Refresh {
			if err := q.Store.RefreshAliases(ctx); err != nil {
				return FleetSnapshot{}, err
			}
		}
		snapshot.Tiers, err = q.tiers(ctx, now)
		if err != nil {
			return FleetSnapshot{}, err
		}
	}

	all := slices.SortedFunc(maps.Values(jobNodes), newestFirst)
	selected := all
	if !q.Full {
		selected = activeAndRecentNodes(all)
	}
	if err := q.describeJobNodes(ctx, selected); err != nil {
		return FleetSnapshot{}, err
	}
	sessions, err := q.sessionNodes(ctx, localName, selected, remoteSessions, now)
	if err != nil {
		return FleetSnapshot{}, err
	}
	snapshot.Nodes = linkFleetNodes(selected, sessions)
	aliases, err := q.Store.ListAliases(ctx)
	if err != nil {
		return FleetSnapshot{}, err
	}
	for i, node := range snapshot.Nodes {
		sessionID := node.ID
		if node.Kind == fleetKindJob {
			sessionID = node.SessionID
		}
		snapshot.Nodes[i].Alias = mergeFleetAliases(aliases, sessionID, node.Alias)
	}
	if !q.Full {
		snapshot.OmittedNodes = len(all) - len(selected)
		omitDefaultNamespaces(snapshot.Nodes)
		boundFleetNodes(&snapshot, fleetMaxOutputBytes)
	}
	return snapshot, nil
}

func omitDefaultNamespaces(nodes []FleetNode) {
	for i := range nodes {
		if nodes[i].Namespace == DefaultNamespace {
			nodes[i].Namespace = ""
		}
	}
}

func probeFailed(hosts []FleetHost, name string) bool {
	return slices.ContainsFunc(hosts, func(h FleetHost) bool {
		return h.Location == FleetLocationRemote && h.Name == name && !h.Reachable
	})
}

func (q FleetQuery) Hosts(ctx context.Context) ([]FleetHost, error) {
	localName, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	resources := q.startResourceReading(ctx)
	jobs, err := q.Store.listFleetJobs(ctx)
	if err != nil {
		return nil, err
	}
	hosts, _, err := q.hosts(ctx, localName, jobs, resources)
	return hosts, err
}

func (q FleetQuery) hosts(ctx context.Context, localName string, jobs []Job, resources <-chan HostResources) ([]FleetHost, []FleetNode, error) {
	local, err := q.localHost(ctx, localName, jobs, resources)
	if err != nil {
		return nil, nil, err
	}
	hosts := []FleetHost{local}
	if q.LocalOnly {
		return hosts, nil, nil
	}
	if !q.Refresh {
		return append(hosts, q.cachedRemoteHosts(ctx, localName, jobs)...), nil, nil
	}
	var nodes []FleetNode
	for _, remote := range q.remoteHosts(ctx, localName) {
		hosts = append(hosts, remote.host)
		for _, node := range remote.nodes {
			node.Host = remote.host.Name
			nodes = append(nodes, node)
		}
	}
	return hosts, nodes, nil
}

func (q FleetQuery) localHost(ctx context.Context, localName string, jobs []Job, resources <-chan HostResources) (FleetHost, error) {
	limits := map[string]int{}
	for _, scope := range []string{"", localName} {
		capabilities, err := q.Store.ListHostCapabilities(ctx, scope)
		if err != nil {
			return FleetHost{}, err
		}
		for _, capability := range capabilities {
			limits[capability.Name] = capability.MaxConcurrent
		}
	}
	running := map[string]int{}
	activeWorkers := 0
	for _, job := range jobs {
		if job.Host == "" && job.Status == JobStatusRunning {
			running[job.Capability]++
			activeWorkers++
		}
	}
	res := <-resources
	host := FleetHost{
		Name:             localName,
		Location:         FleetLocationLocal,
		Reachable:        true,
		Capabilities:     []FleetCapability{},
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		CPUCores:         runtime.NumCPU(),
		TotalMemoryBytes: res.TotalMemoryBytes,
		FreeMemoryBytes:  res.FreeMemoryBytes,
		FreeDiskBytes:    res.FreeDiskBytes,
		LoadAverage:      res.LoadAverage,
		ActiveWorkers:    activeWorkers,
		ProbedAt:         q.Store.nowUnix(),
	}
	for _, name := range slices.Sorted(maps.Keys(limits)) {
		used, limit := running[name], limits[name]
		host.Capabilities = append(host.Capabilities, FleetCapability{Name: name, Used: &used, Max: &limit})
	}
	return host, nil
}

type remoteFleet struct {
	host  FleetHost
	nodes []FleetNode
}

func (q FleetQuery) remoteHosts(ctx context.Context, localName string) []remoteFleet {
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(q.Config.Hosts)), func(name string) bool { return name == localName })
	out := make([]remoteFleet, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			config := q.Config.Hosts[name]
			host := FleetHost{Name: name, Location: FleetLocationRemote, SSH: config.SSH}
			probed, capabilities, nodes, err := q.inspectRemote(ctx, config)
			if err != nil {
				host.Error = singleLinePreview(err.Error(), fleetMaxRecordBytes)
				host.Capabilities = configuredCapabilities(config)
			} else {
				host.Reachable = true
				host.Capabilities = capabilities
				host.OS = probed.OS
				host.Arch = probed.Arch
				host.CPUCores = probed.CPUCores
				host.TotalMemoryBytes = probed.TotalMemoryBytes
				host.FreeMemoryBytes = probed.FreeMemoryBytes
				host.FreeDiskBytes = probed.FreeDiskBytes
				host.LoadAverage = probed.LoadAverage
				host.ActiveWorkers = probed.ActiveWorkers
				host.RTTMillis = probed.RTTMillis
				host.ProbedAt = q.Store.nowUnix()
				_ = q.Store.SaveHostSnapshot(ctx, fleetHostSnapshot(name, host))
				_ = q.Store.rememberHostName(ctx, name, config.SSH, probed.Name)
				for _, capability := range capabilities {
					if capability.Max != nil {
						_ = q.Store.AddHostCapability(ctx, name, capability.Name, *capability.Max)
					}
				}
			}
			out[i] = remoteFleet{host: host, nodes: nodes}
		})
	}
	wg.Wait()
	return out
}

func (q FleetQuery) cachedRemoteHosts(ctx context.Context, localName string, jobs []Job) []FleetHost {
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(q.Config.Hosts)), func(name string) bool { return name == localName })
	out := make([]FleetHost, 0, len(names))
	for _, name := range names {
		config := q.Config.Hosts[name]
		host := FleetHost{Name: name, Location: FleetLocationRemote, SSH: config.SSH}
		snap, err := q.Store.GetHostSnapshot(ctx, name)
		if err == nil {
			host.Reachable = true
			host.OS = snap.OS
			host.Arch = snap.Arch
			host.CPUCores = snap.CPUCores
			host.TotalMemoryBytes = snap.TotalMemoryBytes
			host.FreeMemoryBytes = snap.FreeMemoryBytes
			host.FreeDiskBytes = snap.FreeDiskBytes
			host.LoadAverage = snap.LoadAverage
			host.ActiveWorkers = snap.ActiveWorkers
			host.RTTMillis = snap.RTTMillis
			host.ProbedAt = snap.ProbedAt
		} else if errors.Is(err, sql.ErrNoRows) {
			host.Error = "not probed (pass --refresh to probe)"
		} else {
			host.Error = singleLinePreview(err.Error(), fleetMaxRecordBytes)
		}
		host.Capabilities = q.cachedHostCapabilities(ctx, name, config, jobs, host.Reachable)
		out = append(out, host)
	}
	return out
}

func (q FleetQuery) cachedHostCapabilities(ctx context.Context, name string, config HostConfig, jobs []Job, hasSnapshot bool) []FleetCapability {
	running := map[string]int{}
	for _, job := range jobs {
		if job.Host == name && job.Status == JobStatusRunning {
			running[job.Capability]++
		}
	}
	caps := map[string]FleetCapability{}
	for _, capability := range configuredCapabilities(config) {
		caps[capability.Name] = capability
	}
	if stored, err := q.Store.ListHostCapabilities(ctx, name); err == nil {
		for _, capability := range stored {
			limit := capability.MaxConcurrent
			caps[capability.Name] = FleetCapability{Name: capability.Name, Max: &limit}
		}
	}
	out := make([]FleetCapability, 0, len(caps))
	for _, capName := range slices.Sorted(maps.Keys(caps)) {
		capability := caps[capName]
		if hasSnapshot {
			used := running[capName]
			capability.Used = &used
		}
		out = append(out, capability)
	}
	return out
}

func configuredCapabilities(config HostConfig) []FleetCapability {
	names := slices.Concat(config.Capabilities, slices.Collect(maps.Keys(config.CapabilityLimits)))
	slices.Sort(names)
	out := []FleetCapability{}
	for _, name := range slices.Compact(names) {
		capability := FleetCapability{Name: name}
		if limit, ok := config.CapabilityLimits[name]; ok {
			capability.Max = &limit
		}
		out = append(out, capability)
	}
	return out
}

func (q FleetQuery) inspectRemote(ctx context.Context, host HostConfig) (FleetHost, []FleetCapability, []FleetNode, error) {
	if host.SSH == "" {
		return FleetHost{}, nil, nil, errors.New("no ssh destination configured")
	}
	runner := q.SSHRunner
	if runner == nil {
		runner = ExecSSHRunner{}
	}
	args := []string{"rel", "--jsonl"}
	if q.Namespace != "" {
		args = append(args, "--namespace", q.Namespace)
	}
	ctx, cancel := context.WithTimeout(ctx, fleetHostTimeout)
	defer cancel()
	start := time.Now()
	fleetArgs := []string{"fleet", "--local"}
	if q.Full {
		fleetArgs = append(fleetArgs, "--full")
	}
	out, err := runner.RunSSH(ctx, host.SSH, append(args, fleetArgs...), nil)
	rttMillis := time.Since(start).Milliseconds()
	if ctx.Err() != nil {
		return FleetHost{}, nil, nil, fmt.Errorf("no answer within %s: %w", fleetHostTimeout, ctx.Err())
	}
	if err != nil {
		return FleetHost{}, nil, nil, err
	}
	probed, capabilities, nodes, err := parseFleetJSONL(out)
	if err != nil {
		return FleetHost{}, nil, nil, err
	}
	probed.RTTMillis = rttMillis
	return probed, capabilities, nodes, nil
}

func parseFleetJSONL(data []byte) (FleetHost, []FleetCapability, []FleetNode, error) {
	var probed FleetHost
	var capabilities []FleetCapability
	var nodes []FleetNode
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), fleetMaxRecordBytes)
	for scanner.Scan() {
		var record struct {
			Kind string `json:"type"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			return FleetHost{}, nil, nil, fmt.Errorf("parse remote fleet record: %w", err)
		}
		switch record.Kind {
		case fleetKindHost:
			var host FleetHost
			if err := json.Unmarshal(scanner.Bytes(), &host); err != nil {
				return FleetHost{}, nil, nil, fmt.Errorf("parse remote fleet host: %w", err)
			}
			probed = host
			capabilities = host.Capabilities
		case fleetKindJob, fleetKindSession:
			var node FleetNode
			if err := json.Unmarshal(scanner.Bytes(), &node); err != nil {
				return FleetHost{}, nil, nil, fmt.Errorf("parse remote fleet %s: %w", record.Kind, err)
			}
			nodes = append(nodes, node)
		}
	}
	if err := scanner.Err(); err != nil {
		return FleetHost{}, nil, nil, err
	}
	if capabilities == nil {
		return FleetHost{}, nil, nil, errors.New("remote fleet output has no host record")
	}
	return probed, capabilities, nodes, nil
}

func mergeRemoteJob(recorded, remote FleetNode) FleetNode {
	remote.Parent = cmp.Or(remote.Parent, recorded.Parent)
	remote.Tier = cmp.Or(remote.Tier, recorded.Tier)
	remote.Model = cmp.Or(remote.Model, recorded.Model)
	remote.Harness = cmp.Or(remote.Harness, recorded.Harness)
	remote.SessionID = cmp.Or(remote.SessionID, recorded.SessionID)
	return remote
}

func jobNode(job Job, localName string, now time.Time) FleetNode {
	return FleetNode{
		Kind:       fleetKindJob,
		ID:         job.ID,
		Parent:     job.ParentSessionID,
		Role:       RoleWorker,
		Namespace:  job.Namespace,
		Host:       cmp.Or(job.Host, localName),
		Tier:       job.Tier,
		Capability: job.Capability,
		Status:     job.Status,
		WaitReason: job.PendingReason(),
		AgeSeconds: ageSeconds(job.CreatedAt, now),
		FinishedAt: job.FinishedAt.Int64,
	}
}

func (q FleetQuery) describeJobNodes(ctx context.Context, nodes []FleetNode) error {
	ids := make([]string, len(nodes))
	for i, node := range nodes {
		ids[i] = node.ID
	}
	details, err := q.Store.fleetJobDetails(ctx, ids)
	if err != nil {
		return err
	}
	for i, node := range nodes {
		job, recorded := details[node.ID]
		if !recorded {
			continue
		}
		harness, model := JobHarnessAndModel(job, q.Config)
		nodes[i].Harness = cmp.Or(node.Harness, harness)
		nodes[i].Model = cmp.Or(node.Model, model)
		nodes[i].SessionID = cmp.Or(node.SessionID, job.SessionID)
	}
	return nil
}

func ageSeconds(since int64, now time.Time) int64 {
	return max(0, now.Unix()-since)
}

func newestFirst(a, b FleetNode) int {
	return cmp.Or(cmp.Compare(a.AgeSeconds, b.AgeSeconds), cmp.Compare(a.ID, b.ID))
}

func nodeEnded(node FleetNode) bool {
	return node.Status == JobStatusFinished || node.Status == JobStatusFailed
}

func sessionActivity(sess Session) int64 {
	return cmp.Or(max(sess.LastActivityAt, sess.LastEntryAt, sess.LastTurnStopAt, sess.LastToolAt, sess.StartedAt), sess.CreatedAt)
}

func recentlyActive(sess Session, now time.Time) bool {
	return now.Sub(time.Unix(sessionActivity(sess), 0)) < fleetActiveSessionWindow
}

func activeAndRecentNodes(jobs []FleetNode) []FleetNode {
	var active, ended []FleetNode
	for _, job := range jobs {
		if nodeEnded(job) {
			ended = append(ended, job)
		} else {
			active = append(active, job)
		}
	}
	slices.SortStableFunc(ended, func(a, b FleetNode) int { return cmp.Compare(b.FinishedAt, a.FinishedAt) })
	return append(active, ended[:min(len(ended), recentJobsLimit)]...)
}

func (q FleetQuery) sessionNodes(ctx context.Context, localName string, jobs []FleetNode, remote map[string]FleetNode, now time.Time) ([]FleetNode, error) {
	jobBySession, jobByID := map[string]FleetNode{}, map[string]FleetNode{}
	var wanted []string
	for _, job := range jobs {
		jobByID[job.ID] = job
		if job.SessionID != "" {
			jobBySession[job.SessionID] = job
			wanted = append(wanted, job.SessionID)
		}
		wanted = append(wanted, job.Parent)
	}
	for _, node := range remote {
		wanted = append(wanted, node.Parent)
	}
	aliasNames, err := q.Store.AliasNames(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := q.candidateSessions(ctx, slices.Collect(maps.Keys(jobByID)), slices.AppendSeq(slices.Clone(wanted), maps.Keys(aliasNames)), now)
	if err != nil {
		return nil, err
	}
	if q.LocalOnly {
		stored = slices.DeleteFunc(stored, func(s Session) bool { return s.Host != "" && s.Host != localName })
	}
	slices.SortStableFunc(stored, func(a, b Session) int { return cmp.Compare(sessionActivity(b), sessionActivity(a)) })
	byID := map[string]Session{}
	for _, sess := range stored {
		byID[sess.ID] = sess
	}
	recent := 0
	for _, sess := range stored {
		if q.Full {
			wanted = append(wanted, sess.ID)
			continue
		}
		fresh := recentlyActive(sess, now)
		running := fresh && !sess.ExitedAt.Valid && sess.State != StateEnded && sess.State != StateGaveUp
		_, linked := jobByID[sess.JobID]
		switch {
		case running || linked || len(aliasNames[sess.ID]) > 0:
			wanted = append(wanted, sess.ID)
		case fresh && recent < recentSessionsLimit:
			recent++
			wanted = append(wanted, sess.ID)
		}
	}

	nodes := maps.Clone(remote)
	for len(wanted) > 0 {
		id := wanted[0]
		wanted = wanted[1:]
		sess, known := byID[id]
		if _, done := nodes[id]; done || !known {
			continue
		}
		job, linked := jobByID[sess.JobID]
		if !linked {
			job, linked = jobBySession[id]
		}
		node := FleetNode{
			Kind:       fleetKindSession,
			ID:         sess.ID,
			Parent:     sess.ParentSessionID,
			Namespace:  sess.Namespace,
			Host:       cmp.Or(sess.Host, localName),
			Harness:    sess.Harness,
			Model:      sess.Model,
			AgeSeconds: ageSeconds(cmp.Or(sess.StartedAt, min(sess.CreatedAt, sessionActivity(sess))), now),
		}
		if recentlyActive(sess, now) || linked && !nodeEnded(job) {
			node.Status = cmp.Or(ViewSession(ctx, q.Store, sess, now).State, fleetUnknown)
		} else {
			node.Status = cmp.Or(inactiveState(sess), fleetUnknown)
		}
		if sess.Kind == KindWorker || sess.JobID != "" {
			node.Role = RoleWorker
		}
		if linked {
			node.Role = RoleWorker
			node.Parent = job.ID
			node.Tier = job.Tier
			node.Capability = job.Capability
			node.Model = cmp.Or(node.Model, job.Model)
		}
		nodes[id] = node
		wanted = append(wanted, sess.ParentSessionID)
	}
	return slices.Collect(maps.Values(nodes)), nil
}

func (q FleetQuery) candidateSessions(ctx context.Context, jobIDs, sessionIDs []string, now time.Time) ([]Session, error) {
	if q.Full {
		return q.Store.ListSessions(ctx, q.Namespace)
	}
	sessions, err := q.Store.ListFleetSessions(ctx, now.Add(-fleetActiveSessionWindow), jobIDs, sessionIDs)
	if q.Namespace != "" {
		sessions = slices.DeleteFunc(sessions, func(s Session) bool { return s.Namespace != q.Namespace })
	}
	return sessions, err
}

func linkFleetNodes(jobs, sessions []FleetNode) []FleetNode {
	nodes := slices.Concat(sessions, jobs)
	slices.SortFunc(nodes, newestFirst)
	jobBySession := map[string]string{}
	for _, job := range jobs {
		if job.SessionID != "" {
			jobBySession[job.SessionID] = job.ID
		}
	}
	parents := map[string]bool{}
	for i, node := range nodes {
		if job, ok := jobBySession[node.ID]; ok && node.Kind == fleetKindSession {
			nodes[i].Parent, nodes[i].Role = job, RoleWorker
		}
		parents[nodes[i].Parent] = true
	}
	for i, node := range nodes {
		if node.Role == RoleWorker || node.Role == RoleOrchestrator {
			continue
		}
		if parents[node.ID] {
			nodes[i].Role = RoleOrchestrator
		} else {
			nodes[i].Role = KindInteractive
		}
	}
	return nodes
}

func (q FleetQuery) tiers(ctx context.Context, now time.Time) ([]FleetTier, error) {
	readings, err := q.Store.ListUsageReadings(ctx)
	if err != nil {
		return nil, err
	}
	var tiers []FleetTier
	for _, name := range q.Config.TierNames() {
		tier := q.Config.Tiers[name]
		entry := FleetTier{Name: name, Description: tier.Description, Meters: []FleetMeter{}}
		if tier.IsPool() {
			for _, option := range tier.Candidates {
				candidate := FleetCandidate{Harness: option.Harness, Model: option.Model, Effort: option.Effort, Capability: option.Capability}
				candidate.Meters, candidate.SelectedAccount, candidate.SelectionReason = q.quota(option.Harness, option.Model, readings, now)
				entry.Candidates = append(entry.Candidates, candidate)
			}
		} else {
			entry.Harness, entry.Model, entry.Effort, entry.Capability = tier.Harness, tier.Model, cmp.Or(tier.Effort, DefaultEffort), tier.Capability
			entry.Meters, entry.SelectedAccount, entry.SelectionReason = q.quota(tier.Harness, tier.Model, readings, now)
		}
		tiers = append(tiers, entry)
	}
	return tiers, nil
}

func (q FleetQuery) quota(harness, model string, readings []UsageReading, now time.Time) (meters []FleetMeter, selected, reason string) {
	meters = []FleetMeter{}
	group := ""
	if harness == HarnessAgy {
		group = AgyModelGroup(model)
	}
	for _, account := range OrderedAccounts(q.Config, harness) {
		known := false
		for _, reading := range readings {
			if reading.Account != account.Name || reading.Harness != "" && reading.Harness != harness ||
				group != "" && !strings.HasPrefix(reading.WindowName, group+":") {
				continue
			}
			known = true
			remaining := EffectiveRemaining(reading, now)
			meter := FleetMeter{Account: account.Name, Window: reading.WindowName, Remaining: &remaining}
			if reading.ResetAt > 0 {
				meter.ResetAt = time.Unix(reading.ResetAt, 0).UTC().Format(time.RFC3339)
			}
			meters = append(meters, meter)
		}
		if !known {
			meters = append(meters, FleetMeter{Account: account.Name})
		}
	}
	if decision := SelectAccount(q.Config, harness, model, readings, now); decision.Reason != "" {
		selected, reason = decision.Account.Name, decision.Reason
	}
	return meters, selected, reason
}

func (s FleetSnapshot) WriteJSONL(out io.Writer) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	for _, host := range s.Hosts {
		record := struct {
			Kind string `json:"type"`
			FleetHost
		}{fleetKindHost, host}
		if err := encoder.Encode(record); err != nil {
			return err
		}
	}
	for _, tier := range s.Tiers {
		record := struct {
			Kind string `json:"type"`
			FleetTier
		}{fleetKindTier, tier}
		if err := encoder.Encode(record); err != nil {
			return err
		}
	}
	for _, node := range s.Nodes {
		if err := encoder.Encode(node); err != nil {
			return err
		}
	}
	if s.OmittedNodes > 0 || s.DetailsOmitted {
		record := struct {
			Kind           string `json:"type"`
			Omitted        int    `json:"omitted"`
			DetailsOmitted bool   `json:"details_omitted,omitempty"`
		}{fleetKindTruncated, s.OmittedNodes, s.DetailsOmitted}
		if err := encoder.Encode(record); err != nil {
			return err
		}
	}
	return nil
}

func (s FleetSnapshot) WriteJSON(out io.Writer) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(struct {
		Hosts          []FleetHost `json:"hosts"`
		Tiers          []FleetTier `json:"tiers"`
		Nodes          []FleetNode `json:"nodes"`
		OmittedNodes   int         `json:"omitted_nodes,omitempty"`
		DetailsOmitted bool        `json:"details_omitted,omitempty"`
	}{
		Hosts:          append([]FleetHost{}, s.Hosts...),
		Tiers:          append([]FleetTier{}, s.Tiers...),
		Nodes:          append([]FleetNode{}, s.Nodes...),
		OmittedNodes:   s.OmittedNodes,
		DetailsOmitted: s.DetailsOmitted,
	})
}

func fleetNodeInactive(node FleetNode) bool {
	return nodeEnded(node) || node.Status == StateEnded || node.Status == StateGaveUp
}

func fleetJSONLSize(s FleetSnapshot) int {
	var buf bytes.Buffer
	if err := s.WriteJSONL(&buf); err != nil {
		return 0
	}
	return buf.Len()
}

func fleetFits(s FleetSnapshot, maxBytes int) bool {
	if len(s.Nodes)*fleetMinNodeJSONBytes >= maxBytes {
		return false
	}
	var object bytes.Buffer
	if err := s.WriteJSON(&object); err != nil {
		return false
	}
	return object.Len() < maxBytes && fleetJSONLSize(s) < maxBytes && len(s.Text())+1 < maxBytes
}

func shortenFleetPreviews(s *FleetSnapshot) {
	for i := range s.Hosts {
		s.Hosts[i].Error, _ = TruncateRunes(s.Hosts[i].Error, fleetHostErrorRunes)
	}
	for i := range s.Tiers {
		s.Tiers[i].Description, _ = TruncateRunes(s.Tiers[i].Description, fleetDescriptionRunes)
	}
}

func dropFleetHostHardware(s *FleetSnapshot) {
	if len(s.Tiers) == 0 {
		return
	}
	for i, host := range s.Hosts {
		s.Hosts[i] = FleetHost{
			Name: host.Name, Location: host.Location, SSH: host.SSH, Reachable: host.Reachable,
			Error: host.Error, Capabilities: host.Capabilities, ActiveWorkers: host.ActiveWorkers,
		}
	}
}

func dropFleetTierQuotas(s *FleetSnapshot) {
	for i, tier := range s.Tiers {
		s.Tiers[i].Meters, s.Tiers[i].SelectedAccount, s.Tiers[i].SelectionReason = nil, "", ""
		s.Tiers[i].Candidates = nil
		if len(tier.Candidates) > 0 {
			s.Tiers[i].Harness, s.Tiers[i].Model = tier.Candidates[0].Harness, tier.Candidates[0].Model
		}
	}
}

func dropFleetTierDescriptions(s *FleetSnapshot) {
	for i := range s.Tiers {
		s.Tiers[i].Description = ""
	}
}

func compactFleetHeader(snapshot *FleetSnapshot, maxBytes int) {
	for _, compact := range []func(*FleetSnapshot){shortenFleetPreviews, dropFleetHostHardware, dropFleetTierQuotas, dropFleetTierDescriptions} {
		header := FleetSnapshot{Hosts: snapshot.Hosts, Tiers: snapshot.Tiers, OmittedNodes: len(snapshot.Nodes)}
		if fleetFits(header, maxBytes*2/3) {
			return
		}
		compact(snapshot)
		snapshot.DetailsOmitted = true
	}
}

func boundFleetNodes(snapshot *FleetSnapshot, maxBytes int) {
	if fleetFits(*snapshot, maxBytes) {
		return
	}
	compactFleetHeader(snapshot, maxBytes)
	baseOmitted := snapshot.OmittedNodes
	totalNodes := len(snapshot.Nodes)
	header := FleetSnapshot{
		Hosts:        snapshot.Hosts,
		Tiers:        snapshot.Tiers,
		OmittedNodes: baseOmitted + totalNodes,
	}
	usedJSONL := fleetJSONLSize(header)
	var active, inactive []int
	nodeBytes := make([]int, totalNodes)
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	for i, node := range snapshot.Nodes {
		buf.Reset()
		if err := encoder.Encode(node); err == nil {
			nodeBytes[i] = buf.Len()
		}
		if fleetNodeInactive(node) {
			inactive = append(inactive, i)
		} else {
			active = append(active, i)
		}
	}
	var picked []int
	for _, idx := range slices.Concat(active, inactive) {
		if usedJSONL+nodeBytes[idx] >= maxBytes {
			continue
		}
		usedJSONL += nodeBytes[idx]
		picked = append(picked, idx)
	}
	slices.Sort(picked)
	kept := make([]FleetNode, len(picked))
	for i, idx := range picked {
		kept[i] = snapshot.Nodes[idx]
	}
	for len(kept) > 0 {
		candidate := *snapshot
		candidate.Nodes = kept
		candidate.OmittedNodes = baseOmitted + (totalNodes - len(kept))
		if fleetFits(candidate, maxBytes) {
			break
		}
		dropIdx := len(kept) - 1
		for i := len(kept) - 1; i >= 0; i-- {
			if fleetNodeInactive(kept[i]) {
				dropIdx = i
				break
			}
		}
		kept = slices.Delete(kept, dropIdx, dropIdx+1)
	}
	snapshot.OmittedNodes = baseOmitted + (totalNodes - len(kept))
	snapshot.Nodes = kept
	for len(snapshot.Tiers) > 0 && !fleetFits(*snapshot, maxBytes) {
		snapshot.Tiers, snapshot.DetailsOmitted = snapshot.Tiers[:len(snapshot.Tiers)-1], true
	}
	for len(snapshot.Hosts) > 1 && !fleetFits(*snapshot, maxBytes) {
		snapshot.Hosts, snapshot.DetailsOmitted = snapshot.Hosts[:len(snapshot.Hosts)-1], true
	}
}

func (c FleetCapability) Slots() string {
	used, limit := fleetUnknown, fleetUnknown
	if c.Used != nil {
		used = fmt.Sprint(*c.Used)
	}
	if c.Max != nil {
		limit = fmt.Sprint(*c.Max)
	}
	return fmt.Sprintf("used=%s max=%s", used, limit)
}

func (s FleetSnapshot) Text() string {
	lines := []string{"hosts:"}
	for _, host := range s.Hosts {
		reachability := "reachable"
		if !host.Reachable {
			reachability = fmt.Sprintf("unreachable error=%q", host.Error)
		}
		lines = append(lines, fmt.Sprintf("  %s %s %s", host.Name, host.Location, reachability))
		for _, capability := range host.Capabilities {
			lines = append(lines, fmt.Sprintf("    capability %s %s", capability.Name, capability.Slots()))
		}
	}
	lines = append(lines, "tiers:")
	for _, tier := range s.Tiers {
		tierLine := "  " + tier.Name
		if len(tier.Candidates) == 0 {
			tierLine += fmt.Sprintf(" harness=%s model=%s effort=%s capability=%s", tier.Harness, tier.Model, tier.Effort, tier.Capability)
		} else {
			tierLine += fmt.Sprintf(" candidates=%d", len(tier.Candidates))
		}
		if tier.Description != "" {
			tierLine += fmt.Sprintf(" description=%q", tier.Description)
		}
		lines = append(lines, tierLine)
		lines = append(lines, quotaLines("    ", tier.Meters, tier.SelectedAccount, tier.SelectionReason)...)
		for i, candidate := range tier.Candidates {
			lines = append(lines, fmt.Sprintf("    candidate %d harness=%s model=%s effort=%s capability=%s",
				i+1, candidate.Harness, candidate.Model, candidate.Effort, candidate.Capability))
			lines = append(lines, quotaLines("      ", candidate.Meters, candidate.SelectedAccount, candidate.SelectionReason)...)
		}
	}
	lines = append(lines, "tree:")
	lines = append(lines, fleetTreeLines(s.Nodes)...)
	if s.OmittedNodes > 0 {
		lines = append(lines, fmt.Sprintf("truncated: omitted %d nodes (pass --full for complete output)", s.OmittedNodes))
	} else if s.DetailsOmitted {
		lines = append(lines, "truncated: details omitted (pass --full for complete output)")
	}
	return strings.Join(lines, "\n")
}

func quotaLines(indent string, meters []FleetMeter, selected, reason string) []string {
	var lines []string
	for _, meter := range meters {
		line := indent + "meter account=" + meter.Account
		if meter.Window != "" {
			line += fmt.Sprintf(" window=%q", meter.Window)
		}
		if meter.Remaining == nil {
			line += " remaining=" + fleetUnknown
		} else {
			line += fmt.Sprintf(" remaining=%.2f", *meter.Remaining)
		}
		if meter.ResetAt != "" {
			line += " reset=" + meter.ResetAt
		}
		lines = append(lines, line)
	}
	if selected != "" {
		lines = append(lines, fmt.Sprintf("%sselected account=%s reason=%q", indent, selected, reason))
	}
	return lines
}

func fleetTreeLines(nodes []FleetNode) []string {
	present := map[string]bool{}
	children := map[string][]FleetNode{}
	for _, node := range nodes {
		present[node.ID] = true
		children[node.Parent] = append(children[node.Parent], node)
	}
	var lines []string
	written := map[string]bool{}
	var write func(FleetNode, int)
	write = func(node FleetNode, level int) {
		if written[node.ID] {
			return
		}
		written[node.ID] = true
		line := strings.Repeat("  ", level) + node.Kind + " " + node.ID
		for _, field := range [][2]string{
			{"alias", node.Alias}, {"role", node.Role}, {"host", node.Host}, {"tier", node.Tier}, {"model", node.Model},
			{"capability", node.Capability}, {"status", node.Status},
		} {
			if field[1] != "" {
				line += " " + field[0] + "=" + field[1]
			}
		}
		if node.WaitReason != "" {
			line += fmt.Sprintf(" reason=%q", node.WaitReason)
		}
		line += " age=" + (time.Duration(node.AgeSeconds) * time.Second).String()
		if level == 1 && node.Parent != "" {
			line += " parent=" + node.Parent
		}
		lines = append(lines, line)
		for _, child := range children[node.ID] {
			write(child, level+1)
		}
	}
	for _, node := range nodes {
		if !present[node.Parent] {
			write(node, 1)
		}
	}
	for _, node := range nodes {
		write(node, 1)
	}
	return lines
}
