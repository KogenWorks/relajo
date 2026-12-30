//go:build !linux

package runner

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func ProcessStartTime(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "", fmt.Errorf("empty start time for pid %d", pid)
	}
	return s, nil
}
