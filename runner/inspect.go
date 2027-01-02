package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	SSHProgram           = "ssh"
	placeholderSummary   = "Session activity recorded."
	remoteInspectTimeout = 15 * time.Second
)

func InspectOnOwningHost(ctx context.Context, store *Store, sshRunner SSHRunner, cfg Config, sess Session, relArgs []string) ([]byte, bool, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, store, sshRunner, cfg, sess)
	if err != nil || !isRemote {
		return nil, false, err
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, append([]string{"rel"}, relArgs...), nil)
	if err != nil {
		return nil, false, fmt.Errorf("host %q unreachable: %w", host.Name, errors.Join(ctx.Err(), err))
	}
	return out, true, nil
}

func ResumeOnOwningHost(ctx context.Context, store *Store, sshRunner SSHRunner, cfg Config, sess Session, resume HarnessCommand) (HarnessCommand, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, store, sshRunner, cfg, sess)
	if err != nil {
		return HarnessCommand{}, err
	}
	if !isRemote {
		live, err := SessionLive(ctx, store, sshRunner, cfg, sess, resume)
		if err != nil || !live {
			return resume, err
		}
		resume.Args = []string{"/bin/sh", "-c", attachOrRunScript(sess.Harness, resume.Session, RefuseRestart(resume))}
		resume.Env = nil
		resume.Shown = shownAttach
		return resume, nil
	}
	attaching := overSSH(host, sess.Cwd, "exec /bin/sh -c "+shellQuote(attachOrRunScript(sess.Harness, resume.Session, resume)))
	attaching.Shown = cmp.Or(resume.Shown, overSSH(host, sess.Cwd, resume.withEnvInArgs().Format()).Format())
	return attaching, nil
}

func overSSH(host HostConfig, cwd, script string) HarnessCommand {
	if cwd != "" {
		script = "cd " + shellQuote(cwd) + " && " + script
	}
	return HarnessCommand{Args: []string{
		SSHProgram, "-t", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3",
		host.SSH, `exec "$SHELL" -lic ` + shellQuote(script),
	}}
}

func owningRemoteHost(ctx context.Context, store *Store, sshRunner SSHRunner, cfg Config, sess Session) (HostConfig, bool, error) {
	host, isRemote, err := IsRemoteSessionHost(ctx, store, sshRunner, cfg, sess.Host, "")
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
