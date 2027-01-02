package runner

import (
	"bufio"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestKillProcessGroupReturnsAfterKilledGroupIsGone(t *testing.T) {
	t.Parallel()
	for range 5 {
		worker := exec.Command("/bin/sh", "-c", "trap '' TERM; sleep 60 & echo $!; wait")
		worker.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		stdout, err := worker.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		leader := worker.Process.Pid
		t.Cleanup(func() { _ = syscall.Kill(-leader, syscall.SIGKILL) })
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		child, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			t.Fatal(err)
		}
		reaped := make(chan error, 1)
		go func() { reaped <- worker.Wait() }()

		stopped, err := KillProcessGroup(leader, leader, "")
		for _, pid := range []int{leader, child} {
			if probe := syscall.Kill(pid, 0); !errors.Is(probe, syscall.ESRCH) {
				t.Errorf("signal 0 to pid %d after stop: got %v, want %v", pid, probe, syscall.ESRCH)
			}
		}
		<-reaped
		if !stopped || err != nil {
			t.Fatalf("KillProcessGroup: got %v, %v, want true, nil", stopped, err)
		}
	}
}
