package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
)

const (
	sshControlPersistSeconds = 60
	sshControlDirPrefix      = "/tmp/rel-ssh-"
	sshControlDirMode        = 0o700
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
