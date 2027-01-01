package runner_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func listenPeerSocket(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(dir, "s")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		serve(conn)
	}()
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
		<-done
	})
	return path
}

func TestUnixSocketWake(t *testing.T) {
	received := make(chan string, 1)
	cases := []struct {
		name          string
		socket        func(t *testing.T) string
		body          string
		wantTransport string
		wantFailed    bool
		wantResumes   int
	}{
		{
			name: "writes one user line",
			socket: func(t *testing.T) string {
				return listenPeerSocket(t, func(conn net.Conn) {
					data, _ := io.ReadAll(bufio.NewReader(conn))
					received <- string(data)
					_ = conn.Close()
				})
			},
			body:          "hello",
			wantTransport: runner.WakeTransportPeerSocket,
		},
		{
			name:          "nothing listening resumes headlessly",
			socket:        func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone") },
			body:          "hello",
			wantTransport: runner.WakeTransportResume,
			wantResumes:   1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			sess := runner.Session{ID: "receiver", Harness: runner.HarnessClaude, PeerSocket: tc.socket(t)}
			if err := store.UpsertSession(context.Background(), sess); err != nil {
				t.Fatal(err)
			}
			msg := sendToReceiver(t, store, tc.body)
			resume := &stubWakeRunner{}
			res, err := runner.WakeSessionWithAdapter(context.Background(), store, runner.Config{Tiers: cheapClaudeTiers()}, resume, nil, sess, msg, time.Now())
			if err != nil {
				t.Fatalf("got %v, want nil", err)
			}
			if res.Transport != tc.wantTransport || !res.Delivered {
				t.Fatalf("got %+v, want delivered over %s", res, tc.wantTransport)
			}
			if got := len(resume.Calls()); got != tc.wantResumes {
				t.Fatalf("got %d resumes, want %d", got, tc.wantResumes)
			}
			if tc.wantResumes > 0 {
				return
			}
			want := `{"type":"user","message":{"role":"user","content":"hello [message_id:` + msg.ID + `]"}}` + "\n"
			if got := <-received; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestUnixSocketWriteFailureIsNotUnreachable(t *testing.T) {
	path := listenPeerSocket(t, func(conn net.Conn) { _ = conn.Close() })
	err := runner.UnixSocketAdapter{}.SendPeerSocket(context.Background(), runner.Session{PeerSocket: path}, strings.Repeat("x", 8<<20))
	if err == nil || errors.Is(err, runner.ErrPeerSocketUnreachable) {
		t.Fatalf("got %v, want a write error", err)
	}
}

func TestFailedSocketWriteDoesNotResume(t *testing.T) {
	store := openTestStore(t)
	sess := runner.Session{ID: "receiver", Harness: runner.HarnessClaude, PeerSocket: "/peer"}
	if err := store.UpsertSession(context.Background(), sess); err != nil {
		t.Fatal(err)
	}
	msg := sendToReceiver(t, store, "hello")
	errWrite := errors.New("broken pipe")
	resume := &stubWakeRunner{}
	_, err := runner.WakeSessionWithAdapter(context.Background(), store, runner.Config{Tiers: cheapClaudeTiers()}, resume, &stubLiveWakeAdapter{socketErr: errWrite}, sess, msg, time.Now())
	if !errors.Is(err, errWrite) || len(resume.Calls()) != 0 {
		t.Fatalf("got error %v and %d resumes, want %v and none", err, len(resume.Calls()), errWrite)
	}
	assertStored(t, store, "hello", false)
}

func publishAgyServer(t *testing.T, serverURL string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	parsed, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "daemon")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	info := `{"port":` + parsed.Port() + `,"csrfToken":"token"}`
	if err := os.WriteFile(filepath.Join(dir, "cli-server.json"), []byte(info), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAgyWakeReadsRunState(t *testing.T) {
	cases := []struct {
		name          string
		status        int
		response      string
		stopped       bool
		hooks         string
		wantResumes   int
		wantDelivered bool
		wantError     bool
	}{
		{name: "idle resumes although hooks say busy", status: http.StatusOK, response: `{"state":{"runState":"RUN_STATE_IDLE"}}`, hooks: runner.RuntimeBusy, wantResumes: 1, wantDelivered: true},
		{name: "running is busy although hooks say idle", status: http.StatusOK, response: `{"state":{"runState":"RUN_STATE_RUNNING"}}`, hooks: runner.RuntimeIdle},
		{name: "server error fails", status: http.StatusInternalServerError, response: `{}`, hooks: runner.RuntimeIdle, wantError: true},
		{name: "answer without run state fails", status: http.StatusOK, response: `{"state":{}}`, hooks: runner.RuntimeIdle, wantError: true},
		{name: "no server leaves the decision to idle hooks", stopped: true, hooks: runner.RuntimeIdle, wantResumes: 1, wantDelivered: true},
		{name: "no server leaves the decision to busy hooks", stopped: true, hooks: runner.RuntimeBusy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/jetski.product.v1.ConversationService/GetConversation" || r.Header.Get("X-Codeium-Csrf-Token") != "token" || string(body) != `{"conversationId":"receiver"}` {
					t.Errorf("got %s %q %q, want the conversation request", r.URL.Path, r.Header.Get("X-Codeium-Csrf-Token"), body)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			t.Cleanup(server.Close)
			publishAgyServer(t, server.URL)
			if tc.stopped {
				server.Close()
			}
			store := openTestStore(t)
			sess := runner.Session{ID: "receiver", Harness: runner.HarnessAgy, Model: "stub-model", RuntimeState: tc.hooks}
			if err := store.UpsertSession(context.Background(), sess); err != nil {
				t.Fatal(err)
			}
			msg := sendToReceiver(t, store, "hello")
			resume := &stubWakeRunner{}
			res, err := runner.WakeSessionWithAdapter(context.Background(), store, runner.Config{}, resume, nil, sess, msg, time.Now())
			if (err != nil) != tc.wantError {
				t.Fatalf("got error %v, want error %t", err, tc.wantError)
			}
			if len(resume.Calls()) != tc.wantResumes || res.Delivered != tc.wantDelivered {
				t.Fatalf("got %d resumes delivered=%t, want %d %t", len(resume.Calls()), res.Delivered, tc.wantResumes, tc.wantDelivered)
			}
		})
	}
}

func TestMessageWakePassClaimsRetriesAndLogs(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }
	sess := runner.Session{ID: "receiver", Harness: runner.HarnessClaude, Model: "stub-model", RuntimeState: runner.RuntimeBusy}
	if err := store.UpsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	res, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
		Target: sess.ID, Body: "hello", Wake: true, Logger: log.New(io.Discard, "", 0), Now: now,
	})
	if err != nil {
		t.Fatalf("got %v, want nil", err)
	}
	var logged strings.Builder
	resume := &replyResumeRunner{err: errors.New("refused")}
	server := &runner.Server{Store: store, WakeRunner: resume, Logger: log.New(&logged, "", 0)}
	pass := func(wantLaunches int) {
		t.Helper()
		if err := server.ProcessMessageWakes(ctx, nil); err != nil {
			t.Fatalf("got %v, want nil", err)
		}
		if got := len(resume.commands); got != wantLaunches {
			t.Fatalf("got %d launches, want %d; log %q", got, wantLaunches, logged.String())
		}
	}
	pass(0)
	if logged.Len() != 0 {
		t.Fatalf("got log %q for a busy poll, want none", logged.String())
	}
	sess.RuntimeState = runner.RuntimeIdle
	if err := store.UpsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	claimBy := func(pid int) {
		t.Helper()
		if _, err := store.DB.ExecContext(ctx, `UPDATE messages SET wake_claim_pid = ? WHERE id = ?`, pid, res.Message.ID); err != nil {
			t.Fatal(err)
		}
	}
	claimBy(os.Getpid())
	pass(0)
	const pidNoProcessHas = 1 << 30
	claimBy(pidNoProcessHas)
	pass(1)
	launches := 1
	for _, delay := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		now = now.Add(delay*time.Second - time.Millisecond)
		pass(launches)
		now = now.Add(time.Millisecond)
		launches++
		pass(launches)
	}
	resume.err = nil
	now = now.Add(time.Minute)
	pass(launches + 1)
	pass(launches + 1)
	assertStored(t, store, "hello", true)
	identity := "message=" + res.Message.ID + " session=receiver transport=resume"
	for _, want := range []string{
		"wake attempt " + identity,
		"wake outcome " + identity + " result=failed reason=refused",
		"wake outcome " + identity + " result=delivered\n",
	} {
		if !strings.Contains(logged.String(), want) {
			t.Fatalf("got log %q, want %q", logged.String(), want)
		}
	}
	events, err := store.ListEvents(ctx, runner.EventFilter{Kind: runner.EventWakeDecision})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(events), launches+2; got != want {
		t.Fatalf("got %d wake events, want %d", got, want)
	}
}
