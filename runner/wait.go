package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	waitPollInterval       = 250 * time.Millisecond
	waitRemotePollInterval = 5 * time.Second
	waitTimeoutMargin      = time.Minute
	claudeSessionEnvKey    = "CLAUDE_CODE_SESSION_ID"
)

type JobWait struct {
	Store   *Store
	Config  Config
	IDs     []string
	Any     bool
	Timeout time.Duration
}

func DefaultWaitTimeout(ctx context.Context, store *Store, cfg Config, lookupEnv func(string) (string, bool)) (time.Duration, error) {
	var caller Session
	id, _ := lookupEnv("RELAJO_SESSION")
	if id == "" {
		if id, _ = lookupEnv(claudeSessionEnvKey); id != "" {
			caller.Harness = HarnessClaude
		}
	}
	if id != "" {
		known, err := store.GetSession(ctx, id)
		switch {
		case err == nil:
			caller = known
		case !errors.Is(err, sql.ErrNoRows):
			return 0, err
		}
	}
	return max(EffectiveCacheTTL(cfg, caller)-waitTimeoutMargin, 0), nil
}

func (w JobWait) Run(ctx context.Context) (string, error) {
	remote := Server{Store: w.Store, Config: w.Config, RemotePollInterval: waitRemotePollInterval}
	deadline := time.NewTimer(w.Timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(waitPollInterval)
	defer ticker.Stop()
	timedOut := false
	for {
		if _, err := w.Store.ReapExpiredLeases(ctx); err != nil {
			return "", err
		}
		if err := remote.PollRemoteHosts(ctx); err != nil {
			return "", err
		}
		jobs, err := w.Store.getJobs(ctx, w.IDs)
		if err != nil {
			return "", err
		}
		var lines, pending []string
		for _, job := range jobs {
			lines = append(lines, describeCompactJob(job))
			if !jobEnded(job) {
				pending = append(pending, job.ID)
			}
		}
		ended := len(jobs) - len(pending)
		if len(pending) == 0 || (w.Any && ended > 0) {
			return strings.Join(lines, "\n"), nil
		}
		if timedOut {
			summary := fmt.Sprintf("timed out after %s: %d of %d jobs ended; still pending: %s",
				w.Timeout, ended, len(jobs), strings.Join(pending, " "))
			return strings.Join(append([]string{summary}, lines...), "\n"), nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			timedOut = true
		case <-ticker.C:
		}
	}
}

func (s *Store) getJobs(ctx context.Context, ids []string) ([]Job, error) {
	var jobs []Job
	var missing []error
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			continue
		}
		job, err := s.GetJob(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			missing = append(missing, fmt.Errorf("job %q not found", id))
			continue
		}
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, errors.Join(missing...)
}

func jobEnded(job Job) bool {
	return job.Status == JobStatusFinished || job.Status == JobStatusFailed
}

func compactJobHeader(job Job) string {
	text := fmt.Sprintf("job=%s status=%s", job.ID, job.Status)
	if job.Tier != "" {
		text += " tier=" + job.Tier
	}
	if job.Host != "" {
		text += " host=" + job.Host
	}
	if job.ExitCode.Valid {
		text += fmt.Sprintf(" exit_code=%d", job.ExitCode.Int64)
	}
	if job.Status == JobStatusQueued && job.WaitReason != "" {
		text += fmt.Sprintf(" reason=%q", job.WaitReason)
	}
	return text
}

func describeCompactJob(job Job) string {
	text := compactJobHeader(job)
	if job.Result != "" {
		text += "\nresult:\n" + job.Result
	}
	return text
}
