package runner_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

type blockingSSHRunner struct {
	started chan string
	release chan struct{}
}

func (b *blockingSSHRunner) RunSSH(ctx context.Context, destination string, _ []string, _ io.Reader) ([]byte, error) {
	select {
	case b.started <- destination:
	default:
	}
	select {
	case <-b.release:
		return []byte("[]\n"), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type ignoredCtxSSHRunner struct {
	started chan struct{}
	release chan struct{}
}

func (r *ignoredCtxSSHRunner) RunSSH(_ context.Context, _ string, _ []string, _ io.Reader) ([]byte, error) {
	select {
	case r.started <- struct{}{}:
	default:
	}
	<-r.release
	return []byte("[]\n"), nil
}

type decodedRPCResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Result  struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newConcurrentTestMCP(t *testing.T, ssh runner.SSHRunner, timeout time.Duration) (*runner.Store, *runner.MCPServer) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := runner.OpenStoreOnCurrentSchemaCopy(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg := runner.Config{
		Path: filepath.Join(t.TempDir(), "config.toml"),
		Hosts: map[string]runner.HostConfig{
			"slow-host": {Name: "slow-host", SSH: "user@slow-host"},
		},
	}
	srv := &runner.MCPServer{
		Store:       store,
		Config:      cfg,
		DBPath:      dbPath,
		Namespace:   runner.DefaultNamespace,
		Version:     "test",
		SSHRunner:   ssh,
		ToolTimeout: timeout,
	}
	return store, srv
}

func readResponse(t *testing.T, responses <-chan decodedRPCResponse, label string) decodedRPCResponse {
	t.Helper()
	select {
	case resp := <-responses:
		return resp
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s response", label)
		return decodedRPCResponse{}
	}
}

func startMCPStream(t *testing.T, srv *runner.MCPServer) (io.WriteCloser, <-chan decodedRPCResponse, <-chan error) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	responses := make(chan decodedRPCResponse, 32)
	done := make(chan error, 1)

	go func() {
		err := srv.Serve(t.Context(), inR, outW)
		_ = outW.Close()
		done <- err
	}()

	go func() {
		defer close(responses)
		scanner := bufio.NewScanner(outR)
		for scanner.Scan() {
			var resp decodedRPCResponse
			if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
				t.Errorf("invalid JSON response line %q: %v", scanner.Text(), err)
				continue
			}
			responses <- resp
		}
	}()

	t.Cleanup(func() {
		_ = inW.Close()
		_ = outR.Close()
	})
	return inW, responses, done
}

func writeRPC(t *testing.T, w io.Writer, id int, tool string, args map[string]any) {
	t.Helper()
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		t.Fatalf("write request: %v", err)
	}
}

func TestMCPServerConcurrentToolCalls(t *testing.T) {
	t.Parallel()
	ssh := &blockingSSHRunner{
		started: make(chan string, 1),
		release: make(chan struct{}),
	}
	store, srv := newConcurrentTestMCP(t, ssh, 5*time.Second)

	ctx := t.Context()
	if err := store.AddCapability(ctx, "default", 2); err != nil {
		t.Fatalf("AddCapability error = %v", err)
	}
	remoteJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "slow-host",
	})
	if err != nil {
		t.Fatalf("AddJob remote error = %v", err)
	}
	localJob, err := store.AddJob(ctx, runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
	})
	if err != nil {
		t.Fatalf("AddJob local error = %v", err)
	}

	inW, responses, done := startMCPStream(t, srv)
	writeRPC(t, inW, 1, "relajo_status", map[string]any{"id": remoteJob.ID})

	select {
	case <-ssh.started:
	case <-time.After(5 * time.Second):
		t.Fatalf("slow SSH call did not start")
	}

	writeRPC(t, inW, 2, "relajo_status", map[string]any{"id": localJob.ID})

	first := readResponse(t, responses, "independent local call")
	if first.ID != 2 {
		t.Fatalf("first response id = %d, want 2", first.ID)
	}
	if first.Result.IsError {
		t.Fatalf("local call returned error: %+v", first.Result)
	}

	close(ssh.release)
	second := readResponse(t, responses, "slow remote call")
	if second.ID != 1 {
		t.Fatalf("second response id = %d, want 1", second.ID)
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}

func TestMCPServerToolCallTimeout(t *testing.T) {
	t.Parallel()
	ssh := &ignoredCtxSSHRunner{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	t.Cleanup(func() { close(ssh.release) })

	store, srv := newConcurrentTestMCP(t, ssh, 1*time.Second)

	remoteJob, err := store.AddJob(t.Context(), runner.AddJobParams{
		Namespace:  runner.DefaultNamespace,
		Capability: "default",
		Command:    []string{"true"},
		Cwd:        t.TempDir(),
		Host:       "slow-host",
	})
	if err != nil {
		t.Fatalf("AddJob remote error = %v", err)
	}

	inW, responses, done := startMCPStream(t, srv)
	writeRPC(t, inW, 1, "relajo_status", map[string]any{"id": remoteJob.ID})

	resp := readResponse(t, responses, "timed out call")
	if resp.ID != 1 {
		t.Fatalf("response id = %d, want 1", resp.ID)
	}
	if !resp.Result.IsError {
		t.Fatalf("got isError=false, want true")
	}
	if len(resp.Result.Content) == 0 || !strings.Contains(resp.Result.Content[0].Text, "timed out") {
		t.Fatalf("got timeout content %+v, want message containing \"timed out\"", resp.Result.Content)
	}

	writeRPC(t, inW, 2, "relajo_sessions", map[string]any{})
	next := readResponse(t, responses, "post-timeout call")
	if next.ID != 2 || next.Result.IsError {
		t.Fatalf("post-timeout response = %+v, want id=2 isError=false", next)
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
}

func TestMCPServerSerializesConcurrentResponses(t *testing.T) {
	t.Parallel()
	_, srv := newConcurrentTestMCP(t, &blockingSSHRunner{}, 5*time.Second)

	inW, responses, done := startMCPStream(t, srv)
	const count = 12
	var mu sync.Mutex
	seen := map[int]bool{}

	for i := 1; i <= count; i++ {
		writeRPC(t, inW, i, "relajo_sessions", map[string]any{})
	}
	for i := 1; i <= count; i++ {
		resp := readResponse(t, responses, "concurrent response")
		mu.Lock()
		if seen[resp.ID] {
			t.Fatalf("duplicate response id = %d", resp.ID)
		}
		seen[resp.ID] = true
		mu.Unlock()
		if resp.Result.IsError {
			t.Fatalf("response %d returned error: %+v", resp.ID, resp.Result)
		}
	}

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	if len(seen) != count {
		t.Fatalf("got %d responses, want %d", len(seen), count)
	}
}
