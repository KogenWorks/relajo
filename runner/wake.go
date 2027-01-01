package runner

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

const (
	wakeResultDelivered = "delivered"
	wakeResultDeferred  = "deferred"
	wakeResultFailed    = "failed"

	sessionWorkingReason = "session is working"

	firstWakeRetryDelay = time.Second
	maxWakeRetryDelay   = time.Minute
)

type peerWaker struct {
	store        *Store
	cfg          Config
	runner       ResumeRunner
	adapter      LiveWakeAdapter
	logger       *log.Logger
	now          time.Time
	announceBusy bool
}

func newPeerWaker(store *Store, cfg Config, wr ResumeRunner, adapter LiveWakeAdapter, logger *log.Logger, now time.Time) peerWaker {
	if wr == nil {
		wr = ExecResumeRunner{}
	}
	if adapter == nil {
		adapter = UnixSocketAdapter{}
	}
	if logger == nil {
		logger = log.Default()
	}
	return peerWaker{store: store, cfg: cfg, runner: wr, adapter: adapter, logger: logger, now: now, announceBusy: true}
}

func SelectWakeTransport(sess Session, adapter LiveWakeAdapter, cacheExpired bool) string {
	nativeLive := sess.Kind == KindInteractive && adapter != nil && adapter.SupportsNativeLive(sess.Harness)
	switch {
	case nativeLive && (sess.Harness == HarnessCodex || !cacheExpired):
		return WakeTransportNativeLive
	case sess.Harness == HarnessCodex:
		return WakeTransportCodexQueue
	case sess.Harness == HarnessClaude && sess.PeerSocket != "" && !IsBypassPermissionMode(sess.PermissionMode):
		return WakeTransportPeerSocket
	}
	return headlessTransport(cacheExpired)
}

func headlessTransport(cacheExpired bool) string {
	if cacheExpired {
		return WakeTransportFreshStart
	}
	return WakeTransportResume
}

func WakeSessionWithAdapter(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, adapter LiveWakeAdapter, sess Session, msg Message, now time.Time) (WakeResult, error) {
	return newPeerWaker(store, cfg, wr, adapter, nil, now).wake(ctx, sess, msg)
}

func (w peerWaker) wake(ctx context.Context, sess Session, msg Message) (WakeResult, error) {
	gone, _ := SessionCacheGone(sess, w.now)
	switch transport := SelectWakeTransport(sess, w.adapter, gone); transport {
	case WakeTransportNativeLive:
		return w.attempt(ctx, sess, msg, transport, func(payload string) error {
			return w.countedWake(ctx, sess, w.adapter.SendNativeLive(ctx, sess, payload))
		})
	case WakeTransportCodexQueue:
		return w.attempt(ctx, sess, msg, transport, func(payload string) error {
			hc, err := buildCodexQueueCommand(sess.ID, payload)
			if err != nil {
				return err
			}
			return w.countedWake(ctx, sess, w.runner.RunResume(ctx, hc))
		})
	case WakeTransportPeerSocket:
		result, err := w.attempt(ctx, sess, msg, transport, func(payload string) error {
			return w.countedWake(ctx, sess, w.adapter.SendPeerSocket(ctx, sess, payload))
		})
		if !errors.Is(err, ErrPeerSocketUnreachable) {
			return result, err
		}
		return w.wakeHeadless(ctx, sess, msg, headlessTransport(gone))
	default:
		return w.wakeHeadless(ctx, sess, msg, transport)
	}
}

func (w peerWaker) wakeHeadless(ctx context.Context, sess Session, msg Message, transport string) (WakeResult, error) {
	reason, err := w.busyReason(ctx, sess)
	if err != nil {
		return w.attempt(ctx, sess, msg, transport, func(string) error { return err })
	}
	if reason != "" {
		if w.announceBusy {
			w.logAttempt(sess, msg, transport)
			w.recordOutcome(ctx, sess, msg, transport, wakeResultDeferred, reason)
		}
		return WakeResult{Transport: transport, Reason: reason}, nil
	}
	return w.attempt(ctx, sess, msg, transport, func(payload string) error {
		return launchWake(ctx, w.store, w.cfg, w.runner, sess, payload, transport, w.now)
	})
}

