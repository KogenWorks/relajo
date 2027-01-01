package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

const peerSocketWriteTimeout = 10 * time.Second

var ErrPeerSocketUnreachable = errors.New("nothing accepts connections on the peer socket")

type UnixSocketAdapter struct{}

type peerSocketLine struct {
	Type    string            `json:"type"`
	Message peerSocketMessage `json:"message"`
}

type peerSocketMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (UnixSocketAdapter) SupportsNativeLive(string) bool {
	return false
}

func (UnixSocketAdapter) SendNativeLive(_ context.Context, sess Session, _ string) error {
	return fmt.Errorf("harness %q has no native live send", sess.Harness)
}

func (UnixSocketAdapter) SendPeerSocket(ctx context.Context, sess Session, payload string) error {
	line, err := json.Marshal(peerSocketLine{Type: "user", Message: peerSocketMessage{Role: "user", Content: payload}})
	if err != nil {
		return err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sess.PeerSocket)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrPeerSocketUnreachable, err)
	}
	deadline := time.Now().Add(peerSocketWriteTimeout)
	if fromContext, ok := ctx.Deadline(); ok && fromContext.Before(deadline) {
		deadline = fromContext
	}
	if err := conn.SetWriteDeadline(deadline); err != nil {
		return errors.Join(err, conn.Close())
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return errors.Join(err, conn.Close())
	}
	_ = conn.Close()
	return nil
}
