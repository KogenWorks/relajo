package runner

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	toolSpawn            = "relajo_spawn"
	toolStatus           = "relajo_status"
	toolWait             = "relajo_wait"
	toolStop             = "relajo_stop"
	toolMessage          = "relajo_message"
	toolSessions         = "relajo_sessions"
	toolFleet            = "relajo_fleet"
	toolAlias            = "relajo_alias"
	defaultSessionsLimit = DefaultListLimit
	promptPreviewRunes   = 60
	recentJobsLimit      = 10
)

type toolParameter struct {
	name        string
	kind        string
	description string
	required    bool
}

type mcpTool struct {
	name        string
	description string
	parameters  []toolParameter
	call        func(context.Context, Config, map[string]any) (string, error)
}

func (m *MCPServer) tools(cfg Config) []mcpTool {
	return []mcpTool{
		{
			name:        toolSpawn,
			description: "Example: {\"task\":\"test\",\"tier\":\"cheap\"}. Avoid: two briefs.",
			parameters: []toolParameter{
				{name: "task", kind: "string"},
				{name: "brief_file", kind: "string"},
				{name: "tier", kind: "string"},
				{name: "cwd", kind: "string"},
				{name: "capability", kind: "string"},
				{name: "host", kind: "string"},
				{name: "alias", kind: "string"},
				{name: "reuse", kind: "boolean"},
				{name: "env", kind: "object"},
				{name: "timeout", kind: "string"},
				{name: "mcp", kind: "boolean"},
				{name: "profile", kind: "string"},
			},
			call: m.spawn,
		},
		{
			name:        toolStatus,
			description: "Example: {\"ids\":[\"j1\"]}. Avoid: job_id.",
			parameters: []toolParameter{
				{name: "id", kind: "string"},
				{name: "ids", kind: "array"},
				{name: "full", kind: "boolean"},
			},
			call: m.status,
		},
		{
			name:        toolWait,
			description: "Example: {\"ids\":[\"j1\"],\"timeout\":\"5m\"}. Avoid: no ids.",
			parameters: []toolParameter{
				{name: "id", kind: "string"},
				{name: "ids", kind: "array"},
				{name: "timeout", kind: "string"},
				{name: "any", kind: "boolean"},
				{name: "full", kind: "boolean"},
			},
			call: m.wait,
		},
		{
			name:        toolStop,
			description: "Example: {\"id\":\"j1\"}. Avoid: alias.",
			parameters: []toolParameter{
				{name: "id", kind: "string", required: true},
			},
			call: m.stop,
		},
		{
			name:        toolMessage,
			description: "Example: {\"session\":\"a\",\"message\":\"hi\"}. Avoid: empty.",
			parameters: []toolParameter{
				{name: "session", kind: "string", required: true},
				{name: "message", kind: "string", required: true},
				{name: "wake", kind: "boolean"},
				{name: "notify-me", kind: "boolean"},
			},
			call: m.message,
		},
		{
			name:        toolSessions,
			description: "Example: {\"tail\":\"a\"}. Avoid: limit 0.",
			parameters: []toolParameter{
				{name: "query", kind: "string"},
				{name: "limit", kind: "integer"},
				{name: "refresh", kind: "boolean"},
				{name: "tail", kind: "string"},
			},
			call: m.sessions,
		},
		{
			name:        toolFleet,
			description: "Example: {}. Avoid: refresh.",
			parameters: []toolParameter{
				{name: "refresh", kind: "boolean"},
			},
			call: m.fleet,
		},
		{
			name:        toolAlias,
			description: "Example: {\"name\":\"a\",\"session\":\"j1\"}. Avoid: no name.",
			parameters: []toolParameter{
				{name: "name", kind: "string", required: true},
				{name: "session", kind: "string"},
			},
			call: m.alias,
		},
	}
}

