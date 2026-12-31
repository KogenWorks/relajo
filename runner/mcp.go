package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const mcpInstructions = "Delegate bounded, self-contained tasks with relajo_spawn: state the goal, the directory and the expected final answer, and pick the cheapest tier that can do the job. " +
	"Do not poll on a timer. After spawning, run `rel job wait <job id>...` as a background command: it exits as soon as all listed jobs end (--any: the first one) and prints their final answers. " +
	"To check progress, make one relajo_status call with several ids, or with none for active and recent jobs. " +
	"When diagnosing a stall or choosing a host or tier, inspect fleet capacity and topology with one relajo_fleet call."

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
			"instructions": mcpInstructions,
		}
	case "tools/list":
		resp.Result = map[string]any{"tools": m.toolDefinitions()}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
			return resp
		}
		text, isErr, known := m.callTool(ctx, params.Name, params.Arguments)
		if !known {
			resp.Error = &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}
			return resp
		}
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
