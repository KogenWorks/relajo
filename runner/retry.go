package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrJobNotFailed = errors.New("only a failed job can be retried")

func RetryJob(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, id string) (Job, error) {
	if _, err := store.ReapExpiredLeases(ctx); err != nil {
		return Job{}, err
	}
	failed, err := store.GetJob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, fmt.Errorf("job %q not found: %w", id, err)
	}
	if err != nil {
		return Job{}, err
	}
	synced := []Job{failed}
	problems, err := SyncRemoteJobs(ctx, store, cfg, sshRunner, synced)
	if err != nil {
		return Job{}, err
	}
	failed = synced[0]
	if failed.Status != JobStatusFailed {
		return Job{}, fmt.Errorf("%w: got status %q, want %q %s", ErrJobNotFailed, failed.Status, JobStatusFailed, strings.Join(problems, " "))
	}

	params := AddJobParams{
		Namespace:         failed.Namespace,
		Capability:        failed.Capability,
		Command:           failed.Command,
		Cwd:               failed.Cwd,
		Host:              failed.Host,
		AttachmentsDir:    failed.AttachmentsDir,
		Checks:            failed.Checks,
		Env:               failed.Env,
		Timeout:           failed.Timeout,
		Idempotent:        failed.Idempotent,
		ParentSessionID:   failed.ParentSessionID,
		Tier:              failed.Tier,
		Depth:             failed.Depth,
		WarnDepthExceeded: failed.WarnDepthExceeded,
	}
	if failed.Host == "" {
		params.SessionID = failed.SessionID
	} else {
		host, ok := cfg.Hosts[failed.Host]
		if !ok || host.SSH == "" {
			return Job{}, fmt.Errorf("host %q is not configured with ssh in %s", failed.Host, cfg.Path)
		}
		host.Name = failed.Host
		if params.ID, err = retryRemoteJob(ctx, sshRunner, host, id); err != nil {
			return Job{}, err
		}
	}
	return store.AddJob(ctx, params)
}