func (m *MCPServer) toolDefinitions() []map[string]any {
	cfg, _ := m.currentConfig()
	var definitions []map[string]any
	for _, tool := range m.tools(cfg) {
		properties := map[string]any{}
		required := []string{}
		for _, parameter := range tool.parameters {
			property := map[string]any{"type": parameter.kind}
			if parameter.description != "" {
				property["description"] = parameter.description
			}
			if parameter.kind == "array" {
				property["items"] = map[string]any{"type": "string"}
			}
			if parameter.kind == "object" {
				property["additionalProperties"] = map[string]any{"type": "string"}
			}
			if parameter.name == "tier" {
				if names := cfg.TierNames(); len(names) > 0 {
					property["enum"] = names
				}
			}
			properties[parameter.name] = property
			if parameter.required {
				required = append(required, parameter.name)
			}
		}
		schema := map[string]any{
			"type":       "object",
			"properties": properties,
		}
		if len(required) > 0 {
			schema["required"] = required
		}
		definitions = append(definitions, map[string]any{
			"name":        tool.name,
			"description": tool.description,
			"inputSchema": schema,
		})
	}
	return definitions
}

func appendNotice(text, notice string) string {
	if notice == "" {
		return text
	}
	if text == "" {
		return notice
	}
	return text + "\n" + notice
}

func (m *MCPServer) callTool(ctx context.Context, name string, args map[string]any) (text string, isError, known bool) {
	cfg, cfgErr := m.currentConfig()
	for _, tool := range m.tools(cfg) {
		if tool.name != name {
			continue
		}
		notice := m.staleBinaryNotice()
		if cfgErr != nil {
			return appendNotice(cfgErr.Error(), notice), true, true
		}
		if err := m.checkArguments(cfg, tool, args); err != nil {
			return appendNotice(err.Error(), notice), true, true
		}
		text, err := tool.call(ctx, cfg, args)
		if err != nil {
			return appendNotice(err.Error(), notice), true, true
		}
		return appendNotice(text, notice), false, true
	}
	return "", true, false
}

func (m *MCPServer) CallSpawn(ctx context.Context, args map[string]any) (string, bool) {
	text, isError, _ := m.callTool(ctx, toolSpawn, args)
	return text, isError
}

func isBypassName(name string) bool {
	flat := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name))
	return strings.Contains(flat, "bypass") || strings.Contains(flat, "dangerously") || strings.Contains(flat, "permission")
}

func (m *MCPServer) checkArguments(cfg Config, tool mcpTool, args map[string]any) error {
	var names []string
	for _, parameter := range tool.parameters {
		names = append(names, parameter.name)
	}
	for key, value := range args {
		text, _ := value.(string)
		if isBypassName(key) || IsBypassArg(text) {
			return fmt.Errorf("bypass argument %q is refused; configure permissions with allow_bypass = true in %s", key, cfg.Path)
		}
		if !slices.Contains(names, key) {
			return fmt.Errorf("unknown argument %q for %s (allowed: %s)", key, tool.name, strings.Join(names, ", "))
		}
	}
	for _, parameter := range tool.parameters {
		value := args[parameter.name]
		if value == nil {
			if parameter.required {
				return fmt.Errorf("missing required argument: %s", parameter.name)
			}
			continue
		}
		switch parameter.kind {
		case "array":
			items, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%s must be an array of strings", parameter.name)
			}
			for _, item := range items {
				if text, ok := item.(string); !ok || strings.TrimSpace(text) == "" {
					return fmt.Errorf("%s must be an array of non-empty strings", parameter.name)
				}
			}
		case "string":
			text, ok := value.(string)
			if !ok {
				return fmt.Errorf("%s must be a string", parameter.name)
			}
			if parameter.required && strings.TrimSpace(text) == "" {
				return fmt.Errorf("%s must be a non-empty string", parameter.name)
			}
		case "integer":
			number, ok := value.(float64)
			if !ok || number < 1 || number != float64(int(number)) {
				return fmt.Errorf("%s must be a positive integer", parameter.name)
			}
		case "boolean":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("%s must be a boolean", parameter.name)
			}
		case "object":
			entries, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s must be an object mapping strings to strings", parameter.name)
			}
			for key, raw := range entries {
				if key == "" || strings.ContainsAny(key, "=\x00") {
					return fmt.Errorf("%s key %q is invalid", parameter.name, key)
				}
				if isBypassName(key) {
					return fmt.Errorf("bypass argument %q is refused; configure permissions with allow_bypass = true in %s", key, cfg.Path)
				}
				val, ok := raw.(string)
				if !ok {
					return fmt.Errorf("%s.%s must be a string", parameter.name, key)
				}
				if IsBypassArg(val) {
					return fmt.Errorf("bypass argument %q is refused; configure permissions with allow_bypass = true in %s", key, cfg.Path)
				}
			}
		}
	}
	return nil
}

