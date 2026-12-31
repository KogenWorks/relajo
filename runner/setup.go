package runner

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	mcpServersKey        = "mcpServers"
	mcpArgument          = "mcp"
	backupSuffix         = ".relajo-backup-"
	backupTimestampStyle = "20060102T150405.000000000Z"
	privateFileMode      = 0o600
	sharedFileMode       = 0o644
)

type ConfigChange struct {
	Path     string
	existed  bool
	previous []byte
	content  []byte
	mode     fs.FileMode
}

func (c ConfigChange) NeedsBackup() bool {
	return c.existed
}

func (c ConfigChange) Apply(now time.Time) (string, error) {
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return "", err
	}
	backupPath := ""
	if c.existed {
		backupPath = c.Path + backupSuffix + now.UTC().Format(backupTimestampStyle)
		if err := writeNewFile(backupPath, c.previous, c.mode); err != nil {
			return "", fmt.Errorf("back up %s: %w", c.Path, err)
		}
	}
	if err := os.WriteFile(c.Path, c.content, c.mode); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

func writeNewFile(path string, data []byte, mode fs.FileMode) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.Write(data)
	return err
}

func readConfigChange(path string, newFileMode fs.FileMode) (ConfigChange, error) {
	change := ConfigChange{Path: path, mode: newFileMode}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return change, nil
	}
	if err != nil {
		return change, err
	}
	change.previous, err = os.ReadFile(path)
	if err != nil {
		return change, err
	}
	change.existed = true
	change.mode = info.Mode().Perm()
	return change, nil
}

func planJSONChange(path string, newFileMode fs.FileMode, merge func(map[string]any) error) (*ConfigChange, error) {
	change, err := readConfigChange(path, newFileMode)
	if err != nil {
		return nil, err
	}
	current, err := parseHookSettings(path, change.previous)
	if err != nil {
		return nil, err
	}
	merged, err := parseHookSettings(path, change.previous)
	if err != nil {
		return nil, err
	}
	if err := merge(merged); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	change.content, err = encodeHookSettings(merged)
	if err != nil {
		return nil, err
	}
	normalized, err := parseHookSettings(path, change.content)
	if err != nil {
		return nil, err
	}
	if change.existed && reflect.DeepEqual(current, normalized) {
		return nil, nil
	}
	return &change, nil
}

func HarnessSupportsHooks(harness string) bool {
	return harness == HarnessClaude || harness == HarnessAgy
}

func PlanGlobalHooks(home, harness, relBin, dbPath string) (*ConfigChange, error) {
	switch harness {
	case HarnessClaude:
		return planJSONChange(filepath.Join(home, ".claude", "settings.json"), sharedFileMode, func(root map[string]any) error {
			return mergeProjectHooks(root, relBin, dbPath, claudeHookSpecs())
		})
	case HarnessAgy:
		return planJSONChange(filepath.Join(home, ".gemini", "config", "hooks.json"), sharedFileMode, func(root map[string]any) error {
			return mergeNamedHook(root, relBin, dbPath, agyHookSpecs())
		})
	default:
		return nil, fmt.Errorf("hooks are not supported for harness %q", harness)
	}
}

func mcpArguments(dbPath string) []string {
	if dbPath != "" {
		return []string{"--db", dbPath, mcpArgument}
	}
	return []string{mcpArgument}
}

func PlanMCPRegistration(home, harness, relBin, dbPath string) (*ConfigChange, error) {
	server := map[string]any{"command": relBin, "args": mcpArguments(dbPath)}
	switch harness {
	case HarnessClaude:
		server["type"] = "stdio"
		return planJSONMCP(filepath.Join(home, ".claude.json"), server)
	case HarnessAgy:
		return planJSONMCP(filepath.Join(home, ".gemini", "config", "mcp_config.json"), server)
	case HarnessCodex:
		return planTOMLMCP(filepath.Join(home, ".codex", "config.toml"), relBin, mcpArguments(dbPath))
	default:
		return nil, fmt.Errorf("unsupported harness %q", harness)
	}
}

func planJSONMCP(path string, server map[string]any) (*ConfigChange, error) {
	return planJSONChange(path, privateFileMode, func(root map[string]any) error {
		servers, err := objectAt(root, mcpServersKey)
		if err != nil {
			return err
		}
		if _, registered := servers[relNamedHook]; registered {
			return nil
		}
		servers[relNamedHook] = server
		root[mcpServersKey] = servers
		return nil
	})
}

type codexMCPServer struct {
	Command string   `toml:"command"`
	Args    []string `toml:"args"`
}

func planTOMLMCP(path, relBin string, args []string) (*ConfigChange, error) {
	change, err := readConfigChange(path, privateFileMode)
	if err != nil {
		return nil, err
	}
	var current struct {
		MCPServers map[string]toml.Primitive `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(change.previous), &current); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if _, registered := current.MCPServers[relNamedHook]; registered {
		return nil, nil
	}
	var table bytes.Buffer
	encoder := toml.NewEncoder(&table)
	encoder.Indent = ""
	if err := encoder.Encode(map[string]map[string]codexMCPServer{
		"mcp_servers": {relNamedHook: {Command: relBin, Args: args}},
	}); err != nil {
		return nil, err
	}
	section := strings.TrimPrefix(table.String(), "[mcp_servers]\n")
	content := slices.Clone(change.previous)
	if len(content) > 0 {
		if !bytes.HasSuffix(content, []byte("\n")) {
			content = append(content, '\n')
		}
		content = append(content, '\n')
	}
	change.content = append(content, section...)
	var appended map[string]any
	if _, err := toml.Decode(string(change.content), &appended); err != nil {
		return nil, fmt.Errorf("add MCP server to %s: %w", path, err)
	}
	return &change, nil
}
