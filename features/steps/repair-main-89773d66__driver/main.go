package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/KogenWorks/relajo/runner"
)

const trials = 5

func main() {
	survivors := 0
	for range trials {
		alive, err := stopStubbornWorker()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		survivors += alive
	}
	fmt.Printf("trials=%d survivors=%d\n", trials, survivors)
}

func stopStubbornWorker() (int, error) {
	worker := exec.Command("/bin/sh", "-c", "trap '' TERM; sleep 60 & echo $!; wait")
	worker.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := worker.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := worker.Start(); err != nil {
		return 0, err
	}
	leader := worker.Process.Pid
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		return 0, errors.Join(err, syscall.Kill(-leader, syscall.SIGKILL), worker.Wait())
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		return 0, errors.Join(err, syscall.Kill(-leader, syscall.SIGKILL), worker.Wait())
	}
	reaped := make(chan error, 1)
	go func() { reaped <- worker.Wait() }()

	stopped, err := runner.KillProcessGroup(leader, leader, "")
	alive := 0
	for _, pid := range []int{leader, child} {
		if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			alive++
		}
	}
	<-reaped
	if err != nil {
		return 0, err
	}
	if !stopped {
		return 0, errors.New("KillProcessGroup: got false, want true")
	}
	return alive, nil
}