func (w peerWaker) wouldOnlyDefer(ctx context.Context, sess Session) bool {
	gone, _ := SessionCacheGone(sess, w.now)
	switch SelectWakeTransport(sess, w.adapter, gone) {
	case WakeTransportResume, WakeTransportFreshStart:
		reason, err := w.busyReason(ctx, sess)
		return err == nil && reason != ""
	}
	return false
}

func (w peerWaker) busyReason(ctx context.Context, sess Session) (string, error) {
	if sess.Harness == HarnessAgy {
		state, served, err := readAgyRunState(ctx, sess.ID)
		if err != nil {
			return "", err
		}
		if served {
			if state == agyRunStateIdle {
				return "", nil
			}
			return "antigravity run state is " + state, nil
		}
	}
	var busy bool
	switch sess.RuntimeState {
	case "", RuntimeCompacting:
		busy = transcriptSaysWorking(sess, w.now)
	case RuntimeBusy:
		busy = !SessionProcessExited(sess)
	}
	if busy {
		return sessionWorkingReason, nil
	}
	return "", nil
}

func transcriptSaysWorking(sess Session, now time.Time) bool {
	state := sess.State
	if sess.Transcript != "" {
		if sum, err := ParseTranscript(sess.Harness, sess.Transcript, now, sess.StuckClearedCount, sess.State == StateStuck); err == nil {
			state = sum.State
		}
	}
	return state == StateWorking
}

func (w peerWaker) countedWake(ctx context.Context, sess Session, sendErr error) error {
	if sendErr == nil {
		_ = w.store.IncrementSessionWakeup(context.WithoutCancel(ctx), sess.ID)
	}
	return sendErr
}

func (w peerWaker) attempt(ctx context.Context, sess Session, msg Message, transport string, send func(payload string) error) (WakeResult, error) {
	w.logAttempt(sess, msg, transport)
	payload, err := wakePayload(w.store, msg)
	if err == nil {
		err = send(payload)
	}
	if err != nil {
		w.recordOutcome(ctx, sess, msg, transport, wakeResultFailed, err.Error())
		return WakeResult{Transport: transport, Reason: err.Error(), failedAttempt: true}, err
	}
	err = w.store.MarkMessageDelivered(context.WithoutCancel(ctx), msg.ID)
	w.recordOutcome(ctx, sess, msg, transport, wakeResultDelivered, "")
	return WakeResult{Transport: transport, Delivered: true}, err
}

func (w peerWaker) logAttempt(sess Session, msg Message, transport string) {
	w.logger.Printf("wake attempt message=%s session=%s transport=%s", msg.ID, sess.ID, transport)
}

func (w peerWaker) recordOutcome(ctx context.Context, sess Session, msg Message, transport, result, reason string) {
	line := fmt.Sprintf("wake outcome message=%s session=%s transport=%s result=%s", msg.ID, sess.ID, transport, result)
	reason = singleLinePreview(reason, logPreviewRunes)
	if reason != "" {
		line += " reason=" + reason
	}
	w.logger.Print(line)
	_, err := w.store.RecordEvent(context.WithoutCancel(ctx), Event{
		Namespace: sess.Namespace,
		SessionID: sess.ID,
		Harness:   sess.Harness,
		Kind:      EventWakeDecision,
		Reason:    transport + " " + result,
		Detail:    map[string]any{"message_id": msg.ID, "transport": transport, "result": result, "reason": reason},
		CreatedAt: w.now.Unix(),
	})
	if err != nil {
		w.logger.Printf("record wake event: %v", err)
	}
}

func wakePayload(store *Store, msg Message) (string, error) {
	body, err := injectedMessageBody(store.Path, msg)
	if err != nil {
		return "", err
	}
	msg.Body = body
	return FormatWakePayload(msg), nil
}

func launchWake(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, sess Session, payload, transport string, now time.Time) error {
	if transport == WakeTransportFreshStart {
		return launchContinuation(ctx, store, cfg, wr, sess, payload, now)
	}
	hc, err := BuildResumeCommand(cfg, sess, payload, "")
	if err != nil {
		return err
	}
	if err := wr.RunResume(ctx, hc); err != nil {
		return err
	}
	_ = store.IncrementSessionWakeup(context.WithoutCancel(ctx), sess.ID)
	return nil
}

