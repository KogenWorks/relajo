package runner

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"
)

const (
	queueSocketSuffix        = ".wake.sock"
	queueSocketNetwork       = "unixgram"
	queueSignalWriteDeadline = 100 * time.Millisecond
)

func signalJobQueued(dbPath string) {
	conn, err := net.Dial(queueSocketNetwork, dbPath+queueSocketSuffix)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetWriteDeadline(time.Now().Add(queueSignalWriteDeadline)); err != nil {
		return
	}
	_, _ = conn.Write([]byte{1})
}

type queueListener struct {
	conn    *net.UnixConn
	queued  chan struct{}
	readers sync.WaitGroup
}

func listenForQueuedJobs(dbPath string, logf func(string, ...any)) (*queueListener, error) {
	path := dbPath + queueSocketSuffix
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	conn, err := net.ListenUnixgram(queueSocketNetwork, &net.UnixAddr{Name: path, Net: queueSocketNetwork})
	if err != nil {
		return nil, err
	}
	l := &queueListener{conn: conn, queued: make(chan struct{}, 1)}
	l.readers.Add(1)
	go func() {
		defer l.readers.Done()
		signal := make([]byte, 1)
		for {
			if _, err := conn.Read(signal); err != nil {
				if !errors.Is(err, net.ErrClosed) {
					logf("wake socket failed, polling only: %v", err)
				}
				return
			}
			select {
			case l.queued <- struct{}{}:
			default:
			}
		}
	}()
	return l, nil
}

func (l *queueListener) close() error {
	err := l.conn.Close()
	l.readers.Wait()
	return err
}
