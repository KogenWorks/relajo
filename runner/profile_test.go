package runner_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func loadProfileConfig(t *testing.T, content string) (runner.Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile got %v, want nil", err)
	}
	return runner.LoadConfig(path)
}

func TestProfileConfigRefusals(t *testing.T) {
	tests := []struct{ name, content string }{
		{name: "misspelled key", content: "[profiles.a]\ndisallowed_tool = [\"Edit\"]\n"},
		{name: "unsupported mcp value", content: "[profiles.a]\nmcp = \"all\"\n"},
		{name: "skills not a boolean", content: "[profiles.a]\nskills = \"no\"\n"},
		{name: "empty system prompt", content: "[profiles.a]\nsystem_prompt = \"\"\n"},
		{name: "empty name", content: "[profiles.]\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadProfileConfig(t, tc.content); err == nil {
				t.Fatalf("LoadConfig(%q) got nil error, want refusal", tc.content)
			}
		})
	}
}

func TestLookupProfileRefusals(t *testing.T) {
	cfg, err := loadProfileConfig(t, "[profiles.a]\nmcp = \"none\"\n")
	if err != nil {
		t.Fatalf("LoadConfig got %v, want nil", err)
	}
	tests := []struct {
		name, profile, harness string
		withMCP                bool
	}{
		{name: "unknown", profile: "b", harness: runner.HarnessClaude},
		{name: "codex", profile: "a", harness: runner.HarnessCodex},
		{name: "mcp conflict", profile: "a", harness: runner.HarnessClaude, withMCP: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := cfg.LookupProfile(tc.profile, tc.harness, tc.withMCP); err == nil {
				t.Fatalf("LookupProfile(%q, %q, %t) got nil error, want refusal", tc.profile, tc.harness, tc.withMCP)
			}
		})
	}
}

func TestProfileScopesClaudeStartCommand(t *testing.T) {
	tests := []struct {
		name, content, want, absent string
	}{
		{name: "empty profile keeps worker defaults", content: "[profiles.a]\n",
			want: "--tools\x00Bash,Read,Edit,Write\x00", absent: "--setting-sources"},
		{name: "skills on", content: "[profiles.a]\nskills = true\n",
			want: "--disallowedTools\x00Agent\x00", absent: "--disable-slash-commands"},
		{name: "setting sources", content: "[profiles.a]\nsetting_sources = [\"user\", \"project\"]\n",
			want: "--setting-sources\x00user,project\x00", absent: "--mcp-config"},
		{name: "disallowed tools keep Agent", content: "[profiles.a]\ndisallowed_tools = [\"Edit\"]\n",
			want: "--disallowedTools\x00Agent,Edit\x00", absent: "--setting-sources"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadProfileConfig(t, tc.content)
			if err != nil {
				t.Fatalf("LoadConfig got %v, want nil", err)
			}
			hc, err := runner.BuildStartCommand(runner.HarnessClaude, "m1", "", "hi", "sid-1", cfg, runner.WithProfile(cfg.Profiles["a"]))
			if err != nil {
				t.Fatalf("BuildStartCommand got %v, want nil", err)
			}
			got := strings.Join(hc.Args, "\x00")
			if !strings.Contains(got, tc.want) || slices.Contains(hc.Args, tc.absent) {
				t.Fatalf("args got %q, want %q and no %q", hc.Args, tc.want, tc.absent)
			}
		})
	}
}