func stringArgument(args map[string]any, name string) string {
	text, _ := args[name].(string)
	return strings.TrimSpace(text)
}

func readBriefFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("brief_file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("brief_file %q must be a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("brief_file %q: %w", path, err)
	}
	content := string(data)
	if strings.TrimSpace(content) == "" {
		return "", fmt.Errorf("brief_file %q is empty", path)
	}
	return content, nil
}

func envArgument(args map[string]any) map[string]string {
	raw, ok := args["env"].(map[string]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	env := make(map[string]string, len(raw))
	for key, value := range raw {
		env[key], _ = value.(string)
	}
	return env
}

func (m *MCPServer) spawn(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	if _, ok := m.lookupEnv("RELAJO_ALLOW_BYPASS"); ok {
		return "", fmt.Errorf("RELAJO_ALLOW_BYPASS is refused; set allow_bypass = true in %s", cfg.Path)
	}
	task := stringArgument(args, "task")
	briefFile := stringArgument(args, "brief_file")
	if task == "" && briefFile == "" {
		return "", errors.New("missing required argument: task or brief_file")
	}
	if task != "" && briefFile != "" {
		return "", errors.New("provide either task or brief_file, not both")
	}
	var jobTimeout time.Duration
	if raw := stringArgument(args, "timeout"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return "", fmt.Errorf("invalid timeout %q: %w", raw, err)
		}
		if parsed <= 0 {
			return "", fmt.Errorf("invalid timeout %s: must be positive", parsed)
		}
		jobTimeout = parsed
	}
	tierName := cmp.Or(stringArgument(args, "tier"), TierCheap)
	tier, err := cfg.LookupTier(tierName)
	if err != nil {
		return "", err
	}
	withMCP, _ := args["mcp"].(bool)
	alias := stringArgument(args, "alias")
	reuse, _ := args["reuse"].(bool)
	if reuse && alias == "" {
		return "", errors.New("reuse needs an alias")
	}
	reuse = reuse || alias != "" && tier.IsPool()
	profileName := stringArgument(args, "profile")
	var poolHarnessFilter string
	if profileName != "" {
		harness := tier.Harness
		if tier.IsPool() {
			harness, poolHarnessFilter = HarnessClaude, HarnessClaude
			if len(tier.Matching(poolHarnessFilter, "")) == 0 {
				return "", fmt.Errorf("tier %q has no %s candidate for profile %q", tierName, HarnessClaude, profileName)
			}
		}
		if _, err := cfg.LookupProfile(profileName, harness, withMCP); err != nil {
			return "", err
		}
	}
	effort, err := ValidateEffort(tier.Effort)
	if err != nil {
		return "", fmt.Errorf("tier %q has invalid effort in %s: %w", tierName, cfg.Path, err)
	}
	parentSessionID, err := m.callerSession(ctx)
	if err != nil {
		return "", err
	}
	spawner := Spawner{
		Store:           m.Store,
		Config:          cfg,
		DBPath:          m.DBPath,
		Namespace:       m.Namespace,
		RelBinary:       m.RelBinary,
		ParentSessionID: parentSessionID,
		SSHRunner:       m.SSHRunner,
	}
	request := SpawnRequest{
		Task:    task,
		Harness: tier.Harness,
		Model:   tier.Model,
		Effort:  effort,
		Tier:    tierName,
		Alias:   alias,
		Reuse:   reuse,
		Env:     envArgument(args),
		Timeout: jobTimeout,
		MCP:     withMCP,
		Profile: profileName,
	}
	var route Route
	if tier.IsPool() {
		request.Effort = ""
		pool := PoolRequest{Tier: tier, Harness: poolHarnessFilter, Capability: stringArgument(args, "capability"), Host: stringArgument(args, "host")}
		if reuse {
			pool.Alias = alias
		}
		routed, routeErr := spawner.RoutePool(ctx, pool)
		if routeErr == nil {
			route, request = routed.Route, routed.SpawnRequest(pool, request)
		}
		err = routeErr
	} else {
		route, err = spawner.Route(ctx, cmp.Or(stringArgument(args, "capability"), tier.Capability), stringArgument(args, "host"))
	}
	if err != nil {
		return "", fmt.Errorf("tier %q: %w", tierName, err)
	}
	cwd := stringArgument(args, "cwd")
	if cwd != "" && !route.Remote {
		if cwd, err = ResolveWorkDir(cwd); err != nil {
			return "", err
		}
	}
	if briefFile != "" {
		if !filepath.IsAbs(briefFile) && cwd != "" && !route.Remote {
			briefFile = filepath.Join(cwd, briefFile)
		}
		if request.Task, err = readBriefFile(briefFile); err != nil {
			return "", err
		}
	}
	request.Cwd, request.Route = cwd, route
	result, err := spawner.Spawn(ctx, request)
	if err != nil {
		return "", err
	}
	return result.Text(), nil
}