func launchContinuation(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, sess Session, payload string, now time.Time) error {
	firstPrompt := sess.FirstPrompt
	if firstPrompt == "" && sess.Transcript != "" {
		if sum, err := ParseTranscript(sess.Harness, sess.Transcript, now, 0, false); err == nil {
			firstPrompt = sum.FirstPrompt
		}
	}
	prompt := fmt.Sprintf(
		"Previous session %s cache expired. Continuing in a fresh session.\nFirst prompt: %s\nDirectory: %s\nOld transcript: %s\nMessage: %s",
		sess.ID, firstPrompt, sess.Cwd, sess.Transcript, payload,
	)
	hc, err := BuildStartCommand(sess.Harness, sess.Model, "", prompt, "", cfg)
	if err != nil {
		return err
	}
	hc.Dir = sess.Cwd
	if err := wr.RunResume(ctx, hc); err != nil {
		return err
	}
	if hc.Session != "" {
		recordCtx := context.WithoutCancel(ctx)
		_ = store.UpsertSession(recordCtx, Session{
			ID:          hc.Session,
			Namespace:   sess.Namespace,
			Harness:     sess.Harness,
			Host:        sess.Host,
			Cwd:         sess.Cwd,
			Model:       sess.Model,
			Kind:        sess.Kind,
			ForkedFrom:  sess.ID,
			StartedAt:   now.Unix(),
			FirstPrompt: firstPrompt,
		})
		_ = store.SetSessionSupersededBy(recordCtx, sess.ID, hc.Session)
	}
	return nil
}

type wakeClaim struct {
	pid       int
	startTime string
}

func ownWakeClaim() wakeClaim {
	pid := os.Getpid()
	startTime, err := ProcessStartTime(pid)
	if err != nil {
		startTime = ""
	}
	return wakeClaim{pid: pid, startTime: startTime}
}

func (w peerWaker) wakeClaimed(ctx context.Context, sess Session, msg Message, claim wakeClaim) (WakeResult, error) {
	result, err := w.wake(ctx, sess, msg)
	return result, errors.Join(err, w.store.releaseMessageWake(context.WithoutCancel(ctx), msg.ID, claim, result.failedAttempt))
}

func (s *Store) claimMessageWake(ctx context.Context, messageID string, claim wakeClaim) (bool, error) {
	var holder wakeClaim
	err := s.DB.QueryRowContext(ctx, `SELECT wake_claim_pid, wake_claim_start FROM messages WHERE id = ?`, messageID).
		Scan(&holder.pid, &holder.startTime)
	if err != nil {
		return false, err
	}
	if holder.pid != 0 && !processExited(holder.pid, holder.startTime) {
		return false, nil
	}
	res, err := s.DB.ExecContext(ctx, `
		UPDATE messages SET wake_claim_pid = ?, wake_claim_start = ?
		WHERE id = ? AND delivered_at IS NULL AND wake_claim_pid = ? AND wake_claim_start = ?`,
		claim.pid, claim.startTime, messageID, holder.pid, holder.startTime,
	)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected == 1, err
}

func (s *Store) releaseMessageWake(ctx context.Context, messageID string, claim wakeClaim, failed bool) error {
	return s.withSQLiteRetry(ctx, func() error {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if failed {
			var failures int
			if err := tx.QueryRowContext(ctx, `SELECT wake_failures FROM messages WHERE id = ?`, messageID).Scan(&failures); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE messages SET wake_failures = ?, wake_retry_at_ms = ? WHERE id = ?`,
				failures+1, s.nowTime().Add(wakeRetryDelay(failures)).UnixMilli(), messageID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE messages SET wake_claim_pid = 0, wake_claim_start = ''
			WHERE id = ? AND wake_claim_pid = ? AND wake_claim_start = ?`,
			messageID, claim.pid, claim.startTime,
		); err != nil {
			return err
		}
		return tx.Commit()
	})
}

func wakeRetryDelay(earlierFailures int) time.Duration {
	delay := firstWakeRetryDelay
	for range earlierFailures {
		if delay >= maxWakeRetryDelay {
			break
		}
		delay *= 2
	}
	return min(delay, maxWakeRetryDelay)
}

func (s *Store) listMessagesDueForWake(ctx context.Context) (out []Message, err error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+messageColumns+`
		FROM messages
		WHERE wake = 1 AND delivered_at IS NULL AND needs_owner = 0 AND wake_retry_at_ms <= ?
		ORDER BY created_at ASC, rowid ASC`, s.nowTime().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
