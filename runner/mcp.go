package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

const DefaultToolTimeout = 30 * time.Second

const staleBinaryNotice = "warning: rel binary was updated on disk; restart the MCP server to use the new version"

const mcpInstructions = "Delegate bounded, self-contained tasks with relajo_spawn: state the goal, the directory and the expected final answer, and pick the cheapest tier that can do the job. " +
	"Do not poll on a timer. After spawning, run `rel job wait <job id>...` as a background command: it exits as soon as all listed jobs end (--any: the first one) and prints their final answers. " +
	"To check progress, make one relajo_status call with several ids, or with none for active and recent jobs. " +
	"When diagnosing a stall or choosing a host or tier, inspect fleet capacity and topology with one relajo_fleet call. " +
	"Ask each worker in its task to answer, and as a spawned worker answer, in flat key: value lines (status, summary, artifact: /path, unknown), putting bulky output in a file."

type MCPServer struct {
	Store         *Store
	Config        Config
	DBPath        string
	Namespace     string
	RelBinary     string
	Version       string
	ParentEnv     string
	HasEnvFunc    func(string) (string, bool)
	SSHRunner     SSHRunner
	ToolTimeout   time.Duration
	stateMu       sync.Mutex
	stateReady    bool
	configModTime time.Time
	configExists  bool
	binaryPath    string
	binaryInfo    os.FileInfo
}

func (m *MCPServer) initRuntimeStateLocked() {
	if m.stateReady {
		return
	}
	m.stateReady = true
	if m.Config.Path != "" {
		if info, err := os.Stat(m.Config.Path); err == nil {
			m.configModTime = info.ModTime()
			m.configExists = true
		}
	}
	exePath := m.RelBinary
	if exePath == "" {
		if resolved, err := os.Executable(); err == nil {
			exePath = resolved
		}
	}
	if exePath != "" {
		if info, err := os.Stat(exePath); err == nil {
			m.binaryPath = exePath
			m.binaryInfo = info
		}
	}
}

func (m *MCPServer) currentConfig() (Config, error) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	m.initRuntimeStateLocked()
	path := m.Config.Path
	if path == "" {
		return m.Config, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if m.configExists {
				reloaded, loadErr := LoadConfig(path)
				if loadErr != nil {
					return m.Config, fmt.Errorf("reload config %s: %w", path, loadErr)
				}
				m.Config = reloaded
				m.configExists = false
				m.configModTime = time.Time{}
			}
			return m.Config, nil
		}
		return m.Config, fmt.Errorf("stat config %s: %w", path, err)
	}
	if !m.configExists || !info.ModTime().Equal(m.configModTime) {
		reloaded, loadErr := LoadConfig(path)
		if loadErr != nil {
			return m.Config, fmt.Errorf("reload config %s: %w", path, loadErr)
		}
		m.Config = reloaded
		m.configExists = true
		m.configModTime = info.ModTime()
	}
	return m.Config, nil
}

func (m *MCPServer) staleBinaryNotice() string {
	m.stateMu.Lock()
	m.initRuntimeStateLocked()
	exePath := m.binaryPath
	initial := m.binaryInfo
	m.stateMu.Unlock()
	if exePath == "" || initial == nil {
		return ""
	}
	info, err := os.Stat(exePath)
	if err != nil {
		return ""
	}
	if info.ModTime().After(initial.ModTime()) || !os.SameFile(initial, info) {
		return staleBinaryNotice
	}
	return ""
}

func (m *MCPServer) callTimeout(req rpcRequest) (time.Duration, bool) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err == nil {
		wakes := params.Name == toolMessage && params.Arguments["wake"] == true
		if params.Name == toolWait || wakes {
			return 0, false
		}
	}
	return m.toolTimeout(), true
}

func (m *MCPServer) toolTimeout() time.Duration {
	if m.ToolTimeout > 0 {
		return m.ToolTimeout
	}
	return DefaultToolTimeout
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
	m.stateMu.Lock()
	m.initRuntimeStateLocked()
	m.stateMu.Unlock()

	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)

	var writeMu sync.Mutex
	var writeErr error
	var wg sync.WaitGroup
	writeResponse := func(resp rpcResponse) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if writeErr != nil {
			return writeErr
		}
		if err := enc.Encode(resp); err != nil {
			writeErr = err
			return err
		}
		return nil
	}

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			wg.Wait()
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
			if err := writeResponse(resp); err != nil {
				wg.Wait()
				return err
			}
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if req.Method == "tools/call" {
			wg.Add(1)
			go func(r rpcRequest) {
				defer wg.Done()
				timeout, hasTimeout := m.callTimeout(r)
				callCtx := ctx
				if hasTimeout {
					var cancel context.CancelFunc
					callCtx, cancel = context.WithTimeout(ctx, timeout)
					defer cancel()
				}
				_ = writeResponse(m.handleToolCall(callCtx, r, timeout))
			}(req)
			continue
		}
		resp := m.handleRequest(ctx, req)
		if err := writeResponse(resp); err != nil {
			wg.Wait()
			return err
		}
	}
	wg.Wait()
	writeMu.Lock()
	err := writeErr
	writeMu.Unlock()
	if err != nil {
		return err
	}
	return scanner.Err()
}

func (m *MCPServer) handleToolCall(ctx context.Context, req rpcRequest, timeout time.Duration) rpcResponse {
	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Meta      callerMeta     `json:"_meta"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
		return resp
	}
	ctx = withCallerMeta(ctx, params.Meta)
	type callOutcome struct {
		text    string
		isError bool
		known   bool
	}
	done := make(chan callOutcome, 1)
	go func() {
		text, isErr, known := m.callTool(ctx, params.Name, params.Arguments)
		done <- callOutcome{text: text, isError: isErr, known: known}
	}()
	select {
	case outcome := <-done:
		if !outcome.known {
			resp.Error = &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}
			return resp
		}
		resp.Result = map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": outcome.text},
			},
			"isError": outcome.isError,
		}
	case <-ctx.Done():
		msg := ctx.Err().Error()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = fmt.Sprintf("tool %q timed out after %s", params.Name, timeout)
		}
		resp.Result = map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": msg},
			},
			"isError": true,
		}
	}
	return resp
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
		return m.handleToolCall(ctx, req, m.toolTimeout())
	default:
		resp.Error = &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
	return resp
}
