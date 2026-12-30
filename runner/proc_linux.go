//go:build linux

package runner

import (
	"fmt"
	"os"
	"strings"
)

func ProcessStartTime(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	s := string(data)
	closeParen := strings.LastIndexByte(s, ')')
	if closeParen < 0 || closeParen+1 >= len(s) {
		return "", fmt.Errorf("unexpected /proc/%d/stat format", pid)
	}
	fields := strings.Fields(s[closeParen+1:])
	if len(fields) < 20 {
		return "", fmt.Errorf("short /proc/%d/stat for pid %d", pid, pid)
	}
	return fields[19], nil
}
