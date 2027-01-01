package runner

import (
	"context"
	"errors"
)

var errWALCheckpointBlocked = errors.New("wal checkpoint blocked by another database connection")

func (s *Store) FencePreBootJobs(ctx context.Context) (int, error) {
	bootID, err := BootSessionID()
	if err != nil {
		return 0, err
	}
	stale, err := s.runningLocalJobs(ctx, `boot_id != '' AND boot_id != ?`, bootID)
	if err != nil {
		return 0, err
	}
	now := s.nowUnix()
	for fenced, j := range stale {
		if err := s.releaseLostJob(ctx, j, "host rebooted while the job was running", now); err != nil {
			return fenced, err
		}
	}
	return len(stale), nil
}

func (s *Store) ResetDeadSessions(ctx context.Context, host string) (int, error) {
	bootedAt, err := hostBootTime()
	if err != nil {
		return 0, err
	}
	working, err := s.querySessions(ctx, `
		SELECT `+sessionColumns+` FROM sessions
		WHERE host IN (?, '') AND state != ? AND (state = ? OR runtime_state IN (?, ?, ?))`,
		host, StateStuck, StateWorking, RuntimeBusy, RuntimeStarting, RuntimeCompacting,
	)
	if err != nil {
		return 0, err
	}
	reset := 0
	for _, sess := range working {
		lastSeen := max(sess.LastActivityAt, sess.LastEntryAt, sess.StartedAt, sess.CreatedAt)
		if lastSeen >= bootedAt && !SessionProcessExited(sess) {
			continue
		}
		runtimeState := RuntimeDead
		if sess.ExitedAt.Valid {
			runtimeState = RuntimeEnded
		}
		err := s.withSQLiteRetry(ctx, func() error {
			_, execErr := s.DB.ExecContext(ctx, `
				UPDATE sessions
				SET state = CASE WHEN state IN (?, '') THEN ? ELSE state END, runtime_state = ?, updated_at = ?
				WHERE id = ?`,
				StateWorking, StateIdle, runtimeState, s.nowUnix(), sess.ID,
			)
			return execErr
		})
		if err != nil {
			return reset, err
		}
		reset++
	}
	return reset, nil
}

func (s *Store) CheckpointWAL(ctx context.Context) error {
	var blocked, logFrames, checkpointedFrames int
	err := s.DB.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&blocked, &logFrames, &checkpointedFrames)
	if err != nil {
		return err
	}
	if blocked != 0 {
		return errWALCheckpointBlocked
	}
	return nil
}

func inactiveWhenGone(sess Session, state string) string {
	if state == StateWorking && (sess.RuntimeState == RuntimeDead || sess.RuntimeState == RuntimeEnded) {
		return StateIdle
	}
	return state
}

func (s *Server) recoverAtStartup(ctx context.Context) error {
	fenced, err := s.Store.FencePreBootJobs(ctx)
	if err != nil {
		return err
	}
	if fenced > 0 {
		s.logf("fenced %d jobs from a previous boot", fenced)
	}
	dead, err := s.Store.ReapDeadLocalJobs(ctx)
	if err != nil {
		return err
	}
	if dead > 0 {
		s.logf("reaped %d jobs whose process is no longer running", dead)
	}
	if _, err := s.Store.ReapExpiredLeases(ctx); err != nil {
		return err
	}
	reset, err := s.Store.ResetDeadSessions(ctx, s.localHost())
	if err != nil {
		return err
	}
	if reset > 0 {
		s.logf("reset %d sessions whose process is gone", reset)
	}
	err = s.Store.CheckpointWAL(ctx)
	if errors.Is(err, errWALCheckpointBlocked) || IsSQLiteBusyError(err) {
		s.logf("startup: %v", err)
		return nil
	}
	return err
}
