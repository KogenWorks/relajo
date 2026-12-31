package runner

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

const (
	serveLockSuffix = ".serve.lock"
	probeLockSuffix = ".serve.probe.lock"
)

func lockFile(path string, how int) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, privateFileMode)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), how); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func HoldServeLock(dbPath string) (func() error, error) {
	absolute, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}
	file, err := lockFile(absolute+serveLockSuffix, syscall.LOCK_SH)
	if err != nil {
		return nil, err
	}
	return file.Close, nil
}

func ServeRunning(dbPath string) (running bool, err error) {
	probe, err := lockFile(dbPath+probeLockSuffix, syscall.LOCK_EX)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, probe.Close()) }()
	file, err := lockFile(dbPath+serveLockSuffix, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, file.Close()
}
