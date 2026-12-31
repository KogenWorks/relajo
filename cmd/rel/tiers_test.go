package main

import (
	"os"
	"path/filepath"
	"testing"
)

func setCheapClaudeHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeCheapClaudeTier(t, home)
}

func writeCheapClaudeTier(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "relajo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := "[tiers.cheap]\nharness = \"claude\"\nmodel = \"cheap-model\"\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
}
