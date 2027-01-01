package runner

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	HandoffStatusOpen = "open"
	HandoffStatusDone = "done"

	messageKindHandoffDone = "handoff_done"
	messageKindPeer        = "message"

	WakeTransportNativeLive = "native_live"
	WakeTransportPeerSocket = "peer_socket"
	WakeTransportHookInbox  = "hook_inbox"
	WakeTransportResume     = "resume"
	WakeTransportFreshStart = "fresh_start"
)

type Handoff struct {
	ID                  string
	Namespace           string
	MessageID           string
	FromSessionID       string
	ToSessionID         string
	ThenNotifySessionID string
	Status              string
	Proof               string
	Pointers            []string
	ResultMessageID     string
	CreatedAt           int64
	CompletedAt         sql.NullInt64
}

type LiveWakeAdapter interface {
	SupportsNativeLive(harness string) bool
	SendNativeLive(ctx context.Context, sess Session, payload string) error
	SendPeerSocket(ctx context.Context, sess Session, payload string) error
}

type WakeResult struct {
	Transport string
	Delivered bool
	Reason    string
}

type PeerMessageOptions struct {
	DBPath      string
	LocalHost   string
	Sender      string
	Target      string
	Body        string
	MessageID   string
	Kind        string
	Attach      []string
	AttachTar   io.Reader
	Wake        bool
	ThenNotify  string
	NeedsOwner  bool
	SSHRunner   SSHRunner
	WakeRunner  ResumeRunner
	LiveAdapter LiveWakeAdapter
	Now         time.Time
}

type PeerMessageResult struct {
	Message        Message
	TargetSession  Session
	Remote         bool
	RemoteHost     string
	Handoff        *Handoff
	Wake           WakeResult
	AttachmentsDir string
}

type CompleteHandoffOptions struct {
	DBPath      string
	LocalHost   string
	ID          string
	Proof       string
	Pointers    []string
	SSHRunner   SSHRunner
	WakeRunner  ResumeRunner
	LiveAdapter LiveWakeAdapter
	Now         time.Time
}

func MessageAttachmentsDir(dbPath, msgID string) string {
	return filepath.Join(filepath.Dir(dbPath), "attachments", msgID)
}

func FormatWakePayload(msg Message) string {
	if msg.ID == "" {
		return msg.Body
	}
	return fmt.Sprintf("%s [message_id:%s]", msg.Body, msg.ID)
}

func IsBypassPermissionMode(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	return m == "bypasspermissions" || m == "bypass"
}

func BuildNativeLiveCommand(harness, sessionID, payload string) (HarnessCommand, error) {
	if !ValidHarness(harness) {
		return HarnessCommand{}, fmt.Errorf("unsupported harness %q", harness)
	}
	switch harness {
	case HarnessAgy:
		return HarnessCommand{
			Args: []string{"agy", "agentapi", "send-message", sessionID, payload},
		}, nil
	case HarnessClaude:
		return HarnessCommand{
			Args: []string{"claude", "--resume", sessionID, payload},
		}, nil
	default:
		return HarnessCommand{}, fmt.Errorf("harness %q has no native live send", harness)
	}
}

func SelectWakeTransport(sess Session, adapter LiveWakeAdapter, cacheExpired bool) string {
	if cacheExpired {
		return WakeTransportFreshStart
	}
	if sess.Kind == KindInteractive {
		if adapter != nil && adapter.SupportsNativeLive(sess.Harness) {
			return WakeTransportNativeLive
		}
		if sess.PeerSocket != "" && !IsBypassPermissionMode(sess.PermissionMode) {
			return WakeTransportPeerSocket
		}
		if sess.Harness == HarnessClaude || sess.Harness == HarnessAgy {
			return WakeTransportHookInbox
		}
		return WakeTransportResume
	}
	return WakeTransportResume
}

