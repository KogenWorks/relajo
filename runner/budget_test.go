package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	mcpInstructionsByteBudget = 800
	mcpToolsListByteBudget    = 3072
	mcpSessionsByteBudget     = 16 * 1024
)

func oneTierMCPServer(t *testing.T) *MCPServer {
	t.Helper()
	return &MCPServer{Config: Config{
		Path:  filepath.Join(t.TempDir(), "relajo.toml"),
		Tiers: map[string]Tier{TierCheap: {Harness: HarnessClaude, Model: "claude-sonnet-4"}},
	}}
}

func servedMCPResult(t *testing.T, server *MCPServer, method, params string) json.RawMessage {
	t.Helper()
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params) + "\n"
	var out bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(request), &out); err != nil {
		t.Fatalf("Serve %s: got %v, want nil", method, err)
	}
	var response struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("%s: got %v for %q, want a JSON response", method, err, out.String())
	}
	if len(response.Result) == 0 {
		t.Fatalf("%s: got %q, want a result", method, out.String())
	}
	return response.Result
}

func budgetStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	return store
}

func TestMCPInstructionsAndToolSchemasStayWithinByteBudgets(t *testing.T) {
	t.Parallel()
	server := oneTierMCPServer(t)

	var initialized struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(servedMCPResult(t, server, "initialize", `{}`), &initialized); err != nil {
		t.Fatalf("initialize result: got %v, want nil", err)
	}
	if got := len(initialized.Instructions); got == 0 || got > mcpInstructionsByteBudget {
		t.Errorf("budget: instructions got %d bytes, want 1 to %d", got, mcpInstructionsByteBudget)
	}
	if got := len(servedMCPResult(t, server, "tools/list", `{}`)); got > mcpToolsListByteBudget {
		t.Errorf("budget: tools/list got %d bytes, want at most %d", got, mcpToolsListByteBudget)
	}
}

func TestMCPDefaultSessionsListStaysWithinByteBudget(t *testing.T) {
	t.Parallel()
	store := budgetStore(t)
	seedCatalogSessions(t, store, 100, 1700000000)
	if _, err := store.DB.Exec(`UPDATE sessions SET first_prompt = ?`, strings.Repeat("long prompt ", 300)); err != nil {
		t.Fatalf("lengthen prompts: got %v, want nil", err)
	}
	server := oneTierMCPServer(t)
	server.Store = store

	result := servedMCPResult(t, server, "tools/call", `{"name":"relajo_sessions","arguments":{}}`)
	if !bytes.Contains(result, []byte("sess-")) {
		t.Fatalf("got %s, want seeded sessions", result)
	}
	if got := len(result); got > mcpSessionsByteBudget {
		t.Errorf("budget: relajo_sessions got %d bytes, want at most %d", got, mcpSessionsByteBudget)
	}
}

func TestHotPathStatementsUseTheirIndexes(t *testing.T) {
	t.Parallel()
	store := budgetStore(t)
	cases := []struct {
		surface string
		query   string
		arg     string
		index   string
	}{
		{"TakeUndeliveredMessages", pendingMessagesQuery, "session", "idx_messages_session_delivered"},
		{"FindJobForSession", jobForSessionQuery, "session", "idx_jobs_session_id"},
		{"ListQueuedLocalJobs", queuedLocalJobsQuery, JobStatusQueued, "idx_jobs_status_host_lease"},
	}
	for _, tc := range cases {
		t.Run(tc.surface, func(t *testing.T) {
			plan := explainPlan(t, store, tc.query, tc.arg)
			if !strings.Contains(plan, "SEARCH ") || !strings.Contains(plan, tc.index) || strings.Contains(plan, "SCAN ") {
				t.Errorf("budget: %s got plan %q, want a search using %s and no scan", tc.surface, plan, tc.index)
			}
		})
	}
}