func (m *MCPServer) dbPath() string {
	if m.DBPath != "" {
		return m.DBPath
	}
	if m.Store != nil {
		return m.Store.Path
	}
	return ""
}

func (m *MCPServer) wait(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	var wanted []string
	if id := stringArgument(args, "id"); id != "" {
		wanted = append(wanted, id)
	}
	if ids, ok := args["ids"].([]any); ok {
		for _, item := range ids {
			text, _ := item.(string)
			wanted = append(wanted, strings.TrimSpace(text))
		}
	}
	if len(wanted) == 0 {
		return "", errors.New("missing required argument: id or ids")
	}
	var timeout time.Duration
	var err error
	if raw := stringArgument(args, "timeout"); raw != "" {
		timeout, err = time.ParseDuration(raw)
		if err != nil {
			return "", fmt.Errorf("invalid timeout %q: %w", raw, err)
		}
		if timeout < 0 {
			return "", fmt.Errorf("invalid timeout %s: must not be negative", timeout)
		}
	} else if timeout, err = DefaultWaitTimeout(ctx, m.Store, cfg, m.lookupEnv); err != nil {
		return "", err
	}
	anyDone, _ := args["any"].(bool)
	full, _ := args["full"].(bool)
	waiter := JobWait{
		Store:   m.Store,
		Config:  cfg,
		IDs:     wanted,
		Any:     anyDone,
		Timeout: timeout,
		Full:    full,
	}
	summary, err := waiter.Run(ctx)
	if err != nil && !errors.Is(err, ErrJobFailed) && !errors.Is(err, ErrWaitTimedOut) && !errors.Is(err, ErrJobUnreachable) {
		return "", err
	}
	return summary, nil
}

func (m *MCPServer) stop(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	job, err := StopJobAnywhere(ctx, m.Store, cfg, m.SSHRunner, stringArgument(args, "id"))
	if err != nil {
		return "", err
	}
	return describeJob(m.dbPath(), job, false)
}

func (m *MCPServer) status(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	id := stringArgument(args, "id")
	full, _ := args["full"].(bool)
	if _, err := m.Store.ReapExpiredLeases(ctx); err != nil {
		return "", err
	}
	if ids, ok := args["ids"].([]any); ok && len(ids) > 0 {
		var wanted []string
		if id != "" {
			wanted = append(wanted, id)
		}
		for _, item := range ids {
			text, _ := item.(string)
			wanted = append(wanted, strings.TrimSpace(text))
		}
		return m.batchStatus(ctx, cfg, wanted, full)
	}
	if id == "" {
		return m.recentStatus(ctx)
	}
	job, err := m.Store.GetJob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		sess, err := FindSession(ctx, m.Store, cfg, m.SSHRunner, id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New(MissingSessionMessage(id, fmt.Sprintf("job or session %q not found", id)))
		}
		if err != nil {
			return "", err
		}
		text, handled, err := m.describeOwningHost(ctx, cfg, sess)
		if handled || err != nil {
			return text, err
		}
		if text, err = m.describeSession(ctx, sess); err != nil {
			return "", err
		}
		if sess.JobID != "" {
			if job, err := m.Store.GetJob(ctx, sess.JobID); err == nil {
				desc, descErr := describeJob(m.dbPath(), job, full)
				if descErr != nil {
					return "", descErr
				}
				text += "\n" + desc
			} else if !errors.Is(err, sql.ErrNoRows) {
				return "", err
			}
		}
		if sess.Summary != "" {
			text += "\nsummary:\n" + sess.Summary
		}
		return text, nil
	}
	if err != nil {
		return "", err
	}
	var pollProblem string
	if job.Host != "" && !jobEnded(job) {
		if job, pollProblem, err = m.pollRemoteJob(ctx, cfg, job); err != nil {
			return "", err
		}
	}
	sessions, err := m.Store.ListJobSessions(ctx, job.ID)
	if err != nil {
		return "", err
	}
	if job.SessionID, err = m.Store.JobSessionID(ctx, job); err != nil {
		return "", err
	}
	var lines []string
	for _, sess := range sessions {
		line, err := m.describeSession(ctx, sess)
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	if len(sessions) == 0 && job.Host != "" && job.SessionID != "" {
		text, _, err := m.describeOwningHost(ctx, cfg, Session{ID: job.SessionID, Host: job.Host})
		if err != nil {
			pollProblem = err.Error()
		} else if text != "" {
			lines = append(lines, text)
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "last_action=unknown")
	}
	if pollProblem != "" {
		lines = append(lines, "remote_poll_error="+pollProblem)
	}
	desc, err := describeJob(m.dbPath(), job, full)
	if err != nil {
		return "", err
	}
	return strings.Join(append(lines, desc), "\n"), nil
}

