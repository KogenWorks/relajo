//go:build darwin

package runner

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

func readHostResources(ctx context.Context, workDir string) (HostResources, error) {
	var res HostResources
	var st syscall.Statfs_t
	if err := syscall.Statfs(workDir, &st); err == nil {
		res.FreeDiskBytes = int64(st.Bavail) * int64(st.Bsize)
	}
	var probes sync.WaitGroup
	probes.Go(func() {
		if out, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output(); err == nil {
			if n, parseErr := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); parseErr == nil && n > 0 {
				res.TotalMemoryBytes = n
			}
		}
	})
	probes.Go(func() {
		if out, err := exec.CommandContext(ctx, "vm_stat").Output(); err == nil {
			res.FreeMemoryBytes = parseDarwinVMStatFreeBytes(string(out))
		}
	})
	probes.Go(func() {
		if out, err := exec.CommandContext(ctx, "sysctl", "-n", "vm.loadavg").Output(); err == nil {
			res.LoadAverage = parseDarwinLoadavg(string(out))
		}
	})
	probes.Wait()
	return res, nil
}

func parseDarwinLoadavg(output string) float64 {
	trimmed := strings.Trim(strings.TrimSpace(output), "{}")
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func parseDarwinVMStatFreeBytes(output string) int64 {
	var pageSize int64 = 4096
	var freePages int64
	var inactivePages int64
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Mach Virtual Memory Statistics:") {
			if idx := strings.Index(line, "page size of "); idx >= 0 {
				rest := line[idx+len("page size of "):]
				if end := strings.IndexByte(rest, ' '); end > 0 {
					if n, err := strconv.ParseInt(rest[:end], 10, 64); err == nil && n > 0 {
						pageSize = n
					}
				}
			}
			continue
		}
		if strings.HasPrefix(line, "Pages free:") {
			freePages = parseVMStatCount(strings.TrimPrefix(line, "Pages free:"))
		} else if strings.HasPrefix(line, "Pages inactive:") {
			inactivePages = parseVMStatCount(strings.TrimPrefix(line, "Pages inactive:"))
		}
	}
	return (freePages + inactivePages) * pageSize
}

func parseVMStatCount(raw string) int64 {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}
