package runner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

var ErrNoSessionElsewhere = errors.New("no other host to search for the session")

func FindSession(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, target string) (Session, error) {
	target, err := store.ResolveAlias(ctx, target)
	if err != nil {
		return Session{}, err
	}
	sess, err := store.GetSession(ctx, target)
	if !errors.Is(err, sql.ErrNoRows) {
		return sess, err
	}
	sess, _, err = resolveTargetAcrossHosts(ctx, store, cfg, sshRunner, target)
	return sess, err
}

func resolveTargetAcrossHosts(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, target string) (Session, string, error) {
	target, err := store.ResolveAlias(ctx, target)
	if err != nil {
		return Session{}, "", err
	}
	sess, jobID, localErr := store.ResolveSessionTarget(ctx, target)
	if localErr == nil || target == "" {
		return sess, jobID, localErr
	}
	sess, jobID, err = findSessionElsewhere(ctx, store, cfg, sshRunner, target)
	if errors.Is(err, ErrNoSessionElsewhere) {
		return Session{}, "", localErr
	}
	return sess, jobID, err
}

func findSessionElsewhere(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, target string) (Session, string, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	job, err := store.GetJob(ctx, target)
	if err == nil {
		return remoteJobSession(ctx, store, cfg, sshRunner, job)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Session{}, "", err
	}
	sess, jobID, err := store.remoteJobForSession(ctx, target)
	if !errors.Is(err, sql.ErrNoRows) {
		return sess, jobID, err
	}
	sess, err = store.cachedSessionHost(ctx, target)
	if err == nil && cfg.Hosts[sess.Host].SSH != "" {
		return sess, "", nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Session{}, "", err
	}
	sess, err = probeHostsForSession(ctx, cfg, sshRunner, target)
	if err != nil {
		return Session{}, "", err
	}
	return sess, "", store.cacheSessionHost(ctx, sess)
}

func remoteJobSession(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, job Job) (Session, string, error) {
	if job.Host == "" {
		return Session{}, "", ErrNoSessionElsewhere
	}
	sessionID := job.SessionID
	if sessionID == "" {
		host, ok := cfg.Hosts[job.Host]
		if !ok || host.SSH == "" {
			return Session{}, "", fmt.Errorf("host %q is not configured with ssh", job.Host)
		}
		pollCtx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
		defer cancel()
		states, err := PollRemoteHostJobs(pollCtx, sshRunner, host)
		if err != nil {
			return Session{}, "", fmt.Errorf("host %q unreachable: %w", job.Host, err)
		}
		sessionID = states[job.ID].SessionID
		if sessionID == "" {
			return Session{}, "", fmt.Errorf("job %q on host %q has no session yet", job.ID, job.Host)
		}
		if err := store.SetJobSessionID(ctx, job.ID, sessionID); err != nil {
			return Session{}, "", err
		}
	}
	return Session{ID: sessionID, Host: job.Host, Namespace: job.Namespace, JobID: job.ID}, job.ID, nil
}

func probeHostsForSession(ctx context.Context, cfg Config, sshRunner SSHRunner, id string) (Session, error) {
	searched := false
	var unreachable []error
	for _, alias := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		destination := cfg.Hosts[alias].SSH
		if destination == "" {
			continue
		}
		searched = true
		row, found, err := probeHostForSession(ctx, sshRunner, destination, id)
		if err != nil {
			unreachable = append(unreachable, fmt.Errorf("host %q unreachable: %w", alias, err))
			continue
		}
		if found {
			return Session{ID: id, Host: alias, Namespace: row.Namespace, Harness: row.Harness}, nil
		}
	}
	if !searched {
		return Session{}, ErrNoSessionElsewhere
	}
	subject := fmt.Sprintf("session %q", id)
	if IsAliasName(id) {
		subject = fmt.Sprintf("unknown alias %q: session", id)
	}
	if len(unreachable) > 0 {
		return Session{}, fmt.Errorf("%s not found on any reachable host: %w", subject, errors.Join(unreachable...))
	}
	return Session{}, fmt.Errorf("%s not found on this machine or any configured host", subject)
}

func probeHostForSession(ctx context.Context, sshRunner SSHRunner, destination, id string) (CatalogRow, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	out, err := sshRunner.RunSSH(ctx, destination, []string{"rel", "sessions", "export", "--id", id}, nil)
	if err != nil {
		return CatalogRow{}, false, err
	}
	var rows []CatalogRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return CatalogRow{}, false, fmt.Errorf("parse session lookup: %w", err)
	}
	for _, row := range rows {
		if row.ID == id {
			return row, true, nil
		}
	}
	return CatalogRow{}, false, nil
}