func (m *MCPServer) batchStatus(ctx context.Context, cfg Config, ids []string, full bool) (string, error) {
	jobs, err := m.Store.getJobs(ctx, ids)
	if err != nil {
		return "", err
	}
	problems, err := m.refreshRemoteJobs(ctx, cfg, jobs)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, job := range jobs {
		line, err := describeCompactJob(m.dbPath(), job, full)
		if err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	return strings.Join(append(lines, problems...), "\n"), nil
}

func (m *MCPServer) recentStatus(ctx context.Context) (string, error) {
	all, err := m.Store.ListJobs(ctx, cmp.Or(m.Namespace, DefaultNamespace))
	if err != nil {
		return "", err
	}
	var active, ended []Job
	for _, job := range all {
		if jobEnded(job) {
			ended = append(ended, job)
		} else {
			active = append(active, job)
		}
	}
	slices.Reverse(ended)
	slices.SortStableFunc(ended, func(a, b Job) int { return cmp.Compare(b.FinishedAt.Int64, a.FinishedAt.Int64) })
	var lines []string
	for _, job := range append(active, ended[:min(len(ended), recentJobsLimit)]...) {
		line := compactJobHeader(job)
		if job.Result != "" {
			line += fmt.Sprintf(" result=%q", singleLinePreview(job.Result, promptPreviewRunes))
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "no jobs found", nil
	}
	return boundMCPList(lines, len(all), "jobs; pass ids or run rel job list --full")
}

func (m *MCPServer) refreshRemoteJobs(ctx context.Context, cfg Config, jobs []Job) ([]string, error) {
	states := map[string]map[string]RemoteJobState{}
	pollErrs := map[string]error{}
	var problems []string
	for i, job := range jobs {
		if job.Host == "" || jobEnded(job) {
			continue
		}
		if _, polled := states[job.Host]; !polled {
			states[job.Host] = nil
			host, ok := cfg.Hosts[job.Host]
			if !ok {
				problems = append(problems, fmt.Sprintf("remote_poll_error=host %q is not configured", job.Host))
				continue
			}
			found, err := PollRemoteHostJobs(ctx, m.SSHRunner, host)
			if err != nil {
				problems = append(problems, "remote_poll_error="+err.Error())
				pollErrs[job.Host] = err
			}
			states[job.Host] = found
		}
		if pollErr := pollErrs[job.Host]; pollErr != nil {
			held, err := holdUnreachableJob(ctx, m.Store, job, pollErr)
			if err != nil {
				return nil, err
			}
			jobs[i] = held
			continue
		}
		state, ok := states[job.Host][job.ID]
		if !ok {
			continue
		}
		if err := m.Store.UpdateRemoteJob(ctx, job.ID, state); err != nil {
			return nil, err
		}
		updated, err := m.Store.GetJob(ctx, job.ID)
		if err != nil {
			return nil, err
		}
		jobs[i] = updated
	}
	return problems, nil
}

func (m *MCPServer) pollRemoteJob(ctx context.Context, cfg Config, job Job) (Job, string, error) {
	host, ok := cfg.Hosts[job.Host]
	if !ok {
		return job, fmt.Sprintf("host %q is not configured", job.Host), nil
	}
	states, err := PollRemoteHostJobs(ctx, m.SSHRunner, host)
	if err != nil {
		held, holdErr := holdUnreachableJob(ctx, m.Store, job, err)
		return held, err.Error(), holdErr
	}
	state, ok := states[job.ID]
	if !ok {
		return job, "", nil
	}
	if err := m.Store.UpdateRemoteJob(ctx, job.ID, state); err != nil {
		return job, "", err
	}
	updated, err := m.Store.GetJob(ctx, job.ID)
	return updated, "", err
}

func describeJob(dbPath string, job Job, full bool) (string, error) {
	text := fmt.Sprintf("job=%s status=%s tier=%s capability=%s cwd=%s", job.ID, job.Status, job.Tier, job.Capability, job.Cwd)
	if job.Host != "" {
		text += " host=" + job.Host
	}
	if job.SessionID != "" {
		text += " session_id=" + job.SessionID
	}
	if job.ExitCode.Valid {
		text += fmt.Sprintf(" exit_code=%d", job.ExitCode.Int64)
	}
	if reason := job.PendingReason(); reason != "" {
		text += fmt.Sprintf(" reason=%q", reason)
	}
	return appendFormattedJobResult(text, dbPath, job, full)
}

func (m *MCPServer) describeSession(ctx context.Context, sess Session) (string, error) {
	view := ViewSession(ctx, m.Store, sess, time.Now())
	text := fmt.Sprintf("session=%s harness=%s session_state=%s host=%s cwd=%s last_action=%s",
		sess.ID, sess.Harness, cmp.Or(view.State, "unknown"), sess.Host, sess.Cwd, cmp.Or(view.LastAction, "unknown"))
	if view.LastEntryAt > 0 {
		text += " time=" + time.Unix(view.LastEntryAt, 0).UTC().Format(time.RFC3339)
	}
	alias, err := m.Store.AliasField(ctx, "alias", sess.ID)
	return text + alias, err
}

func (m *MCPServer) describeOwningHost(ctx context.Context, cfg Config, sess Session) (string, bool, error) {
	out, remote, err := InspectOnOwningHost(ctx, m.Store, m.SSHRunner, cfg, sess, []string{"sessions", "show", sess.ID})
	if err != nil || !remote {
		return "", false, err
	}
	var shown struct {
		CatalogRow
		StartedAt  json.RawMessage `json:"started_at"`
		LastAction string          `json:"last_action"`
	}
	if err := json.Unmarshal(out, &shown); err != nil {
		return "", false, fmt.Errorf("parse session %q from host %q: %w", sess.ID, sess.Host, err)
	}
	text := fmt.Sprintf("session=%s harness=%s session_state=%s host=%s cwd=%s last_action=%s",
		sess.ID, shown.Harness, cmp.Or(shown.State, "unknown"), sess.Host, shown.Cwd, cmp.Or(shown.LastAction, "unknown"))
	alias, err := m.Store.AliasField(ctx, "alias", sess.ID)
	if err != nil {
		return "", false, err
	}
	text += alias
	if shown.Summary != "" {
		text += "\nsummary:\n" + shown.Summary
	}
	return text, true, nil
}

func (m *MCPServer) message(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	sender, err := m.callerSession(ctx)
	if err != nil {
		return "", err
	}
	wake, _ := args["wake"].(bool)
	var thenNotify string
	if notifyMe, _ := args["notify-me"].(bool); notifyMe {
		if sender == "" {
			return "", errors.New("notify-me needs a calling session: RELAJO_SESSION is not set")
		}
		thenNotify = sender
	}
	result, err := SendPeerMessage(ctx, m.Store, cfg, PeerMessageOptions{
		DBPath:     m.DBPath,
		Sender:     sender,
		Target:     stringArgument(args, "session"),
		Body:       stringArgument(args, "message"),
		Wake:       wake,
		ThenNotify: thenNotify,
		SSHRunner:  m.SSHRunner,
		Now:        time.Now(),
	})
	if err != nil {
		return "", err
	}
	text := result.Message.ID
	alias, err := m.Store.AliasField(ctx, "alias", result.TargetSession.ID)
	if err != nil {
		return "", err
	}
	if alias != "" {
		text += "\nreceiver=" + result.TargetSession.ID + alias
	}
	if result.TargetSession.Harness == HarnessCodex && !result.Remote && !result.Wake.Delivered {
		text += "\nwarning: codex has no message delivery yet"
	}
	if result.Handoff != nil {
		text += "\nhandoff=" + result.Handoff.ID
	}
	return text, nil
}

func (m *MCPServer) fleet(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	refresh, _ := args["refresh"].(bool)
	snapshot, err := FleetQuery{Store: m.Store, Config: cfg, SSHRunner: m.SSHRunner, Refresh: refresh}.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	return snapshot.Text(), nil
}

func (m *MCPServer) alias(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	name, target := stringArgument(args, "name"), stringArgument(args, "session")
	if target == "" {
		if err := m.Store.ClearAlias(ctx, name); err != nil {
			return "", err
		}
		return "alias=" + name + " cleared", nil
	}
	sess, err := AssignAlias(ctx, m.Store, cfg, m.SSHRunner, name, target)
	if err != nil {
		return "", err
	}
	return "alias=" + name + " session=" + sess.ID, nil
}

func singleLinePreview(text string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	return string(runes[:min(len(runes), limit)])
}

func boundMCPList(lines []string, total int, hint string) (string, error) {
	render := func(shown int) string {
		kept := slices.Clone(lines[:shown])
		if shown < len(lines) {
			kept = append(kept, fmt.Sprintf("showing %d of %d %s", shown, total, hint))
		}
		return strings.Join(kept, "\n")
	}
	shown, err := FitRows(len(lines), func(n int) (bool, error) { return len(render(n)) <= DefaultOutputMaxBytes, nil })
	return render(shown), err
}

func lastSeen(sess Session) int64 {
	return max(sess.LastActivityAt, sess.LastEntryAt, sess.StartedAt, sess.CreatedAt)
}

func (m *MCPServer) sessionTail(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	if args["query"] != nil {
		return "", errors.New("tail cannot be combined with query")
	}
	turns := DefaultTailTurns
	if requested, ok := args["limit"].(float64); ok {
		turns = int(requested)
	}
	return TailSession(ctx, m.Store, cfg, m.SSHRunner, stringArgument(args, "tail"), turns)
}

func (m *MCPServer) sessions(ctx context.Context, cfg Config, args map[string]any) (string, error) {
	if refresh, _ := args["refresh"].(bool); refresh {
		if err := m.Store.RefreshAliases(ctx); err != nil {
			return "", err
		}
	}
	if args["tail"] != nil {
		return m.sessionTail(ctx, cfg, args)
	}
	limit := defaultSessionsLimit
	requested, explicitLimit := args["limit"].(float64)
	if explicitLimit {
		limit = int(requested)
	}
	var sessions []Session
	var total int
	var err error
	if query := stringArgument(args, "query"); query != "" {
		sessions, err = m.Store.SearchSessionsFTS(ctx, query)
		if err != nil {
			return "", err
		}
		slices.SortStableFunc(sessions, func(a, b Session) int { return cmp.Compare(lastSeen(b), lastSeen(a)) })
		if len(sessions) == 0 {
			return "no sessions found", nil
		}
		total = len(sessions)
		if limit < 0 {
			limit = 0
		}
		sessions = sessions[:min(limit, len(sessions))]
	} else {
		sessions, err = m.Store.ListRecentSessions(ctx, limit)
		if err != nil {
			return "", err
		}
		if len(sessions) == 0 {
			return "no sessions found", nil
		}
		if total, err = m.Store.CountSessions(ctx); err != nil {
			return "", err
		}
	}
	localHost, err := os.Hostname()
	if err != nil {
		return "", err
	}
	var lines []string
	for _, sess := range sessions {
		alias, err := m.Store.AliasField(ctx, "alias", sess.ID)
		if err != nil {
			return "", err
		}
		line := sess.ID + " harness=" + sess.Harness
		if sess.State != "" {
			line += " state=" + sess.State
		}
		if sess.Host != "" && sess.Host != localHost {
			line += " host=" + sess.Host
		}
		if sess.Cwd != "" {
			line += " cwd=" + ShortenHome(sess.Cwd)
		}
		line += alias
		if preview := singleLinePreview(sess.FirstPrompt, promptPreviewRunes); preview != "" {
			line += fmt.Sprintf(" prompt=%q", preview)
		}
		lines = append(lines, line)
	}
	if explicitLimit {
		return strings.Join(lines, "\n"), nil
	}
	return boundMCPList(lines, total, "sessions; pass limit for more")
}
