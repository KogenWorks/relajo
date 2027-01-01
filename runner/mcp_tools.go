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
	promptPreviewRunes   = 80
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
	tiers := strings.Join(cfg.TierNames(), ", ")
	spawnTiers := strings.Join(cfg.tierNamesWithDescriptions(), ", ")
	if tiers == "" {
		tiers = "none configured; add [tiers.<name>] tables to " + cfg.Path
		spawnTiers = tiers
	}
	return []mcpTool{
		{
			name: toolSpawn,
			description: fmt.Sprintf("Spawn a worker agent for a task. Available tiers: %s (default %s). Asynchronous: returns as soon as the job is queued, while the worker keeps running even if this agent exits. Do not poll on a timer: run `rel job wait <job id>...` as a background command to be told when workers end, and check several jobs with one relajo_status call. Returns the job id on the first line, followed by any warning.\nExample: {\"task\":\"run tests and report failures\",\"tier\":\"cheap\",\"cwd\":\"/path/to/repo\"}. Avoid: pass either task or brief_file, not both; do not pass permission/bypass flags or poll on a timer.",
				spawnTiers, TierCheap),
			parameters: []toolParameter{
				{name: "task", kind: "string", description: "Prompt for the spawned worker"},
				{name: "brief_file", kind: "string", description: "Path to a regular file whose contents are used as the worker prompt"},
				{name: "tier", kind: "string", description: "Worker tier configured in " + cfg.Path},
				{name: "cwd", kind: "string", description: "Existing directory the worker runs in (default: the tool server's directory)"},
				{name: "capability", kind: "string", description: "Capability override; runs on the configured remote host offering it when this machine lacks it"},
				{name: "host", kind: "string", description: "Configured [hosts.<name>] to run on"},
				{name: "alias", kind: "string", description: "Short name given to the worker's session when it starts; a name already in use moves to it"},
				{name: "env", kind: "object", description: "Environment variables (KEY: VALUE) passed to the spawned worker process"},
				{name: "timeout", kind: "string", description: "Maximum worker run duration such as 60m or 2h (default: runner hang timeout)"},
			},
			call: m.spawn,
		},
		{
			name: toolStatus,
			description: fmt.Sprintf("Show the live status of worker jobs or a session, including workers of any tier (%s). Synchronous: with one id returns key=value lines with status, exit_code, session, last_action, followed by the output or result. With several ids returns one compact entry per job with its final answer. Without any id returns active and recent jobs, one line each.\nExample: {\"ids\":[\"job-1\",\"job-2\"]} or {} for recent jobs. Avoid: use id or ids (not job_id); batch multiple jobs in one ids call instead of separate calls.",
				tiers),
			parameters: []toolParameter{
				{name: "id", kind: "string", description: "Job id returned by relajo_spawn, a session UUID or a session alias"},
				{name: "ids", kind: "array", description: "Several job ids returned by relajo_spawn, checked in one call"},
				{name: "full", kind: "boolean", description: "Return full untruncated job result inline"},
			},
			call: m.status,
		},
		{
			name:        toolWait,
			description: "Wait for one or more worker jobs to finish and return their compact status and final answers. Exempt from the default tool timeout so it can wait up to the requested timeout duration. Returns a clean timeout summary with still-pending jobs if the wait expires before completion.\nExample: {\"ids\":[\"job-1\",\"job-2\"],\"timeout\":\"5m\",\"any\":false}. Avoid: pass id or ids (not empty); timeout must be a non-negative duration string like 45s or 5m, not a number.",
			parameters: []toolParameter{
				{name: "id", kind: "string", description: "Job id returned by relajo_spawn"},
				{name: "ids", kind: "array", description: "Several job ids returned by relajo_spawn"},
				{name: "timeout", kind: "string", description: "Maximum wait duration such as 45s or 500ms (default: caller provider cache window minus 1 minute)"},
				{name: "any", kind: "boolean", description: "Return when any listed job ends instead of all"},
				{name: "full", kind: "boolean", description: "Return full untruncated job results inline"},
			},
			call: m.wait,
		},
		{
			name: toolStop,
			description: fmt.Sprintf("Stop a running or queued worker of any tier (%s), like `rel job stop`. Synchronous: ends its processes and returns the job id with its status.\nExample: {\"id\":\"job-1\"}. Avoid: requires a job id returned by relajo_spawn (use key id, not job_id or a session UUID).",
				tiers),
			parameters: []toolParameter{
				{name: "id", kind: "string", description: "Job id returned by relajo_spawn", required: true},
			},
			call: m.stop,
		},
		{
			name: toolMessage,
			description: fmt.Sprintf("Send a message to another session, whatever its tier (%s). Asynchronous: the message is queued and delivered on the session's next turn. Returns the message id.\nExample: {\"session\":\"outreach\",\"message\":\"status update?\"}. Avoid: use keys session and message (not to, text, or body); both must be non-empty strings.",
				tiers),
			parameters: []toolParameter{
				{name: "session", kind: "string", description: "Receiving session UUID or alias, or the job id of a worker", required: true},
				{name: "message", kind: "string", description: "Message text", required: true},
			},
			call: m.message,
		},
		{
			name: toolSessions,
			description: fmt.Sprintf("Search or list recent sessions of all tiers (%s). Synchronous: returns one line per session, newest first, starting with the session UUID and followed by key=value fields.\nExample: {\"query\":\"deploy\",\"limit\":10} or {} for recent sessions. Avoid: use query (not search); limit must be a positive integer >= 1.",
				tiers),
			parameters: []toolParameter{
				{name: "query", kind: "string", description: "Full-text search; omit to list recent sessions"},
				{name: "limit", kind: "integer", description: fmt.Sprintf("Maximum sessions to return (default %d)", defaultSessionsLimit)},
			},
			call: m.sessions,
		},
		{
			name:        toolFleet,
			description: "Show the fleet in one read-only call: local and configured remote hosts with reachability and used/max slots per capability, worker tiers with model and remaining quota, and the parent-to-child tree of active and recent sessions and jobs, newest first, with status, wait reason and age. Use it to diagnose stalls and to choose a host or tier. Synchronous: returns compact text.\nExample: {}. Avoid: takes no arguments; passing any key fails validation.",
			call:        m.fleet,
		},
		{
			name:        toolAlias,
			description: "Name a session with a short alias usable wherever a session id is accepted, and shared with configured hosts. A name already in use moves to the given session. Without a session the alias is cleared. Synchronous: returns the alias and its session.\nExample: {\"name\":\"outreach\",\"session\":\"job-1\"} (omit session to clear). Avoid: name is required and non-empty; use key session (not id).",
			parameters: []toolParameter{
				{name: "name", kind: "string", description: "Alias such as outreach or factory-manager", required: true},
				{name: "session", kind: "string", description: "Session UUID, alias or worker job id to name; omit to clear the alias"},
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
			property := map[string]any{"type": parameter.kind, "description": parameter.description}
			if parameter.kind == "array" {
				property["items"] = map[string]any{"type": "string"}
			}
			if parameter.kind == "object" {
				property["additionalProperties"] = map[string]any{"type": "string"}
			}
			if parameter.name == "tier" {
				property["default"] = TierCheap
				if names := cfg.TierNames(); len(names) > 0 {
					property["enum"] = names
				}
			}
			properties[parameter.name] = property
			if parameter.required {
				required = append(required, parameter.name)
			}
		}
		definitions = append(definitions, map[string]any{
			"name":        tool.name,
			"description": tool.description,
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           properties,
				"required":             required,
				"additionalProperties": false,
			},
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

func (m *MCPServer) parentSession() string {
	if m.ParentEnv != "" {
		return m.ParentEnv
	}
	parent, _ := m.lookupEnv("RELAJO_SESSION")
	return parent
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
	effort, err := ValidateEffort(tier.Effort)
	if err != nil {
		return "", fmt.Errorf("tier %q has invalid effort in %s: %w", tierName, cfg.Path, err)
	}
	spawner := Spawner{
		Store:           m.Store,
		Config:          cfg,
		DBPath:          m.DBPath,
		Namespace:       m.Namespace,
		RelBinary:       m.RelBinary,
		ParentSessionID: m.parentSession(),
		SSHRunner:       m.SSHRunner,
	}
	request := SpawnRequest{
		Task:    task,
		Harness: tier.Harness,
		Model:   tier.Model,
		Effort:  effort,
		Tier:    tierName,
		Alias:   stringArgument(args, "alias"),
		Env:     envArgument(args),
		Timeout: jobTimeout,
	}
	var route Route
	if tier.IsPool() {
		request.Effort = ""
		pool := PoolRequest{Tier: tier, Capability: stringArgument(args, "capability"), Host: stringArgument(args, "host")}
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
	if err != nil && !errors.Is(err, ErrJobFailed) && !errors.Is(err, ErrWaitTimedOut) {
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
		return m.recentStatus(ctx, cfg)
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
	if job.Host != "" && (job.Status == JobStatusQueued || job.Status == JobStatusRunning) {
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

func (m *MCPServer) recentStatus(ctx context.Context, cfg Config) (string, error) {
	all, err := m.Store.ListJobs(ctx, cmp.Or(m.Namespace, DefaultNamespace))
	if err != nil {
		return "", err
	}
	problems, err := m.refreshRemoteJobs(ctx, cfg, all)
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
		lines = append(lines, "no jobs found")
	}
	return strings.Join(append(lines, problems...), "\n"), nil
}

func (m *MCPServer) refreshRemoteJobs(ctx context.Context, cfg Config, jobs []Job) ([]string, error) {
	states := map[string]map[string]RemoteJobState{}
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
				continue
			}
			states[job.Host] = found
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
		return job, err.Error(), nil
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
	if job.Status == JobStatusQueued && job.WaitReason != "" {
		text += fmt.Sprintf(" reason=%q", job.WaitReason)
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
	out, remote, err := InspectOnOwningHost(ctx, m.SSHRunner, cfg, sess, []string{"sessions", "show", sess.ID})
	if err != nil || !remote {
		return "", false, err
	}
	var shown struct {
		CatalogRow
		LastAction string `json:"last_action"`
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
	result, err := SendPeerMessage(ctx, m.Store, cfg, PeerMessageOptions{
		DBPath:    m.DBPath,
		Sender:    m.parentSession(),
		Target:    stringArgument(args, "session"),
		Body:      stringArgument(args, "message"),
		SSHRunner: m.SSHRunner,
		Now:       time.Now(),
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
	if result.TargetSession.Harness == HarnessCodex && !result.Remote {
		text += "\nwarning: codex has no message delivery yet"
	}
	return text, nil
}

func (m *MCPServer) fleet(ctx context.Context, cfg Config, _ map[string]any) (string, error) {
	snapshot, err := FleetQuery{Store: m.Store, Config: cfg, SSHRunner: m.SSHRunner, Refresh: true}.Snapshot(ctx)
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

func lastSeen(sess Session) int64 {
	return max(sess.LastActivityAt, sess.LastEntryAt, sess.StartedAt, sess.CreatedAt)
}

func (m *MCPServer) sessions(ctx context.Context, _ Config, args map[string]any) (string, error) {
	if err := m.Store.RefreshAliases(ctx); err != nil {
		return "", err
	}
	limit := defaultSessionsLimit
	if requested, ok := args["limit"].(float64); ok {
		limit = int(requested)
	}
	var sessions []Session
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
	}
	var lines []string
	for _, sess := range sessions {
		alias, err := m.Store.AliasField(ctx, "alias", sess.ID)
		if err != nil {
			return "", err
		}
		lines = append(lines, fmt.Sprintf("%s harness=%s state=%s host=%s cwd=%s%s prompt=%q",
			sess.ID, sess.Harness, cmp.Or(sess.State, "unknown"), sess.Host, sess.Cwd, alias, singleLinePreview(sess.FirstPrompt, promptPreviewRunes)))
	}
	return strings.Join(lines, "\n"), nil
}
