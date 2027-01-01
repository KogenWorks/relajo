package runner

import (
	"context"
	"io"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	DefaultHangTimeout  = 2 * time.Hour
	DefaultDrainTimeout = 5 * time.Second
	hangStopGrace       = time.Second
	forcedExitWait      = time.Second
	maxHangCheckPeriod  = time.Second
	hangGuardExitCode   = 124
	timeoutExitCode     = 124
	forcedStopExitCode  = 137
)

type jobEnding int

const (
	endedByItself jobEnding = iota
	endedByHangGuard
	endedByTimeout
	endedByShutdown
)

type jobExit struct {
	ending    jobEnding
	abandoned bool
	err       error
}

type outputClock struct {
	last atomic.Pointer[time.Time]
}

func newOutputClock() *outputClock {
	clock := &outputClock{}
	clock.touch()
	return clock
}

func (c *outputClock) touch() {
	now := time.Now()
	c.last.Store(&now)
}

func (c *outputClock) silence() time.Duration {
	return time.Since(*c.last.Load())
}

func (c *outputClock) watch(w io.Writer) io.Writer {
	return clockedWriter{clock: c, inner: w}
}

type clockedWriter struct {
	clock *outputClock
	inner io.Writer
}

func (w clockedWriter) Write(p []byte) (int, error) {
	w.clock.touch()
	return w.inner.Write(p)
}

func (s *Server) superviseJob(ctx context.Context, pgid int, waited <-chan error, clock *outputClock, jobTimeout time.Duration) jobExit {
	hangTimeout := s.hangTimeout()
	var timeoutCh <-chan time.Time
	if jobTimeout > 0 {
		hangTimeout = max(hangTimeout, jobTimeout)
		timer := time.NewTimer(jobTimeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}
	check := time.NewTicker(max(min(hangTimeout/4, maxHangCheckPeriod), time.Millisecond))
	defer check.Stop()
	for {
		select {
		case err := <-waited:
			return jobExit{ending: endedByItself, err: err}
		case <-ctx.Done():
			return stopProcessGroup(endedByShutdown, pgid, waited, s.drainTimeout())
		case <-timeoutCh:
			return stopProcessGroup(endedByTimeout, pgid, waited, hangStopGrace)
		case <-check.C:
			if clock.silence() >= hangTimeout {
				return stopProcessGroup(endedByHangGuard, pgid, waited, hangStopGrace)
			}
		}
	}
}

func stopProcessGroup(ending jobEnding, pgid int, waited <-chan error, grace time.Duration) jobExit {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	select {
	case err := <-waited:
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return jobExit{ending: ending, err: err}
	case <-time.After(grace):
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	select {
	case err := <-waited:
		return jobExit{ending: ending, err: err}
	case <-time.After(forcedExitWait):
		return jobExit{ending: ending, abandoned: true}
	}
}
