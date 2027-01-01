package runner

import (
	"context"
	"time"
)

type SessionView struct {
	State        string
	LastAction   string
	LastEntryAt  int64
	LastActionAt int64
	Transcript   string
}

func ViewSession(ctx context.Context, store *Store, sess Session, now time.Time) SessionView {
	transcript := sess.Transcript
	if transcript == "" {
		if found := FindTranscript(sess.Harness, sess.ID); found != "" {
			transcript = found
			_ = store.UpdateSessionTranscript(ctx, sess.ID, found)
		}
	}
	return viewTranscript(sess, transcript, now)
}

func ViewListedSession(ctx context.Context, store *Store, sess Session, now time.Time) SessionView {
	if recentlyActive(sess, now) || exitAwaitsVerdict(sess) {
		return ViewSession(ctx, store, sess, now)
	}
	return SessionView{State: inactiveState(sess), LastAction: sess.LastAction, LastEntryAt: sess.LastEntryAt, Transcript: sess.Transcript}
}

func exitAwaitsVerdict(sess Session) bool {
	return sess.StartedByRel && sess.State != StateEnded && sess.State != StateGaveUp && SessionProcessExited(sess)
}

func inactiveState(sess Session) string {
	if sess.State == StateWorking {
		return StateIdle
	}
	return sess.State
}

func viewTranscript(sess Session, transcript string, now time.Time) SessionView {
	view := SessionView{State: sess.State, LastAction: sess.LastAction, LastEntryAt: sess.LastEntryAt, Transcript: transcript}
	hasSuccess := false
	if transcript != "" {
		if sum, err := ParseTranscript(sess.Harness, transcript, now, sess.StuckClearedCount, sess.State == StateStuck); err == nil {
			view.State = inactiveWhenGone(sess, sum.State)
			view.LastAction = sum.LastAction
			if !sum.LastEntryAt.IsZero() {
				view.LastEntryAt = sum.LastEntryAt.Unix()
			}
			if !sum.LastActionAt.IsZero() {
				view.LastActionAt = sum.LastActionAt.Unix()
			}
			hasSuccess = sum.HasSuccessfulToolResult
		}
	}
	if sess.StartedByRel && SessionProcessExited(sess) {
		if hasSuccess {
			view.State = StateEnded
		} else {
			view.State = StateGaveUp
		}
	}
	return view
}
