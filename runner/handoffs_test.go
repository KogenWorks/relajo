package runner_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

type stubSSHMessageRunner struct {
	calls []stubSSHCall
	out   string
	err   error
}

type stubSSHCall struct {
	destination string
	args        []string
	stdin       []byte
}

func (s *stubSSHMessageRunner) RunSSH(_ context.Context, destination string, args []string, stdin io.Reader) ([]byte, error) {
	var data []byte
	if stdin != nil {
		data, _ = io.ReadAll(stdin)
	}
	s.calls = append(s.calls, stubSSHCall{
		destination: destination,
		args:        append([]string(nil), args...),
		stdin:       data,
	})
	if s.err != nil {
		return nil, s.err
	}
	return []byte(s.out), nil
}

type stubLiveWakeAdapter struct {
	nativeHarnesses map[string]bool
	nativeCalls     []string
	socketCalls     []string
	nativeErr       error
	socketErr       error
}

func (a *stubLiveWakeAdapter) SupportsNativeLive(harness string) bool {
	return a.nativeHarnesses[harness]
}

func (a *stubLiveWakeAdapter) SendNativeLive(_ context.Context, _ runner.Session, payload string) error {
	a.nativeCalls = append(a.nativeCalls, payload)
	return a.nativeErr
}

func (a *stubLiveWakeAdapter) SendPeerSocket(_ context.Context, _ runner.Session, payload string) error {
	a.socketCalls = append(a.socketCalls, payload)
	return a.socketErr
}

func readTarFile(t *testing.T, tarBytes []byte, wantName string) string {
	t.Helper()
	tr := tar.NewReader(bytes.NewReader(tarBytes))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read tar: %v", err)
		}
		if hdr.Name == wantName {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatalf("read tar entry %q: %v", wantName, err)
			}
			return string(b)
		}
	}
	t.Fatalf("tar missing entry %q", wantName)
	return ""
}

func TestSendPeerMessageLocalAndRemoteWithAttachment(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "relajo.db")

	samplePath := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(samplePath, []byte("hello attachment"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "11111111-1111-1111-1111-111111111111",
		Harness: runner.HarnessClaude,
		Host:    "host-a",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{
		ID:      "22222222-2222-2222-2222-222222222222",
		Harness: runner.HarnessClaude,
		Host:    "host-b",
	}); err != nil {
		t.Fatal(err)
	}

	cfg := runner.Config{
		Hosts: map[string]runner.HostConfig{
			"host-b": {Name: "host-b", SSH: "user@host-b"},
		},
	}

	localRes, err := runner.SendPeerMessage(ctx, store, cfg, runner.PeerMessageOptions{
		DBPath:    dbPath,
		LocalHost: "host-a",
		Sender:    "sender-uuid",
		Target:    "11111111-1111-1111-1111-111111111111",
		Body:      "Status: ready",
		Attach:    []string{samplePath},
	})
	if err != nil {
		t.Fatalf("local SendPeerMessage() error = %v", err)
	}
	if localRes.Remote {
		t.Fatalf("local result Remote = true, want false")
	}
	gotLocal, err := os.ReadFile(filepath.Join(localRes.AttachmentsDir, "sample.txt"))
	if err != nil {
		t.Fatalf("read local attachment: %v", err)
	}
	if string(gotLocal) != "hello attachment" {
		t.Fatalf("local attachment = %q, want %q", string(gotLocal), "hello attachment")
	}

	sshFake := &stubSSHMessageRunner{out: "msg-remote-1\n"}
	remoteRes, err := runner.SendPeerMessage(ctx, store, cfg, runner.PeerMessageOptions{
		DBPath:    dbPath,
		LocalHost: "host-a",
		Sender:    "sender-uuid",
		Target:    "22222222-2222-2222-2222-222222222222",
		Body:      "Status: ready",
		Attach:    []string{samplePath},
		SSHRunner: sshFake,
	})
	if err != nil {
		t.Fatalf("remote SendPeerMessage() error = %v", err)
	}
	if !remoteRes.Remote || remoteRes.RemoteHost != "host-b" {
		t.Fatalf("remote result = (%v, %q), want (true, host-b)", remoteRes.Remote, remoteRes.RemoteHost)
	}
	if remoteRes.Message.ID != "msg-remote-1" {
		t.Fatalf("remote message id = %q, want msg-remote-1", remoteRes.Message.ID)
	}
	if len(sshFake.calls) != 1 {
		t.Fatalf("ssh calls = %d, want 1", len(sshFake.calls))
	}
	call := sshFake.calls[0]
	if call.destination != "user@host-b" {
		t.Fatalf("ssh destination = %q, want user@host-b", call.destination)
	}
	joined := strings.Join(call.args, " ")
	if !strings.Contains(joined, "message send 22222222-2222-2222-2222-222222222222") || !strings.Contains(joined, "--attach-tar") {
		t.Fatalf("unexpected remote args: %q", joined)
	}
	if got := readTarFile(t, call.stdin, "sample.txt"); got != "hello attachment" {
		t.Fatalf("remote tar sample.txt = %q, want %q", got, "hello attachment")
	}
}