func WakeSessionWithAdapter(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, adapter LiveWakeAdapter, sess Session, msg Message, now time.Time) (WakeResult, error) {
	if sess.Harness == HarnessCodex && (adapter == nil || !adapter.SupportsNativeLive(sess.Harness)) {
		return WakeResult{
			Transport: WakeTransportHookInbox,
			Delivered: false,
			Reason:    "codex has no message delivery yet",
		}, nil
	}
	if wr == nil {
		wr = ExecResumeRunner{}
	}
	gone, _ := SessionCacheGone(sess, now)
	transport := SelectWakeTransport(sess, adapter, gone)
	var payload string
	if transport != WakeTransportHookInbox {
		injected := msg
		body, err := injectedMessageBody(store.Path, msg)
		if err != nil {
			return WakeResult{Transport: transport}, err
		}
		injected.Body = body
		payload = FormatWakePayload(injected)
	}

	switch transport {
	case WakeTransportNativeLive:
		if err := adapter.SendNativeLive(ctx, sess, payload); err != nil {
			return WakeResult{Transport: transport}, err
		}
		_ = store.IncrementSessionWakeup(ctx, sess.ID)
		if err := store.MarkMessageDelivered(ctx, msg.ID); err != nil {
			return WakeResult{Transport: transport, Delivered: true}, err
		}
		return WakeResult{Transport: transport, Delivered: true}, nil

	case WakeTransportPeerSocket:
		if adapter == nil {
			return WakeResult{
				Transport: WakeTransportHookInbox,
				Delivered: false,
				Reason:    "no peer socket adapter configured",
			}, nil
		}
		if err := adapter.SendPeerSocket(ctx, sess, payload); err != nil {
			return WakeResult{Transport: transport}, err
		}
		_ = store.IncrementSessionWakeup(ctx, sess.ID)
		if err := store.MarkMessageDelivered(ctx, msg.ID); err != nil {
			return WakeResult{Transport: transport, Delivered: true}, err
		}
		return WakeResult{Transport: transport, Delivered: true}, nil

	case WakeTransportHookInbox:
		reason := "queued for hook inbox delivery"
		if IsBypassPermissionMode(sess.PermissionMode) {
			reason = "bypass permissions session falls back to hook inbox without peer socket"
		}
		return WakeResult{
			Transport: WakeTransportHookInbox,
			Delivered: false,
			Reason:    reason,
		}, nil

	case WakeTransportFreshStart:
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
			return WakeResult{Transport: transport}, err
		}
		hc.Dir = sess.Cwd
		if err := wr.RunResume(ctx, hc); err != nil {
			return WakeResult{Transport: transport}, err
		}
		if hc.Session != "" {
			_ = store.UpsertSession(ctx, Session{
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
			_ = store.SetSessionSupersededBy(ctx, sess.ID, hc.Session)
		}
		if err := store.MarkMessageDelivered(ctx, msg.ID); err != nil {
			return WakeResult{Transport: transport, Delivered: true}, err
		}
		return WakeResult{Transport: transport, Delivered: true}, nil

	default:
		state := sess.State
		if sess.Transcript != "" {
			if sum, err := ParseTranscript(sess.Harness, sess.Transcript, now, sess.StuckClearedCount, sess.State == StateStuck); err == nil {
				state = sum.State
			}
		}
		if state == StateWorking {
			return WakeResult{
				Transport: WakeTransportHookInbox,
				Delivered: false,
				Reason:    "session is working",
			}, nil
		}
		hc, err := BuildResumeCommand(cfg, sess, payload, "")
		if err != nil {
			return WakeResult{Transport: WakeTransportResume}, err
		}
		if err := wr.RunResume(ctx, hc); err != nil {
			return WakeResult{Transport: WakeTransportResume}, err
		}
		_ = store.IncrementSessionWakeup(ctx, sess.ID)
		if err := store.MarkMessageDelivered(ctx, msg.ID); err != nil {
			return WakeResult{Transport: WakeTransportResume, Delivered: true}, err
		}
		return WakeResult{Transport: WakeTransportResume, Delivered: true}, nil
	}
}

func (s *Store) SetSessionSupersededBy(ctx context.Context, oldID, newID string) error {
	if oldID == "" || newID == "" {
		return errors.New("both old and new session ids are required")
	}
	if oldID == newID {
		return errors.New("session cannot supersede itself")
	}
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET superseded_by = ?, updated_at = ?
		WHERE id = ?`,
		newID, now, oldID,
	)
	if err != nil {
		return err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if aff == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ResolveContinuation(ctx context.Context, id string) (Session, error) {
	if id == "" {
		return Session{}, errors.New("session id is required")
	}
	visited := map[string]bool{}
	curID := id
	for {
		if visited[curID] {
			return Session{}, fmt.Errorf("continuation lineage cycle detected at %q", curID)
		}
		visited[curID] = true
		sess, err := s.GetSession(ctx, curID)
		if err != nil {
			return Session{}, err
		}
		if sess.SupersededBy == "" {
			return sess, nil
		}
		curID = sess.SupersededBy
	}
}

func (s *Store) CreateHandoff(ctx context.Context, h Handoff) (Handoff, error) {
	if h.ToSessionID == "" {
		return Handoff{}, errors.New("target session id is required")
	}
	if h.ThenNotifySessionID == "" {
		return Handoff{}, errors.New("then-notify session id is required")
	}
	if h.ID == "" {
		id, err := NewID("handoff")
		if err != nil {
			return Handoff{}, err
		}
		h.ID = id
	}
	if h.Namespace == "" {
		h.Namespace = DefaultNamespace
	}
	if h.Status == "" {
		h.Status = HandoffStatusOpen
	}
	if h.CreatedAt == 0 {
		h.CreatedAt = s.nowUnix()
	}
	pointers := h.Pointers
	if pointers == nil {
		pointers = []string{}
	}
	pointersJSON, err := json.Marshal(pointers)
	if err != nil {
		return Handoff{}, err
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO handoffs (
			id, namespace, message_id, from_session_id, to_session_id,
			then_notify_session_id, status, proof, pointers_json, result_message_id,
			created_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.ID, h.Namespace, h.MessageID, h.FromSessionID, h.ToSessionID,
		h.ThenNotifySessionID, h.Status, h.Proof, string(pointersJSON), h.ResultMessageID,
		h.CreatedAt, h.CompletedAt,
	)
	if err != nil {
		return Handoff{}, err
	}
	h.Pointers = pointers
	return h, nil
}

const handoffColumns = `id, namespace, message_id, from_session_id, to_session_id,
	then_notify_session_id, status, proof, pointers_json, result_message_id,
	created_at, completed_at`

func scanHandoff(row interface{ Scan(dest ...any) error }) (Handoff, error) {
	var h Handoff
	var pointersJSON string
	err := row.Scan(
		&h.ID, &h.Namespace, &h.MessageID, &h.FromSessionID, &h.ToSessionID,
		&h.ThenNotifySessionID, &h.Status, &h.Proof, &pointersJSON, &h.ResultMessageID,
		&h.CreatedAt, &h.CompletedAt,
	)
	if err != nil {
		return Handoff{}, err
	}
	if pointersJSON != "" {
		_ = json.Unmarshal([]byte(pointersJSON), &h.Pointers)
	}
	return h, nil
}

func (s *Store) GetHandoff(ctx context.Context, id string) (Handoff, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+handoffColumns+` FROM handoffs WHERE id = ?`, id)
	return scanHandoff(row)
}

func (s *Store) CompleteHandoff(ctx context.Context, id, proof string, pointers []string, resultMsgID string) (Handoff, error) {
	if pointers == nil {
		pointers = []string{}
	}
	pointersJSON, err := json.Marshal(pointers)
	if err != nil {
		return Handoff{}, err
	}
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE handoffs
		SET status = ?, proof = ?, pointers_json = ?, result_message_id = ?, completed_at = ?
		WHERE id = ? AND status = ?`,
		HandoffStatusDone, proof, string(pointersJSON), resultMsgID, now, id, HandoffStatusOpen,
	)
	if err != nil {
		return Handoff{}, err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return Handoff{}, err
	}
	if aff == 0 {
		existing, gErr := s.GetHandoff(ctx, id)
		if gErr != nil {
			return Handoff{}, gErr
		}
		return existing, fmt.Errorf("handoff %q is already %s", id, existing.Status)
	}
	return s.GetHandoff(ctx, id)
}

