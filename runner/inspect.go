package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	placeholderSummary   = "Session activity recorded."
	remoteInspectTimeout = 15 * time.Second
)

func InspectOnOwningHost(ctx context.Context, sshRunner SSHRunner, cfg Config, sess Session, relArgs []string) ([]byte, bool, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, sshRunner, cfg, sess)
	if err != nil || !isRemote {
		return nil, false, err
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, append([]string{"rel"}, relArgs...), nil)
	if err != nil {
		return nil, false, fmt.Errorf("host %q unreachable: %w", host.Name, errors.Join(ctx.Err(), err))
	}
	return out, true, nil
}

func ResumeOnOwningHost(ctx context.Context, sshRunner SSHRunner, cfg Config, sess Session, resume HarnessCommand, tmux TmuxSession) (HarnessCommand, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, sshRunner, cfg, sess)
	if err != nil {
		return HarnessCommand{}, err
	}
	if !isRemote {
		if tmux.Name == "" {
			return resume, nil
		}
		program, installed, err := FindTmux()
		if err != nil {
			return HarnessCommand{}, err
		}
		if installed {
			resume = resume.withEnvInArgs()
			resume.Args = TmuxAttachOrCreateArgs(program, tmux, resume.Args)
		}
		return resume, nil
	}
	resume = resume.withEnvInArgs()
	script := resume.Format()
	if tmux.Name != "" {
		script = tmuxAttachOrRunScript(tmux, resume)
	}
	if sess.Cwd != "" {
		script = "cd " + shellQuote(sess.Cwd) + " && " + script
	}
	return HarnessCommand{Args: []string{"ssh", "-t", host.SSH, `exec "$SHELL" -lic ` + shellQuote(script)}}, nil
}

func owningRemoteHost(ctx context.Context, sshRunner SSHRunner, cfg Config, sess Session) (HostConfig, bool, error) {
	host, isRemote, err := IsRemoteSessionHost(ctx, sshRunner, cfg, sess.Host, "")
	if err != nil {
		var unconfigured unconfiguredHostError
		if !isRemote && (errors.As(err, &unconfigured) || fileExists(sess.Transcript)) {
			return HostConfig{}, false, nil
		}
		return HostConfig{}, false, fmt.Errorf("host %q unreachable: %w", sess.Host, err)
	}
	return host, isRemote, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func ActivitySummary(ctx context.Context, sess Session, transcript string) string {
	if stored := strings.TrimSpace(sess.Summary); stored != "" && stored != placeholderSummary {
		return RedactSecrets(stored)
	}
	if transcript == "" {
		return ""
	}
	data, err := os.ReadFile(transcript)
	if err != nil {
		return ""
	}
	result, err := LocalSummarizer{}.Summarize(ctx, SummarizeRequest{Harness: sess.Harness, TranscriptSlice: string(data)})
	if err != nil {
		return ""
	}
	return RedactSecrets(result.Summary)
}
