package runner

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

type MCPServer struct {
	Store      *Store
	Config     Config
	DBPath     string
	Namespace  string
	RelBinary  string
	Version    string
	ParentEnv  string
	HasEnvFunc func(string) (string, bool)
	SSHRunner  SSHRunner
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (m *MCPServer) lookupEnv(key string) (string, bool) {
	if m.HasEnvFunc != nil {
		return m.HasEnvFunc(key)
	}
	return os.LookupEnv(key)
}

func (m *MCPServer) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			resp := rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: -32700, Message: "parse error"},
			}
			if err := enc.Encode(resp); err != nil {
				return err
			}
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := m.handleRequest(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (m *MCPServer) handleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}
	switch req.Method {
	case "initialize":
		ver := m.Version
		if ver == "" {
			ver = "dev"
		}
		resp.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "relajo",
				"version": ver,
			},
		}
	case "tools/list":
		resp.Result = map[string]any{
			"tools": []map[string]any{
				{
					"name":        "relajo_spawn",
					"description": "Queue a worker job running rel session start for the selected tier",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"task": map[string]any{
								"type":        "string",
								"description": "Prompt for the spawned worker",
							},
							"tier": m.tierSchema(),
						},
						"required":             []string{"task"},
						"additionalProperties": false,
					},
				},
			},
		}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
			return resp
		}
		if params.Name != "relajo_spawn" {
			resp.Error = &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}
			return resp
		}
		text, isErr := m.CallSpawn(ctx, params.Arguments)
		resp.Result = map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": text},
			},
			"isError": isErr,
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
	return resp
}

func (m *MCPServer) tierNames() []string {
	return slices.Sorted(maps.Keys(m.Config.Tiers))
}

func (m *MCPServer) tierSchema() map[string]any {
	schema := map[string]any{
		"type":        "string",
		"default":     TierCheap,
		"description": "Worker tier configured in ~/.config/relajo/config.toml",
	}
	if names := m.tierNames(); len(names) > 0 {
		schema["enum"] = names
	}
	return schema
}

func (m *MCPServer) CallSpawn(ctx context.Context, args map[string]any) (string, bool) {
	if _, ok := m.lookupEnv("RELAJO_ALLOW_BYPASS"); ok {
		return fmt.Sprintf("RELAJO_ALLOW_BYPASS is refused; set allow_bypass = true in %s", m.Config.Path), true
	}
	for k := range args {
		if k != "task" && k != "tier" {
			return fmt.Sprintf("extra argument %q is refused; configure permissions with allow_bypass = true in %s", k, m.Config.Path), true
		}
	}
	taskRaw, ok := args["task"]
	if !ok {
		return "missing required argument: task", true
	}
	task, ok := taskRaw.(string)
	if !ok || strings.TrimSpace(task) == "" {
		return "task must be a non-empty string", true
	}
	tierName := TierCheap
	if tierRaw, exists := args["tier"]; exists && tierRaw != nil {
		s, ok := tierRaw.(string)
		if !ok {
			return "tier must be a string", true
		}
		if strings.TrimSpace(s) != "" {
			tierName = strings.TrimSpace(s)
		}
	}
	tier, exists := m.Config.Tiers[tierName]
	if !exists {
		return fmt.Sprintf("unknown tier %q: add a [tiers.%s] table to %s (defined tiers: %s)",
			tierName, tierName, m.Config.Path, strings.Join(m.tierNames(), ", ")), true
	}
	if tier.Harness == "" || !ValidHarness(tier.Harness) {
		return fmt.Sprintf("tier %q has invalid or missing harness in %s", tierName, m.Config.Path), true
	}
	if tier.Capability == "" {
		return fmt.Sprintf("tier %q is missing capability in %s", tierName, m.Config.Path), true
	}
	effort, err := ValidateEffort(tier.Effort)
	if err != nil {
		return fmt.Sprintf("tier %q has invalid effort in %s: %s", tierName, m.Config.Path, err.Error()), true
	}
	var remoteHost HostConfig
	isRemote := false
	if _, err := m.Store.GetCapability(ctx, tier.Capability); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err.Error(), true
		}
		h, ok := FindHostForCapability(m.Config, tier.Capability)
		if !ok {
			return fmt.Sprintf("tier %q capability %q is not registered on this machine or any configured host", tierName, tier.Capability), true
		}
		remoteHost = h
		isRemote = true
	}

	parentID := m.ParentEnv
	if parentID == "" {
		parentID, _ = m.lookupEnv("RELAJO_SESSION")
	}
	depth := 0
	if parentID != "" {
		parent, err := m.Store.GetSession(ctx, parentID)
		if err == nil {
			depth = parent.Depth + 1
		} else {
			depth = 1
		}
	}
	warnDepth := m.Config.WarnDepth
	if warnDepth < 0 {
		warnDepth = DefaultWarnDepth
	}
	warnExceeded := depth > warnDepth

	ns := m.Namespace
	if ns == "" {
		ns = DefaultNamespace
	}
	var cmd []string
	if isRemote {
		cmd = []string{"rel", "--namespace", ns, "session", "start", tier.Harness, "--effort", effort}
	} else {
		relBin := m.RelBinary
		if relBin == "" {
			exe, err := os.Executable()
			if err == nil && exe != "" {
				relBin = exe
			} else {
				relBin = "rel"
			}
		}
		cmd = []string{relBin}
		if m.DBPath != "" {
			cmd = append(cmd, "--db", m.DBPath)
		}
		cmd = append(cmd, "--namespace", ns, "session", "start", tier.Harness, "--effort", effort)
	}
	if tier.Model != "" {
		cmd = append(cmd, "--model", tier.Model)
	}
	cmd = append(cmd, "--", task)

	params := AddJobParams{
		Namespace:         ns,
		Capability:        tier.Capability,
		Command:           cmd,
		ParentSessionID:   parentID,
		Tier:              tierName,
		Depth:             depth,
		WarnDepthExceeded: warnExceeded,
	}
	if isRemote {
		remoteID, err := DispatchRemoteJob(ctx, m.SSHRunner, remoteHost, RemoteJobParams{
			Namespace:  ns,
			Capability: tier.Capability,
			Command:    cmd,
			Tier:       tierName,
			Depth:      depth,
		})
		if err != nil {
			return err.Error(), true
		}
		params.ID = remoteID
		params.Host = remoteHost.Name
	}

	job, err := m.Store.AddJob(ctx, params)
	if err != nil {
		return err.Error(), true
	}
	if warnExceeded {
		return fmt.Sprintf("%s\nwarning: spawn depth %d exceeds warn_depth %d", job.ID, depth, warnDepth), false
	}
	return job.ID, false
}