func (s *Store) ListHandoffs(ctx context.Context, status string) ([]Handoff, error) {
	var rows *sql.Rows
	var err error
	if status != "" {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+handoffColumns+` FROM handoffs WHERE status = ? ORDER BY created_at ASC, rowid ASC`, status)
	} else {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+handoffColumns+` FROM handoffs ORDER BY created_at ASC, rowid ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Handoff
	for rows.Next() {
		h, err := scanHandoff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) ListOwnerInbox(ctx context.Context) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+messageColumns+`
		FROM messages
		WHERE needs_owner = 1
		ORDER BY (delivered_at IS NOT NULL) ASC, created_at ASC, rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListUndeliveredMessages(ctx context.Context) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+messageColumns+`
		FROM messages
		WHERE delivered_at IS NULL AND needs_owner = 0
		ORDER BY created_at ASC, rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func FormatHandoffEnvelope(h Handoff, proof string, pointers []string) string {
	var b strings.Builder
	from := h.FromSessionID
	if from == "" {
		from = "unknown"
	}
	fmt.Fprintf(&b, "Handoff %s verified done (from=%s target=%s)", h.ID, from, h.ToSessionID)
	if proof != "" {
		fmt.Fprintf(&b, "\nProof: %s", proof)
	}
	if len(pointers) > 0 {
		fmt.Fprintf(&b, "\nPointers: %s", strings.Join(pointers, ", "))
	}
	return b.String()
}

func IsRemoteSessionHost(ctx context.Context, sshRunner SSHRunner, cfg Config, sessHost, localHost string) (HostConfig, bool, error) {
	if sessHost == "" {
		return HostConfig{}, false, nil
	}
	if localHost == "" {
		localHost, _ = os.Hostname()
	}
	if sessHost == localHost {
		return HostConfig{}, false, nil
	}
	hostCfg, ok := cfg.Hosts[sessHost]
	if !ok {
		return findHostByRemoteHostname(ctx, sshRunner, cfg, sessHost)
	}
	if hostCfg.SSH == "" {
		return HostConfig{}, true, fmt.Errorf("host %q has no ssh destination", sessHost)
	}
	if hostCfg.Name == "" {
		hostCfg.Name = sessHost
	}
	return hostCfg, true, nil
}

type unconfiguredHostError struct {
	hostname string
}

func (e unconfiguredHostError) Error() string {
	return fmt.Sprintf("target host %q is not configured", e.hostname)
}

func findHostByRemoteHostname(ctx context.Context, sshRunner SSHRunner, cfg Config, hostname string) (HostConfig, bool, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	var queryErrs []error
	for _, alias := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		hostCfg := cfg.Hosts[alias]
		if hostCfg.SSH == "" {
			continue
		}
		out, err := sshRunner.RunSSH(ctx, hostCfg.SSH, []string{"hostname"}, nil)
		if err != nil {
			queryErrs = append(queryErrs, fmt.Errorf("query hostname of host %q: %w", alias, err))
			continue
		}
		if strings.TrimSpace(string(out)) == hostname {
			hostCfg.Name = alias
			return hostCfg, true, nil
		}
	}
	notConfigured := unconfiguredHostError{hostname: hostname}
	if len(queryErrs) == 0 {
		return HostConfig{}, false, notConfigured
	}
	return HostConfig{}, false, errors.Join(append([]error{errors.New(notConfigured.Error())}, queryErrs...)...)
}

func SendPeerMessage(ctx context.Context, store *Store, cfg Config, opts PeerMessageOptions) (PeerMessageResult, error) {
	sess, jobID, err := resolveTargetAcrossHosts(ctx, store, cfg, opts.SSHRunner, opts.Target)
	if err != nil {
		return PeerMessageResult{}, err
	}
	if opts.Sender, err = store.ResolveAlias(ctx, opts.Sender); err != nil {
		return PeerMessageResult{}, err
	}
	if opts.ThenNotify, err = store.ResolveAlias(ctx, opts.ThenNotify); err != nil {
		return PeerMessageResult{}, err
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	msgID := opts.MessageID
	if msgID == "" {
		msgID, err = NewID("msg")
		if err != nil {
			return PeerMessageResult{}, err
		}
	}
	kind := opts.Kind
	if kind == "" {
		kind = messageKindPeer
	}
	var answered []Handoff
	if kind != messageKindHandoffDone && !opts.NeedsOwner && opts.Sender != "" {
		answered, err = store.openHandoffsAnsweredBy(ctx, opts.Sender, sess.ID)
		if err != nil {
			return PeerMessageResult{}, err
		}
	}
	wake := opts.Wake || len(answered) > 0

	hostCfg, isRemote, remoteErr := IsRemoteSessionHost(ctx, opts.SSHRunner, cfg, sess.Host, opts.LocalHost)
	if remoteErr != nil {
		return PeerMessageResult{}, remoteErr
	}

	res := PeerMessageResult{
		TargetSession: sess,
		Remote:        isRemote,
		RemoteHost:    hostCfg.Name,
	}

	if isRemote {
		remoteID, err := ForwardRemoteMessage(ctx, opts.SSHRunner, hostCfg, RemoteMessageParams{
			Namespace:  sess.Namespace,
			Target:     sess.ID,
			Body:       opts.Body,
			MessageID:  msgID,
			Sender:     opts.Sender,
			Wake:       wake,
			NeedsOwner: opts.NeedsOwner,
			Attach:     opts.Attach,
		})
		if err != nil {
			return PeerMessageResult{}, err
		}
		if remoteID != "" {
			msgID = remoteID
		}
		msg, err := store.InsertMessage(ctx, Message{
			ID:              msgID,
			Namespace:       sess.Namespace,
			SenderSessionID: opts.Sender,
			SessionID:       sess.ID,
			JobID:           jobID,
			Kind:            kind,
			Body:            opts.Body,
			NeedsOwner:      opts.NeedsOwner,
			DeliveredAt:     sql.NullInt64{Int64: now.Unix(), Valid: !opts.NeedsOwner},
		})
		if err != nil {
			return PeerMessageResult{}, err
		}
		res.Message = msg
	} else {
		var attachDir string
		if (len(opts.Attach) > 0 || opts.AttachTar != nil) && opts.DBPath != "" {
			attachDir = MessageAttachmentsDir(opts.DBPath, msgID)
			if opts.AttachTar != nil {
				if err := ExtractAttachmentsTar(attachDir, opts.AttachTar); err != nil {
					return PeerMessageResult{}, err
				}
			}
			if len(opts.Attach) > 0 {
				if err := CopyLocalAttachments(attachDir, opts.Attach); err != nil {
					return PeerMessageResult{}, err
				}
			}
		}
		msg, err := store.InsertMessage(ctx, Message{
			ID:              msgID,
			Namespace:       sess.Namespace,
			SenderSessionID: opts.Sender,
			SessionID:       sess.ID,
			JobID:           jobID,
			Kind:            kind,
			Body:            opts.Body,
			AttachmentsDir:  attachDir,
			NeedsOwner:      opts.NeedsOwner,
		})
		if err != nil {
			return PeerMessageResult{}, err
		}
		res.Message = msg
		res.AttachmentsDir = attachDir

		if wake && !opts.NeedsOwner {
			wakeRes, err := WakeSessionWithAdapter(ctx, store, cfg, opts.WakeRunner, opts.LiveAdapter, sess, msg, now)
			if err != nil {
				return res, err
			}
			res.Wake = wakeRes
		}
	}

	if opts.ThenNotify != "" {
		h, err := store.CreateHandoff(ctx, Handoff{
			Namespace:           sess.Namespace,
			MessageID:           res.Message.ID,
			FromSessionID:       opts.Sender,
			ToSessionID:         sess.ID,
			ThenNotifySessionID: opts.ThenNotify,
			Status:              HandoffStatusOpen,
		})
		if err != nil {
			return res, err
		}
		res.Handoff = &h
	}
	return res, closeAnsweredHandoffs(ctx, store, cfg, opts, answered, res)
}

func (s *Store) continuationID(ctx context.Context, id string) (string, error) {
	sess, err := s.ResolveContinuation(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return id, nil
	}
	if err != nil {
		return "", err
	}
	return sess.ID, nil
}

func (s *Store) openHandoffsAnsweredBy(ctx context.Context, sender, recipient string) ([]Handoff, error) {
	open, err := s.ListHandoffs(ctx, HandoffStatusOpen)
	if err != nil || len(open) == 0 {
		return nil, err
	}
	replier, err := s.continuationID(ctx, sender)
	if err != nil {
		return nil, err
	}
	requester, err := s.continuationID(ctx, recipient)
	if err != nil {
		return nil, err
	}
	var answered []Handoff
	for _, h := range open {
		if h.FromSessionID == "" {
			continue
		}
		from, err := s.continuationID(ctx, h.FromSessionID)
		if err != nil {
			return nil, err
		}
		to, err := s.continuationID(ctx, h.ToSessionID)
		if err != nil {
			return nil, err
		}
		if from == requester && to == replier {
			answered = append(answered, h)
		}
	}
	return answered, nil
}

func closeAnsweredHandoffs(ctx context.Context, store *Store, cfg Config, opts PeerMessageOptions, answered []Handoff, reply PeerMessageResult) error {
	var errs []error
	for _, h := range answered {
		errs = append(errs, closeAnsweredHandoff(ctx, store, cfg, opts, h, reply))
	}
	return errors.Join(errs...)
}

func closeAnsweredHandoff(ctx context.Context, store *Store, cfg Config, opts PeerMessageOptions, h Handoff, reply PeerMessageResult) error {
	notify, err := store.continuationID(ctx, h.ThenNotifySessionID)
	if err != nil {
		return err
	}
	requester, err := store.continuationID(ctx, reply.TargetSession.ID)
	if err != nil {
		return err
	}
	if notify != requester {
		if _, err := sendCompletionEnvelope(ctx, store, cfg, h, "", nil, opts); err != nil {
			return fmt.Errorf("notify completion of handoff %q: %w", h.ID, err)
		}
	}
	_, err = store.CompleteHandoff(ctx, h.ID, "", nil, reply.Message.ID)
	return err
}

func sendCompletionEnvelope(ctx context.Context, store *Store, cfg Config, h Handoff, proof string, pointers []string, via PeerMessageOptions) (PeerMessageResult, error) {
	return SendPeerMessage(ctx, store, cfg, PeerMessageOptions{
		DBPath:      via.DBPath,
		LocalHost:   via.LocalHost,
		Sender:      h.ToSessionID,
		Target:      h.ThenNotifySessionID,
		Body:        FormatHandoffEnvelope(h, proof, pointers),
		Kind:        messageKindHandoffDone,
		Wake:        true,
		SSHRunner:   via.SSHRunner,
		WakeRunner:  via.WakeRunner,
		LiveAdapter: via.LiveAdapter,
		Now:         via.Now,
	})
}

func CompleteAndNotifyHandoff(ctx context.Context, store *Store, cfg Config, opts CompleteHandoffOptions) (Handoff, PeerMessageResult, error) {
	h, err := store.GetHandoff(ctx, opts.ID)
	if err != nil {
		return Handoff{}, PeerMessageResult{}, err
	}
	if h.Status != HandoffStatusOpen {
		return h, PeerMessageResult{}, fmt.Errorf("handoff %q is already %s", h.ID, h.Status)
	}
	msgRes, err := sendCompletionEnvelope(ctx, store, cfg, h, opts.Proof, opts.Pointers, PeerMessageOptions{
		DBPath:      opts.DBPath,
		LocalHost:   opts.LocalHost,
		SSHRunner:   opts.SSHRunner,
		WakeRunner:  opts.WakeRunner,
		LiveAdapter: opts.LiveAdapter,
		Now:         opts.Now,
	})
	if err != nil {
		return h, msgRes, err
	}
	updated, err := store.CompleteHandoff(ctx, h.ID, opts.Proof, opts.Pointers, msgRes.Message.ID)
	if err != nil {
		return h, msgRes, err
	}
	return updated, msgRes, nil
}

type RemoteMessageParams struct {
	Namespace  string
	Target     string
	Body       string
	MessageID  string
	Sender     string
	Wake       bool
	NeedsOwner bool
	Attach     []string
}

func ForwardRemoteMessage(ctx context.Context, sshRunner SSHRunner, host HostConfig, p RemoteMessageParams) (string, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	if host.SSH == "" {
		return "", fmt.Errorf("host %q has no ssh destination", host.Name)
	}
	args := []string{"rel"}
	if p.Namespace != "" {
		args = append(args, "--namespace", p.Namespace)
	}
	args = append(args, "message", "send", p.Target)
	if p.MessageID != "" {
		args = append(args, "--message-id", p.MessageID)
	}
	if p.Sender != "" {
		args = append(args, "--from", p.Sender)
	}
	if p.Wake {
		args = append(args, "--wake")
	}
	if p.NeedsOwner {
		args = append(args, "--needs-owner")
	}
	var stdin io.Reader
	if len(p.Attach) > 0 {
		tarData, err := PackAttachmentsTar(p.Attach)
		if err != nil {
			return "", err
		}
		stdin = bytes.NewReader(tarData)
		args = append(args, "--attach-tar")
	}
	args = append(args, "--", p.Body)

	out, err := sshRunner.RunSSH(ctx, host.SSH, args, stdin)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		return p.MessageID, nil
	}
	first := strings.TrimSpace(lines[0])
	if first == "" {
		return p.MessageID, nil
	}
	return first, nil
}
