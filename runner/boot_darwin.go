//go:build darwin

package runner

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

func BootSessionID() (string, error) {
	id, err := syscall.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", errors.New("empty boot session uuid")
	}
	return id, nil
}

func hostBootTime() (int64, error) {
	booted, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0, err
	}
	return int64(booted.Sec), nil
}
