package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type SSHRunner interface {
	RunSSH(ctx context.Context, destination string, args []string, stdin io.Reader) ([]byte, error)
}

type ExecSSHRunner struct{}

func (ExecSSHRunner) RunSSH(ctx context.Context, destination string, args []string, stdin io.Reader) (out []byte, err error) {
	remoteCmd := FormatRemoteCommand(args)
	options, err := sshMultiplexArgs()
	if err != nil {
		return nil, err
	}
	dir, err := sshControlDir()
	if err != nil {
		return nil, err
	}
	if !sshMasterRecent(dir, destination) {
		unlock, lockErr := lockSSHMaster(dir, destination)
		if lockErr != nil {
			return nil, lockErr
		}
		if sshMasterRecent(dir, destination) {
			if err := unlock(); err != nil {
				return nil, err
			}
		} else {
			defer func() { err = errors.Join(err, unlock()) }()
		}
	}
	cmd := exec.CommandContext(ctx, "ssh", append(options, destination, remoteCmd)...)
	cmd.Stdin = stdin
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return stdout.Bytes(), fmt.Errorf("ssh %s: %w: %s", destination, err, msg)
		}
		return stdout.Bytes(), fmt.Errorf("ssh %s: %w", destination, err)
	}
	if err := markSSHMaster(dir, destination); err != nil {
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

func FormatRemoteCommand(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = shellQuote(a)
	}
	return strings.Join(parts, " ")
}

func JobAttachmentsDir(dbPath, jobID string) string {
	return filepath.Join(filepath.Dir(dbPath), "attachments", jobID)
}

func PackAttachmentsTar(paths []string) ([]byte, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			return nil, fmt.Errorf("attach %s: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("attach %s: not a regular file", p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("attach %s: %w", p, err)
		}
		name := filepath.Base(p)
		if name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("attach %s: invalid filename", p)
		}
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ExtractAttachmentsTar(dir string, r io.Reader) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported attachment entry type %d for %q", hdr.Typeflag, hdr.Name)
		}
		name := filepath.Base(hdr.Name)
		if name == "" || name == "." || name == ".." {
			return fmt.Errorf("invalid attachment filename %q", hdr.Name)
		}
		dstPath := filepath.Join(dir, name)
		f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(f, tr)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func CopyLocalAttachments(dir string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			return fmt.Errorf("attach %s: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("attach %s: not a regular file", p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("attach %s: %w", p, err)
		}
		name := filepath.Base(p)
		if name == "" || name == "." || name == ".." {
			return fmt.Errorf("attach %s: invalid filename", p)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

type RemoteJobParams struct {
	Namespace  string
	Capability string
	Command    []string
	Cwd        string
	Idempotent bool
	Tier       string
	Depth      int
	SessionID  string
	Attach     []string
}

func DispatchRemoteJob(ctx context.Context, sshRunner SSHRunner, host HostConfig, p RemoteJobParams) (string, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	if host.SSH == "" {
		return "", fmt.Errorf("host %q has no ssh destination", host.Name)
	}
	args := []string{"rel"}
	if p.Namespace != "" {
		args = append(args, "--namespace", p.Namespace)
	}
	args = append(args, "job", "add", "--capability", p.Capability)
	if p.Cwd != "" {
		args = append(args, "--cwd", p.Cwd)
	}
	if p.Idempotent {
		args = append(args, "--idempotent")
	}
	if p.Tier != "" {
		args = append(args, "--tier", p.Tier)
	}
	if p.Depth > 0 {
		args = append(args, "--depth", strconv.Itoa(p.Depth))
	}
	if p.SessionID != "" {
		args = append(args, "--session", p.SessionID)
	}
	var stdin io.Reader
	if len(p.Attach) > 0 {
		tarData, err := PackAttachmentsTar(p.Attach)
		if err != nil {
			return "", err
		}
		stdin = bytes.NewReader(tarData)
		args = append(args, "--attach-tar")
	}
	args = append(args, "--")
	args = append(args, p.Command...)

	out, err := sshRunner.RunSSH(ctx, host.SSH, args, stdin)
	if err != nil {
		return "", err
	}
	return remoteJobID(host, out)
}

func remoteJobID(host HostConfig, out []byte) (string, error) {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	jobID := strings.TrimSpace(lines[len(lines)-1])
	if jobID == "" {
		return "", fmt.Errorf("host %q returned empty job id", host.Name)
	}
	return jobID, nil
}

func retryRemoteJob(ctx context.Context, sshRunner SSHRunner, host HostConfig, jobID string) (string, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, []string{"rel", "job", "retry", jobID}, nil)
	if err != nil {
		return "", err
	}
	return remoteJobID(host, out)
}

func StopRemoteJob(ctx context.Context, sshRunner SSHRunner, host HostConfig, jobID string) error {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	if host.SSH == "" {
		return fmt.Errorf("host %q has no ssh destination", host.Name)
	}
	_, err := sshRunner.RunSSH(ctx, host.SSH, []string{"rel", "job", "stop", jobID}, nil)
	return err
}

func StopJobAnywhere(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, id string) (Job, error) {
	if _, err := store.ReapExpiredLeases(ctx); err != nil {
		return Job{}, err
	}
	existing, err := store.GetJob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, fmt.Errorf("job %q not found", id)
	}
	if err != nil {
		return Job{}, err
	}
	if existing.Host != "" {
		host, ok := cfg.Hosts[existing.Host]
		if !ok || host.SSH == "" {
			return Job{}, fmt.Errorf("host %q is not configured with ssh", existing.Host)
		}
		if err := StopRemoteJob(ctx, sshRunner, host, id); err != nil {
			return Job{}, err
		}
	}
	return store.StopJob(ctx, id)
}