func TestDuplicatePeerMessagesGetDistinctIDs(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openTestStore(t)
	store.Now = func() time.Time { return now }

	sess := runner.Session{
		ID:             "peer-live-1",
		Harness:        runner.HarnessClaude,
		Kind:           runner.KindInteractive,
		PermissionMode: "standard",
		PeerSocket:     "/var/run/peer.sock",
		LastActivityAt: now.Unix(),
	}
	if err := store.UpsertSession(ctx, sess); err != nil {
		t.Fatal(err)
	}

	adapter := &stubLiveWakeAdapter{}
	first, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
		Sender:      "sender-a",
		Target:      sess.ID,
		Body:        "Status: ready",
		Wake:        true,
		LiveAdapter: adapter,
		Now:         now,
	})
	if err != nil {
		t.Fatalf("first send error = %v", err)
	}
	second, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
		Sender:      "sender-a",
		Target:      sess.ID,
		Body:        "Status: ready",
		Wake:        true,
		LiveAdapter: adapter,
		Now:         now,
	})
	if err != nil {
		t.Fatalf("second send error = %v", err)
	}
	if first.Message.ID == second.Message.ID {
		t.Fatalf("message IDs collided: both got %q", first.Message.ID)
	}
	if len(adapter.socketCalls) != 2 {
		t.Fatalf("socket deliveries = %d, want 2", len(adapter.socketCalls))
	}
	if adapter.socketCalls[0] == adapter.socketCalls[1] {
		t.Fatalf("outgoing peer payloads were identical: %q", adapter.socketCalls[0])
	}
	if !strings.Contains(adapter.socketCalls[0], first.Message.ID) || !strings.Contains(adapter.socketCalls[1], second.Message.ID) {
		t.Fatalf("payloads missing unique message IDs: %+v", adapter.socketCalls)
	}
}

