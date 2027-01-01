package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const leanAgentName = "relajo-worker"

const leanAgentDefinition = `---
name: relajo-worker
description: Relajo leaf worker without MCP servers
mainAgent: true
subagent: false
inheritMcp: false
tools:
  - read_file
  - write_file
  - edit_file
  - run_command
  - manage_task
  - search_web
  - ask_question
  - update_steps
  - define_subagent
  - invoke_subagent
  - manage_subagents
  - send_message
  - run_workflow
  - schedule
---

You are a headless worker. Complete the task in the prompt and reply with the final answer.
`

func (hc HarnessCommand) PrepareLeanAgent(childEnv []string) error {
	if !hc.UsesLeanAgent {
		return nil
	}
	home, err := childHome(childEnv)
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".gemini", "config", "agents", leanAgentName+".md")
	if err := writeFileAtomically(path, []byte(leanAgentDefinition)); err != nil {
		return fmt.Errorf("write agy agent %s: %w", path, err)
	}
	return nil
}

func childHome(env []string) (string, error) {
	for i := len(env) - 1; i >= 0; i-- {
		if home, ok := strings.CutPrefix(env[i], "HOME="); ok && home != "" {
			return home, nil
		}
	}
	return os.UserHomeDir()
}

func writeFileAtomically(path string, content []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(temporary.Name()); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, writeErr := temporary.Write(content)
	if err := errors.Join(writeErr, temporary.Chmod(sharedFileMode), temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