type RemoteJobState struct {
	ID         string
	Status     string
	HasExit    bool
	ExitCode   int
	Result     string
	SessionID  string
	WaitReason string
}

func PollRemoteHostJobs(ctx context.Context, sshRunner SSHRunner, host HostConfig) (map[string]RemoteJobState, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	if host.SSH == "" {
		return nil, fmt.Errorf("host %q has no ssh destination", host.Name)
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, []string{"rel", "--jsonl", "job", "list", "--limit", "0"}, nil)
	if err != nil {
		return nil, err
	}
	return ParseRemoteJobListJSONL(out), nil
}

func remoteJobStateChanged(job Job, state RemoteJobState) bool {
	return state.Status != job.Status ||
		(state.SessionID != "" && state.SessionID != job.SessionID) ||
		state.Result != job.Result ||
		state.WaitReason != job.WaitReason ||
		state.HasExit != job.ExitCode.Valid ||
		(state.HasExit && int64(state.ExitCode) != job.ExitCode.Int64)
}

func holdUnreachableJob(ctx context.Context, store *Store, job Job, pollErr error) (Job, error) {
	if job.Status != JobStatusRunning {
		return job, nil
	}
	reason := fmt.Sprintf("host %q is unreachable: %v", job.Host, pollErr)
	if err := store.markRunningJobUnreachable(ctx, job.ID, reason); err != nil {
		return job, err
	}
	return store.GetJob(ctx, job.ID)
}

func SyncRemoteJobs(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, jobs []Job) ([]string, error) {
	states := map[string]map[string]RemoteJobState{}
	pollErrs := map[string]error{}
	var problems []string
	for i, job := range jobs {
		if job.Host == "" || jobEnded(job) {
			continue
		}
		if _, polled := states[job.Host]; !polled {
			states[job.Host] = nil
			host, ok := cfg.Hosts[job.Host]
			if !ok || host.SSH == "" {
				continue
			}
			found, err := PollRemoteHostJobs(ctx, sshRunner, host)
			if err != nil {
				problems = append(problems, "remote_poll_error="+err.Error())
				pollErrs[job.Host] = err
			}
			states[job.Host] = found
		}
		if pollErr := pollErrs[job.Host]; pollErr != nil {
			held, err := holdUnreachableJob(ctx, store, job, pollErr)
			if err != nil {
				return problems, err
			}
			jobs[i] = held
			continue
		}
		state, ok := states[job.Host][job.ID]
		if !ok || !remoteJobStateChanged(job, state) {
			continue
		}
		if err := store.UpdateRemoteJob(ctx, job.ID, state); err != nil {
			return problems, err
		}
		updated, err := store.GetJob(ctx, job.ID)
		if err != nil {
			return problems, err
		}
		jobs[i] = updated
	}
	return problems, nil
}

func ParseRemoteJobListJSONL(data []byte) map[string]RemoteJobState {
	states := map[string]RemoteJobState{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var f Finding
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			continue
		}
		if f.Path == "" || f.Level != LevelNote {
			continue
		}
		state := ParseJobListMessage(f.Message)
		if state.Status == "" {
			continue
		}
		state.ID = f.Path
		states[f.Path] = state
	}
	return states
}

func ParseJobListMessage(msg string) (state RemoteJobState) {
	i := 0
	n := len(msg)
	for i < n {
		for i < n && msg[i] == ' ' {
			i++
		}
		if i >= n {
			break
		}
		eq := strings.IndexByte(msg[i:], '=')
		if eq < 0 {
			break
		}
		key := msg[i : i+eq]
		i += eq + 1
		var val string
		if i < n && msg[i] == '"' {
			end := i + 1
			escaped := false
			for end < n {
				c := msg[end]
				if escaped {
					escaped = false
					end++
					continue
				}
				if c == '\\' {
					escaped = true
					end++
					continue
				}
				if c == '"' {
					end++
					break
				}
				end++
			}
			raw := msg[i:end]
			if unquoted, err := strconv.Unquote(raw); err == nil {
				val = unquoted
			} else {
				val = raw
			}
			i = end
		} else {
			sp := strings.IndexByte(msg[i:], ' ')
			if sp < 0 {
				val = msg[i:]
				i = n
			} else {
				val = msg[i : i+sp]
				i += sp + 1
			}
		}
		switch key {
		case "status":
			state.Status = val
		case "exit_code":
			if code, err := strconv.Atoi(val); err == nil {
				state.HasExit = true
				state.ExitCode = code
			}
		case "result":
			state.Result = val
		case "session_id":
			state.SessionID = val
		case "reason":
			state.WaitReason = val
		}
	}
	return state
}
