package runner

import (
	"errors"
	"syscall"
	"time"
)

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
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); errors.Is(err, syscall.ESRCH) {
			return true, nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return true, err
	}
	return true, nil
}
