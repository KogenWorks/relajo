package runner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

const (
	tmuxProgram           = "tmux"
	tmuxSessionNamePrefix = "rel"
	tmuxLiveMarker        = "relajo-tmux-session-live"
)

type TmuxSession struct {
	Name  string
	Title string
}

func TmuxSessionName(harness, sessionID string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, tmuxSessionNamePrefix+"-"+harness+"-"+sessionID)
}

func FindTmux() (path string, installed bool, err error) {
	path, err = exec.LookPath(tmuxProgram)
	if errors.Is(err, exec.ErrNotFound) {
		return "", false, nil
	}
	return path, err == nil, err
}

func TmuxAttachOrCreateArgs(tmux string, session TmuxSession, command []string) []string {
	return slices.Concat(
		[]string{tmux, "-L", session.Name, "new-session", "-A", "-s", session.Name, "--"},
		command,
		[]string{
			";", "set-option", "status", "off",
			";", "set-option", "set-titles", "on",
			";", "set-option", "set-titles-string", session.Title,
		},
	)
}

func tmuxAttachOrRunScript(session TmuxSession, command HarnessCommand) string {
	plain := command.Format()
	wrapped := HarnessCommand{Args: TmuxAttachOrCreateArgs(tmuxProgram, session, command.Args)}.Format()
	script := fmt.Sprintf("if command -v %s >/dev/null 2>&1; then exec %s; else exec %s; fi", tmuxProgram, wrapped, plain)
	return "exec /bin/sh -c " + shellQuote(script)
}

func TmuxSessionLive(ctx context.Context, sshRunner SSHRunner, cfg Config, sess Session, name string) (bool, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, sshRunner, cfg, sess)
	if err != nil {
		return false, err
	}
	hasSession := []string{"-L", name, "has-session", "-t", "=" + name}
	if !isRemote {
		tmux, installed, err := FindTmux()
		if err != nil || !installed {
			return false, err
		}
		err = exec.CommandContext(ctx, tmux, hasSession...).Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) && ctx.Err() == nil {
			return false, nil
		}
		return err == nil, err
	}
	probe := HarnessCommand{Args: append([]string{tmuxProgram}, hasSession...)}.Format()
	script := fmt.Sprintf("if %s >/dev/null 2>&1; then echo %s; fi", probe, tmuxLiveMarker)
	out, err := sshRunner.RunSSH(ctx, host.SSH, []string{"sh", "-c", `exec "$SHELL" -lic ` + shellQuote("exec /bin/sh -c "+shellQuote(script))}, nil)
	if err != nil {
		return false, fmt.Errorf("host %q unreachable: %w", host.Name, errors.Join(ctx.Err(), err))
	}
	return strings.Contains(string(out), tmuxLiveMarker), nil
}
