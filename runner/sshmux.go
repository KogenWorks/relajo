package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

const (
	sshControlPersistSeconds = 60
	sshControlDirPrefix      = "/tmp/rel-ssh-"
	sshControlDirMode        = 0o700
	sshConnectTimeoutSeconds = 10
	sshAliveIntervalSeconds  = 5
	sshAliveCountMax         = 3
)

func sshControlDir() (string, error) {
	uid := os.Getuid()
	dir := fmt.Sprintf("%s%d", sshControlDirPrefix, uid)
	if err := os.Mkdir(dir, sshControlDirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("create ssh control directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("inspect ssh control directory: %w", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode().Perm() != sshControlDirMode || !ok || int(stat.Uid) != uid {
		return "", fmt.Errorf("ssh control directory %s: got mode %v, want a directory with mode %v owned by uid %d", dir, info.Mode(), fs.FileMode(sshControlDirMode), uid)
	}
	return dir, nil
}

func sshMultiplexArgs() ([]string, error) {
	dir, err := sshControlDir()
	if err != nil {
		return nil, err
	}
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPath=" + filepath.Join(dir, "%C"),
		"-o", fmt.Sprintf("ControlPersist=%d", sshControlPersistSeconds),
		"-o", fmt.Sprintf("ConnectTimeout=%d", sshConnectTimeoutSeconds),
		"-o", fmt.Sprintf("ServerAliveInterval=%d", sshAliveIntervalSeconds),
		"-o", fmt.Sprintf("ServerAliveCountMax=%d", sshAliveCountMax),
	}, nil
}

func CloseSSHConnections(ctx context.Context, cfg Config) error {
	options, err := sshMultiplexArgs()
	if err != nil {
		return err
	}
	var failures []error
	for _, alias := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		destination := cfg.Hosts[alias].SSH
		if destination == "" {
			continue
		}
		control := func(operation string) error {
			args := append(slices.Clone(options), "-O", operation, destination)
			return exec.CommandContext(ctx, "ssh", args...).Run()
		}
		if control("check") != nil {
			continue
		}
		if err := control("stop"); err != nil {
			failures = append(failures, fmt.Errorf("close ssh connection to host %q: %w", alias, err))
		}
	}
	return errors.Join(failures...)
}

func sshMasterMarkerPath(dir, destination string) string {
	sum := sha256.Sum256([]byte(destination))
	return filepath.Join(dir, "master-"+hex.EncodeToString(sum[:8]))
}

func sshMasterRecent(dir, destination string) bool {
	info, err := os.Lstat(sshMasterMarkerPath(dir, destination))
	return err == nil && time.Since(info.ModTime()) < sshControlPersistSeconds*time.Second
}

func markSSHMaster(dir, destination string) error {
	path := sshMasterMarkerPath(dir, destination)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("mark ssh master: %w", err)
	}
	now := time.Now()
	return errors.Join(file.Close(), os.Chtimes(path, now, now))
}

func lockSSHMaster(dir, destination string) (func() error, error) {
	sum := sha256.Sum256([]byte(destination))
	file, err := os.OpenFile(filepath.Join(dir, "lock-"+hex.EncodeToString(sum[:8])), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open ssh master lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(fmt.Errorf("lock ssh master: %w", err), file.Close())
	}
	return file.Close, nil
}
