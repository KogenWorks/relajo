package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

const (
	waitInitialBackoff     = 250 * time.Millisecond
	waitMaxBackoff         = 5 * time.Second
	waitSignalInitialDelay = time.Millisecond
	waitSignalMaxDelay     = 50 * time.Millisecond
	waitTimeoutMargin      = time.Minute
	claudeSessionEnvKey    = "CLAUDE_CODE_SESSION_ID"
)

var (
	ErrJobFailed      = errors.New("job failed")
	ErrWaitTimedOut   = errors.New("wait timed out")
	ErrJobUnreachable = errors.New("job unreachable")
)

type JobWait struct {
	Store     *Store
	Config    Config
	SSHRunner SSHRunner
	IDs       []string
	Any       bool
	Timeout   time.Duration
	Full      bool
	OnEnd     func(report string) error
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
	deadline := time.NewTimer(w.Timeout)
	defer deadline.Stop()
	backoff := waitInitialBackoff
	backoffTimer := time.NewTimer(backoff)
	defer backoffTimer.Stop()
	signalDelay := waitSignalInitialDelay
	signalTimer := time.NewTimer(signalDelay)
	defer signalTimer.Stop()
	hasWakeFile := w.Store.wakePath() != ""
	timedOut := false
	pollRemoteDue := true
	reported := map[string]bool{}
	for {
		changed := w.Store.JobChanged()
		wakeToken := w.Store.readWakeToken()
		jobs, err := w.Store.getJobs(ctx, w.IDs)
		if err != nil {
			return "", err
		}
		if pollRemoteDue {
			if _, err := SyncRemoteJobs(ctx, w.Store, w.Config, w.SSHRunner, jobs); err != nil {
				return "", err
			}
			pollRemoteDue = false
		}
		var lines, pending []string
		unreachable := 0
		streaming := w.OnEnd != nil && !w.Any && len(jobs) > 1
		for _, job := range jobs {
			if !jobEnded(job) {
				pending = append(pending, job.ID)
			}
			if job.Status == JobStatusUnreachable {
				unreachable++
			}
			if reported[job.ID] {
				continue
			}
			line, err := describeCompactJob(w.Store.Path, job, w.Full)
			if err != nil {
				return "", err
			}
			if streaming && jobEnded(job) {
				if err := w.OnEnd(line); err != nil {
					return "", err
				}
				reported[job.ID] = true
				continue
			}
			lines = append(lines, line)
		}
		ended := len(jobs) - len(pending)
		if len(pending) == unreachable || (w.Any && ended > 0) {
			var runErr error
			if unreachable > 0 {
				runErr = ErrJobUnreachable
			}
			for _, job := range jobs {
				if job.Status == JobStatusFailed {
					runErr = ErrJobFailed
					break
				}
			}
			return strings.Join(lines, "\n"), runErr
		}
		if timedOut {
			summary := fmt.Sprintf("timed out after %s: %d of %d jobs ended; still pending: %s",
				w.Timeout, ended, len(jobs), strings.Join(pending, " "))
			return strings.Join(append([]string{summary}, lines...), "\n"), ErrWaitTimedOut
		}
		if !backoffTimer.Stop() {
			select {
			case <-backoffTimer.C:
			default:
			}
		}
		backoffTimer.Reset(backoff)
	waitLoop:
		for {
			var signalCh <-chan time.Time
			if hasWakeFile {
				signalCh = signalTimer.C
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-deadline.C:
				timedOut = true
				break waitLoop
			case <-changed:
				break waitLoop
			case <-backoffTimer.C:
				backoff = min(backoff*2, waitMaxBackoff)
				pollRemoteDue = true
				break waitLoop
			case <-signalCh:
				signalDelay = min(signalDelay*2, waitSignalMaxDelay)
				signalTimer.Reset(signalDelay)
				if w.Store.readWakeToken() != wakeToken {
					break waitLoop
				}
			}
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

func (job Job) PendingReason() string {
	if job.Status == JobStatusQueued || job.Status == JobStatusUnreachable {
		return job.WaitReason
	}
	return ""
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
	if reason := job.PendingReason(); reason != "" {
		text += fmt.Sprintf(" reason=%q", reason)
	}
	return text
}

func jobOutputPathFields(dbPath string, job Job, resultTruncated bool) string {
	if dbPath == "" || !jobEnded(job) {
		return ""
	}
	var fields string
	answerPath := JobAnswerPath(dbPath, job.ID)
	if _, err := os.Stat(answerPath); err == nil && resultTruncated {
		fields += " answer_path=" + answerPath
	}
	errorPath := JobErrorPath(dbPath, job.ID)
	if info, err := os.Stat(errorPath); err == nil && info.Size() > 0 {
		fields += " error_path=" + errorPath
	}
	return fields
}

func appendFormattedJobResult(text, dbPath string, job Job, full bool) (string, error) {
	var preview, path string
	var truncated bool
	if job.Result != "" {
		var err error
		preview, truncated, path, err = FormatJobResult(dbPath, job.ID, job.Result, full)
		if err != nil {
			return "", err
		}
	}
	text += jobOutputPathFields(dbPath, job, truncated)
	if job.Result != "" {
		text += "\nresult:\n" + preview
		if truncated {
			text += fmt.Sprintf("\nresult_truncated=true result_bytes=%d", len(job.Result))
			if path != "" {
				text += " result_path=" + path
			}
		} else if path != "" {
			text += "\nresult_path=" + path
		}
	}
	if !full {
		text, _ = TruncateRunes(text, MaxJobSummaryRunes)
	}
	return text, nil
}

func describeCompactJob(dbPath string, job Job, full bool) (string, error) {
	return appendFormattedJobResult(compactJobHeader(job), dbPath, job, full)
}
