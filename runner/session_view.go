package runner

import (
	"context"
	"time"
)

type SessionView struct {
	State       string
	LastAction  string
	LastEntryAt int64
}

func ViewSession(ctx context.Context, store *Store, sess Session, now time.Time) SessionView {
	transcript := sess.Transcript
	if transcript == "" {
		if found := FindTranscript(sess.Harness, sess.ID); found != "" {
			transcript = found
			_ = store.UpdateSessionTranscript(ctx, sess.ID, found)
		}
	}
	view := SessionView{State: sess.State, LastAction: sess.LastAction, LastEntryAt: sess.LastEntryAt}
	hasSuccess := false
	if transcript != "" {
		if sum, err := ParseTranscript(sess.Harness, transcript, now, sess.StuckClearedCount, sess.State == StateStuck); err == nil {
			view.State = sum.State
			view.LastAction = sum.LastAction
			if !sum.LastEntryAt.IsZero() {
				view.LastEntryAt = sum.LastEntryAt.Unix()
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