func TestContinuationLineageRouting(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	for _, s := range []runner.Session{
		{ID: "uuid-old", Harness: runner.HarnessClaude, Host: "host-a", SupersededBy: "uuid-mid"},
		{ID: "uuid-mid", Harness: runner.HarnessClaude, Host: "host-a", SupersededBy: "uuid-active"},
		{ID: "uuid-active", Harness: runner.HarnessClaude, Host: "host-a"},
	} {
		if err := store.UpsertSession(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	res, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
		LocalHost: "host-a",
		Sender:    "sender-a",
		Target:    "uuid-old",
		Body:      "follow lineage",
	})
	if err != nil {
		t.Fatalf("SendPeerMessage(uuid-old) error = %v", err)
	}
	if res.TargetSession.ID != "uuid-active" || res.Message.SessionID != "uuid-active" {
		t.Fatalf("got target (%q, %q), want uuid-active", res.TargetSession.ID, res.Message.SessionID)
	}

	rows, err := store.ExportCatalogRows(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	dst := openTestStore(t)
	if _, err := dst.ImportCatalogRows(ctx, rows); err != nil {
		t.Fatal(err)
	}
	active, err := dst.ResolveContinuation(ctx, "uuid-old")
	if err != nil || active.ID != "uuid-active" {
		t.Fatalf("imported ResolveContinuation(uuid-old) = (%q, %v), want uuid-active", active.ID, err)
	}

	if err := store.UpsertSession(ctx, runner.Session{ID: "cyc-a", Harness: runner.HarnessClaude, SupersededBy: "cyc-b"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSession(ctx, runner.Session{ID: "cyc-b", Harness: runner.HarnessClaude, SupersededBy: "cyc-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ResolveContinuation(ctx, "cyc-a"); err == nil {
		t.Fatalf("expected cycle error, got nil")
	}
}

func TestSelectAndExecuteSafeWakeTransport(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	nativeCmd, err := runner.BuildNativeLiveCommand(runner.HarnessAgy, "agy-1", "hi")
	if err != nil {
		t.Fatalf("BuildNativeLiveCommand(agy) error = %v", err)
	}
	if strings.Contains(nativeCmd.Format(), "sidecar") {
		t.Fatalf("native live command must not include sidecar flags, got %q", nativeCmd.Format())
	}

	cases := []struct {
		name            string
		sess            runner.Session
		nativeHarnesses map[string]bool
		wantTransport   string
		wantNative      int
		wantSocket      int
		wantResume      int
	}{
		{
			name: "native live send when supported",
			sess: runner.Session{
				ID:             "s-native",
				Harness:        runner.HarnessAgy,
				Kind:           runner.KindInteractive,
				PermissionMode: "bypassPermissions",
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			nativeHarnesses: map[string]bool{runner.HarnessAgy: true},
			wantTransport:   runner.WakeTransportNativeLive,
			wantNative:      1,
		},
		{
			name: "peer socket on standard interactive",
			sess: runner.Session{
				ID:             "s-std",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindInteractive,
				PermissionMode: "standard",
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportPeerSocket,
			wantSocket:    1,
		},
		{
			name: "peer socket on auto interactive",
			sess: runner.Session{
				ID:             "s-auto",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindInteractive,
				PermissionMode: "auto",
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportPeerSocket,
			wantSocket:    1,
		},
		{
			name: "bypassPermissions is resumed instead of written to",
			sess: runner.Session{
				ID:             "s-bypass",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindInteractive,
				PermissionMode: "bypassPermissions",
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportResume,
			wantResume:    1,
		},
		{
			name: "bypass alias is resumed instead of written to",
			sess: runner.Session{
				ID:             "s-bypass-2",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindInteractive,
				PermissionMode: "bypass",
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportResume,
			wantResume:    1,
		},
		{
			name: "interactive without socket is resumed",
			sess: runner.Session{
				ID:             "s-nosock",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindInteractive,
				PermissionMode: "standard",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportResume,
			wantResume:    1,
		},
		{
			name: "worker with a socket is written to mid-turn",
			sess: runner.Session{
				ID:             "s-worker-sock",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindWorker,
				RuntimeState:   runner.RuntimeBusy,
				PeerSocket:     "/tmp/sock",
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportPeerSocket,
			wantSocket:    1,
		},
		{
			name: "codex is queued while working",
			sess: runner.Session{
				ID:             "s-codex",
				Harness:        runner.HarnessCodex,
				State:          runner.StateWorking,
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportCodexQueue,
			wantResume:    1,
		},
		{
			name: "non-interactive warm session resumes",
			sess: runner.Session{
				ID:             "s-worker",
				Harness:        runner.HarnessClaude,
				Kind:           runner.KindWorker,
				State:          runner.StateIdle,
				LastActivityAt: now.Unix(),
			},
			wantTransport: runner.WakeTransportResume,
			wantResume:    1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			store.Now = func() time.Time { return now }
			if err := store.UpsertSession(ctx, tc.sess); err != nil {
				t.Fatal(err)
			}
			msg, err := store.SendMessage(ctx, runner.DefaultNamespace, "sender", tc.sess.ID, "", "message", "wake payload")
			if err != nil {
				t.Fatal(err)
			}
			adapter := &stubLiveWakeAdapter{nativeHarnesses: tc.nativeHarnesses}
			resumeFake := &stubWakeRunner{}
			res, err := runner.WakeSessionWithAdapter(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, resumeFake, adapter, tc.sess, msg, now)
			if err != nil {
				t.Fatalf("WakeSessionWithAdapter() error = %v", err)
			}
			if res.Transport != tc.wantTransport {
				t.Fatalf("transport = %q, want %q", res.Transport, tc.wantTransport)
			}
			if len(adapter.nativeCalls) != tc.wantNative {
				t.Fatalf("native calls = %d, want %d", len(adapter.nativeCalls), tc.wantNative)
			}
			if len(adapter.socketCalls) != tc.wantSocket {
				t.Fatalf("socket calls = %d, want %d", len(adapter.socketCalls), tc.wantSocket)
			}
			if len(resumeFake.Calls()) != tc.wantResume {
				t.Fatalf("resume calls = %d, want %d", len(resumeFake.Calls()), tc.wantResume)
			}
		})
	}
}

func TestTrackedHandoffAndOwnerInbox(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := openTestStore(t)
	store.Now = func() time.Time { return now }

	for _, id := range []string{"sess-a", "sess-b", "sess-c"} {
		if err := store.UpsertSession(ctx, runner.Session{
			ID:             id,
			Harness:        runner.HarnessClaude,
			Host:           "local",
			LastActivityAt: now.Unix(),
		}); err != nil {
			t.Fatal(err)
		}
	}

	sendRes, err := runner.SendPeerMessage(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, runner.PeerMessageOptions{
		LocalHost:  "local",
		Sender:     "sess-a",
		Target:     "sess-b",
		Body:       "verify release artifact",
		ThenNotify: "sess-c",
		Now:        now,
	})
	if err != nil {
		t.Fatalf("SendPeerMessage with ThenNotify error = %v", err)
	}
	if sendRes.Handoff == nil {
		t.Fatalf("expected tracked handoff record, got nil")
	}

	resumeFake := &stubWakeRunner{}
	doneHandoff, notifyRes, err := runner.CompleteAndNotifyHandoff(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, runner.CompleteHandoffOptions{
		LocalHost:  "local",
		ID:         sendRes.Handoff.ID,
		Proof:      "sha256:abc",
		Pointers:   []string{"commit:deadbeef"},
		WakeRunner: resumeFake,
		Now:        now,
	})
	if err != nil {
		t.Fatalf("CompleteAndNotifyHandoff() error = %v", err)
	}
	if doneHandoff.Status != runner.HandoffStatusDone || doneHandoff.Proof != "sha256:abc" {
		t.Fatalf("handoff = %+v, want done with proof sha256:abc", doneHandoff)
	}
	if notifyRes.TargetSession.ID != "sess-c" {
		t.Fatalf("notify target = %q, want sess-c", notifyRes.TargetSession.ID)
	}
	if !strings.Contains(notifyRes.Message.Body, "sha256:abc") || !strings.Contains(notifyRes.Message.Body, "commit:deadbeef") {
		t.Fatalf("completion envelope missing proof/pointers: %q", notifyRes.Message.Body)
	}
	if len(resumeFake.Calls()) != 1 {
		t.Fatalf("expected sess-c wake call, got %d", len(resumeFake.Calls()))
	}

	if _, _, err := runner.CompleteAndNotifyHandoff(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, runner.CompleteHandoffOptions{
		LocalHost:  "local",
		ID:         sendRes.Handoff.ID,
		Proof:      "sha256:def",
		WakeRunner: resumeFake,
		Now:        now,
	}); err == nil {
		t.Fatalf("expected error completing already-done handoff, got nil")
	}

	ownerRes, err := runner.SendPeerMessage(ctx, store, runner.Config{Tiers: cheapClaudeTiers()}, runner.PeerMessageOptions{
		LocalHost:  "local",
		Sender:     "sess-b",
		Target:     "sess-c",
		Body:       "approve prod deploy",
		NeedsOwner: true,
		Wake:       true,
		WakeRunner: resumeFake,
		Now:        now,
	})
	if err != nil {
		t.Fatalf("SendPeerMessage(NeedsOwner) error = %v", err)
	}
	if len(resumeFake.Calls()) != 1 {
		t.Fatalf("needs-owner message must not auto-wake, got %d total calls", len(resumeFake.Calls()))
	}
	ownerMsgs, err := store.ListOwnerInbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ownerMsgs) != 1 || ownerMsgs[0].ID != ownerRes.Message.ID {
		t.Fatalf("owner inbox = %+v, want [%s]", ownerMsgs, ownerRes.Message.ID)
	}
	taken, err := store.TakeUndeliveredMessages(ctx, "sess-c")
	if err != nil {
		t.Fatal(err)
	}
	if len(taken) != 0 {
		t.Fatalf("TakeUndeliveredMessages must skip needs-owner messages, got %+v", taken)
	}
}

type replyResumeRunner struct {
	commands []string
	err      error
}

func (r *replyResumeRunner) RunResume(_ context.Context, hc runner.HarnessCommand) error {
	r.commands = append(r.commands, strings.Join(hc.Args, " "))
	return r.err
}

func TestReplyClosesAnsweredHandoffs(t *testing.T) {
	errWake := errors.New("wake failed")
	cases := []struct {
		name        string
		from        string
		notify      []string
		sender      string
		target      string
		kind        string
		needsOwner  bool
		wakeErr     error
		wantDone    bool
		wantResumed []string
	}{
		{name: "reply closes every answered handoff and wakes once", from: "requester", notify: []string{"requester", "requester"}, sender: "receiver", target: "requester", wantDone: true, wantResumed: []string{"requester"}},
		{name: "third session gets the completion envelope", from: "requester", notify: []string{"third"}, sender: "receiver", target: "requester", wantDone: true, wantResumed: []string{"requester", "third"}},
		{name: "reply from a continuation", from: "requester", notify: []string{"requester"}, sender: "receiver-next", target: "requester", wantDone: true, wantResumed: []string{"requester"}},
		{name: "reply to a continuation", from: "requester-old", notify: []string{"requester-old"}, sender: "receiver", target: "requester", wantDone: true, wantResumed: []string{"requester"}},
		{name: "owner request", from: "requester", notify: []string{"requester"}, sender: "receiver", target: "requester", needsOwner: true},
		{name: "handoff done envelope", from: "requester", notify: []string{"requester"}, sender: "receiver", target: "requester", kind: "handoff_done"},
		{name: "message from another session", from: "requester", notify: []string{"requester"}, sender: "third", target: "requester"},
		{name: "message to another session", from: "requester", notify: []string{"requester"}, sender: "receiver", target: "third"},
		{name: "handoff without a sender", notify: []string{"requester"}, sender: "receiver", target: "requester"},
		{name: "failed wake", from: "requester", notify: []string{"requester"}, sender: "receiver", target: "requester", wakeErr: errWake, wantResumed: []string{"requester"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store := openTestStore(t)
			for _, s := range []runner.Session{
				{ID: "requester-old", SupersededBy: "requester"},
				{ID: "requester"},
				{ID: "receiver", SupersededBy: "receiver-next"},
				{ID: "receiver-next"},
				{ID: "third"},
			} {
				s.Harness, s.Model = runner.HarnessClaude, "stub-model"
				if err := store.UpsertSession(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			for _, notify := range tc.notify {
				if _, err := store.CreateHandoff(ctx, runner.Handoff{FromSessionID: tc.from, ToSessionID: "receiver", ThenNotifySessionID: notify}); err != nil {
					t.Fatal(err)
				}
			}
			resume := &replyResumeRunner{err: tc.wakeErr}
			res, err := runner.SendPeerMessage(ctx, store, runner.Config{}, runner.PeerMessageOptions{
				Sender:     tc.sender,
				Target:     tc.target,
				Body:       "all green",
				Kind:       tc.kind,
				NeedsOwner: tc.needsOwner,
				WakeRunner: resume,
			})
			if !errors.Is(err, tc.wakeErr) {
				t.Fatalf("got error %v, want %v", err, tc.wakeErr)
			}
			if len(resume.commands) != len(tc.wantResumed) {
				t.Fatalf("got resumes %q, want sessions %q", resume.commands, tc.wantResumed)
			}
			for i, id := range tc.wantResumed {
				if want := "--resume " + id + " "; !strings.Contains(resume.commands[i], want) {
					t.Fatalf("got resume %q, want %q", resume.commands[i], want)
				}
			}
			handoffs, err := store.ListHandoffs(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			wantStatus, wantResult := runner.HandoffStatusOpen, ""
			if tc.wantDone {
				wantStatus, wantResult = runner.HandoffStatusDone, res.Message.ID
			}
			for _, h := range handoffs {
				if h.Status != wantStatus || h.ResultMessageID != wantResult {
					t.Fatalf("got status %q result %q, want %q %q", h.Status, h.ResultMessageID, wantStatus, wantResult)
				}
			}
		})
	}
}
