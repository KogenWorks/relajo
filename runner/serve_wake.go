package runner

import (
	"context"
	"database/sql"
	"errors"
	"sync"
)

func (s *Server) ProcessMessageWakes(ctx context.Context, wg *sync.WaitGroup) error {
	messages, err := s.Store.listMessagesDueForWake(ctx)
	if err != nil {
		return err
	}
	waker := newPeerWaker(s.Store, s.Config, s.wakeRunner(), nil, s.Logger, s.Store.nowTime())
	waker.announceBusy = false
	seen := map[string]bool{}
	for _, msg := range messages {
		sess, err := s.Store.ResolveContinuation(ctx, msg.SessionID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if seen[sess.ID] {
			continue
		}
		seen[sess.ID] = true
		if s.isWaking(sess.ID) || waker.wouldOnlyDefer(ctx, sess) {
			continue
		}
		s.setWaking(sess.ID, true)
		run := func() {
			defer s.setWaking(sess.ID, false)
			s.wakeForMessage(ctx, waker, sess, msg)
		}
		if wg == nil {
			run()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			run()
		}()
	}
	return nil
}

func (s *Server) wakeForMessage(ctx context.Context, waker peerWaker, sess Session, msg Message) {
	claim := ownWakeClaim()
	claimed, err := s.Store.claimMessageWake(ctx, msg.ID, claim)
	if err != nil {
		s.logf("claim message wake: %v", err)
		return
	}
	if !claimed {
		return
	}
	result, err := waker.wakeClaimed(ctx, sess, msg, claim)
	if err != nil && (!result.failedAttempt || result.Delivered) {
		s.logf("message wake: %v", err)
	}
}

func (s *Server) isWaking(sessionID string) bool {
	s.wakingMu.Lock()
	defer s.wakingMu.Unlock()
	return s.waking[sessionID]
}

func (s *Server) setWaking(sessionID string, waking bool) {
	s.wakingMu.Lock()
	defer s.wakingMu.Unlock()
	if !waking {
		delete(s.waking, sessionID)
		return
	}
	if s.waking == nil {
		s.waking = map[string]bool{}
	}
	s.waking[sessionID] = true
}
