package runner

import (
	"errors"
	"syscall"
	"time"
)

const killedGroupExitTimeout = 5 * time.Second

func KillProcessGroup(pgid int, pid int, expectedStartTime string) (bool, error) {
	if pgid <= 0 {
		if pid > 0 {
			pgid = pid
		} else {
			return false, nil
		}
	}
	if expectedStartTime != "" {
		checkPID := pid
		if checkPID <= 0 {
			checkPID = pgid
		}
		actual, err := ProcessStartTime(checkPID)
		if err != nil {
			return false, nil
		}
		if actual != expectedStartTime {
			return false, nil
		}
	}
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return false, nil
		}
		return false, err
	}
	if waitForProcessGroupExit(pgid, 300*time.Millisecond) {
		return true, nil
	}
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return true, err
	}
	waitForProcessGroupExit(pgid, killedGroupExitTimeout)
	return true, nil
}

func waitForProcessGroupExit(pgid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}
