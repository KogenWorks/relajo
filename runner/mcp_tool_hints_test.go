package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPToolsListIncludesExampleAndAvoidHints(t *testing.T) {
	server := &MCPServer{
		Config: Config{
			Path: filepath.Join(t.TempDir(), "relajo.toml"),
			Tiers: map[string]Tier{
				TierCheap: {Harness: HarnessClaude, Model: "claude-sonnet-4"},
			},
		},
	}

	req := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}` + "\n"
	var out bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(req), &out); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	var resp struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				InputSchema struct {
					Properties map[string]any `json:"properties"`
					Required   []string       `json:"required"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal tools/list response: %v", err)
	}
	if len(resp.Result.Tools) != 8 {
		t.Fatalf("got %d tools, want 8", len(resp.Result.Tools))
	}

	for _, tool := range resp.Result.Tools {
		t.Run(tool.Name, func(t *testing.T) {
			lines := strings.Split(tool.Description, "\n")
			hintLine := lines[len(lines)-1]
			if !strings.HasPrefix(hintLine, "Example: ") {
				t.Fatalf("got final line %q, want prefix %q", hintLine, "Example: ")
			}
			avoidIdx := strings.Index(hintLine, " Avoid: ")
			if avoidIdx == -1 {
				t.Fatalf("got hint line %q, want %q segment", hintLine, " Avoid: ")
			}
			examplePart := strings.TrimPrefix(hintLine[:avoidIdx], "Example: ")
			avoidPart := strings.TrimSpace(hintLine[avoidIdx+len(" Avoid: "):])
			if avoidPart == "" {
				t.Fatalf("got empty Avoid hint in %q", hintLine)
			}
			start := strings.Index(examplePart, "{")
			if start == -1 {
				t.Fatalf("got example %q, want JSON object", examplePart)
			}
			dec := json.NewDecoder(strings.NewReader(examplePart[start:]))
			var sample map[string]any
			if err := dec.Decode(&sample); err != nil {
				t.Fatalf("got invalid JSON example %q: %v", examplePart[start:], err)
			}
			for key := range sample {
				if _, ok := tool.InputSchema.Properties[key]; !ok {
					t.Errorf("example key %q not in inputSchema.properties for %s", key, tool.Name)
				}
			}
			for _, reqKey := range tool.InputSchema.Required {
				if _, ok := sample[reqKey]; !ok {
					t.Errorf("required key %q missing from example for %s", reqKey, tool.Name)
				}
			}
		})
	}
}
