package runner

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func startDetached(binary string, args []string, output *os.File) (err error) {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, devNull.Close()) }()
	if output == nil {
		output = devNull
	}
	cmd := exec.Command(binary, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = devNull
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
