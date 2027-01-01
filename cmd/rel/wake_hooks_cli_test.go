package main

import (
	"path/filepath"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestHooksRecordClaudePeerSocketAndPermissionMode(t *testing.T) {
	cases := []struct {
		name       string
		event      string
		payload    string
		session    string
		wantSocket string
		wantMode   string
	}{
		{name: "claude", event: "stop", payload: `{"session_id":"c-1","permission_mode":"auto"}`, session: "c-1", wantSocket: "/peer.sock", wantMode: "auto"},
		{name: "antigravity", event: "pre-invocation", payload: `{"conversationId":"a-1","permission_mode":"auto"}`, session: "a-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("RELAJO_SESSION", "")
			t.Setenv("RELAJO_ROLE", "worker")
			t.Setenv("CLAUDE_CODE_MESSAGING_SOCKET", "/peer.sock")
			dbPath := filepath.Join(t.TempDir(), "relajo.db")
			if code, out, errOut := runWithStdin(t, tc.payload, []string{"--db", dbPath, "hook", "run", tc.event}); code != 0 {
				t.Fatalf("got exit %d out=%q err=%q, want 0", code, out, errOut)
			}
			store, err := runner.OpenStore(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			sess, err := store.GetSession(t.Context(), tc.session)
			if err != nil {
				t.Fatal(err)
			}
			if sess.PeerSocket != tc.wantSocket || sess.PermissionMode != tc.wantMode {
				t.Fatalf("got socket %q mode %q, want %q %q", sess.PeerSocket, sess.PermissionMode, tc.wantSocket, tc.wantMode)
			}
		})
	}
}
