package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

const envCommandTimeout = 10 * time.Second

func (a AccountConfig) suppliesEnv() bool {
	return len(a.Env) > 0 || a.EnvCommand != ""
}

func AccountEnv(ctx context.Context, cfg Config, name string) ([]string, error) {
	acct, configured := cfg.Accounts[name]
	if !configured {
		return nil, nil
	}
	env := slices.Clone(acct.Env)
	if acct.EnvCommand == "" {
		return env, nil
	}
	printed, err := runEnvCommand(ctx, acct)
	if err != nil {
		return nil, fmt.Errorf("account %s: env_command: %w", name, err)
	}
	return append(env, printed...), nil
}

func runEnvCommand(ctx context.Context, acct AccountConfig) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, envCommandTimeout)
	defer cancel()
	data, err := accountShellOutput(ctx, acct, acct.EnvCommand, withEnvEntries(os.Environ(), acct.Env))
	if err != nil {
		return nil, err
	}
	var env []string
	for number, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if key, _, ok := strings.Cut(line, "="); !ok || key == "" || strings.ContainsAny(key, " \t") {
			return nil, fmt.Errorf("output line %d is not KEY=VALUE", number+1)
		}
		env = append(env, line)
	}
	if len(env) == 0 {
		return nil, errors.New("printed no KEY=VALUE lines")
	}
	return env, nil
}

func accountShellOutput(ctx context.Context, acct AccountConfig, command string, base []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Env = withEnvVar(base, "RELAJO_ACCOUNT", acct.Name)
	if key, home, ok := accountHomeEnv(acct); ok {
		cmd.Env = withEnvVar(cmd.Env, key, home)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return data, nil
}
