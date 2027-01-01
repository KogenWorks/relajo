//go:build linux

package runner

import (
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func readHostResources(_ context.Context, workDir string) (HostResources, error) {
	var res HostResources
	var st syscall.Statfs_t
	if err := syscall.Statfs(workDir, &st); err == nil {
		res.FreeDiskBytes = int64(st.Bavail) * int64(st.Bsize)
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		res.TotalMemoryBytes, res.FreeMemoryBytes = parseLinuxMeminfo(string(data))
	}
	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		res.LoadAverage = parseLinuxLoadavg(string(data))
	}
	return res, nil
}

func parseLinuxLoadavg(content string) float64 {
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func parseLinuxMeminfo(content string) (totalBytes, freeBytes int64) {
	var memFree int64
	var memAvailable int64
	var hasAvailable bool
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil || kb < 0 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalBytes = kb * 1024
		case "MemAvailable:":
			memAvailable = kb * 1024
			hasAvailable = true
		case "MemFree:":
			memFree = kb * 1024
		}
	}
	if hasAvailable {
		return totalBytes, memAvailable
	}
	return totalBytes, memFree
}
