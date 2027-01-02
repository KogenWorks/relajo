package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const (
	sshTransportDropStatus = 255
	reconnectBackoff       = 2 * time.Second
)

func reconnectOnDrop(ctx context.Context, pause func(context.Context) error, connect func() error) error {
	for {
		err := connect()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != sshTransportDropStatus {
			return err
		}
		if err := pause(ctx); err != nil {
			return err
		}
	}
}

func (o *appOpts) pauseBeforeReconnect(sessionID string) func(context.Context) error {
	return func(ctx context.Context) error {
		if _, err := fmt.Fprintf(o.errOut, "%s:0:0: warning: ssh connection dropped, reconnecting in %s\n", sessionID, reconnectBackoff); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(reconnectBackoff):
			return nil
		}
	}
}
