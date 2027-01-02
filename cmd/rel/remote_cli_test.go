package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

func buildTestRelBinary(t *testing.T) string {
	t.Helper()
	binPath := filepath.Join(t.TempDir(), "rel")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}
	return binPath
}

func setupFakeSSH(t *testing.T, relBin, remoteDB, remoteCfg, logFile string) string {
	t.Helper()
	binDir := t.TempDir()
	sshPath := filepath.Join(binDir, "ssh")
	script := fmt.Sprintf(`#!/bin/sh
while [ "$1" = "-o" ]; do shift 2; done
dest="$1"
shift
echo "$dest :: $*" >> %q
HOME=%q exec sh -c "$*"
`, logFile, filepath.Dir(filepath.Dir(filepath.Dir(remoteCfg))))
	_ = relBin
	_ = remoteDB
	if err := os.WriteFile(sshPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake ssh: %v", err)
	}
	return binDir
}

func writeHostConfig(t *testing.T, homeDir, content string) string {
	t.Helper()
	cfgDir := filepath.Join(homeDir, ".config", "relajo")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("MkdirAll config dir: %v", err)
	}
	cfgPath := filepath.Join(cfgDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile config: %v", err)
	}
	return cfgPath
}

func runRelCLI(t *testing.T, env []string, bin string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func startRelServe(t *testing.T, env []string, bin string, dbPath string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, "--db", dbPath, "serve", "--poll", "30ms", "--lease", "10s")
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start rel serve: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
	})
}

func waitForRecordedJobProcess(t *testing.T, dbPath, jobID string) {
	t.Helper()
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	}()
	deadline := time.Now().Add(subprocessHangGuard)
	for {
		job, err := store.GetJob(t.Context(), jobID)
		if err != nil {
			t.Fatalf("get job %s: %v", jobID, err)
		}
		if job.PID.Valid {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("got job %s status=%s without a recorded process after %s, want a recorded pid", jobID, job.Status, subprocessHangGuard)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func TestRemoteDispatchListAttachStopAndRefusal(t *testing.T) {
	relBin := buildTestRelBinary(t)
	root := t.TempDir()

	remoteHome := filepath.Join(root, "remote")
	remoteDB := filepath.Join(remoteHome, "data", "relajo.db")
	remoteCfg := writeHostConfig(t, remoteHome, fmt.Sprintf("db = %q\n", remoteDB))
	remoteWorkDir := filepath.Join(remoteHome, "work")
	if err := os.MkdirAll(remoteWorkDir, 0o755); err != nil {
		t.Fatalf("MkdirAll remoteWorkDir: %v", err)
	}

	localHome := filepath.Join(root, "local")
	localDB := filepath.Join(localHome, "data", "relajo.db")
	writeHostConfig(t, localHome, fmt.Sprintf(`
db = %q

[hosts.browserhost]
ssh = "bot@browserhost.local"
capabilities = ["browser"]
`, localDB))

	sshLog := filepath.Join(root, "ssh.log")
	relDir := filepath.Dir(relBin)
	sshDir := setupFakeSSH(t, relBin, remoteDB, remoteCfg, sshLog)
	pathEnv := relDir + string(os.PathListSeparator) + sshDir + string(os.PathListSeparator) + os.Getenv("PATH")

	remoteEnv := []string{"HOME=" + remoteHome, "PATH=" + pathEnv}
	localEnv := []string{"HOME=" + localHome, "PATH=" + pathEnv}

	if out, errOut, err := runRelCLI(t, remoteEnv, relBin, "--db", remoteDB, "capability", "add", "browser", "--max", "1"); err != nil {
		t.Fatalf("remote capability add failed: %v out=%s err=%s", err, out, errOut)
	}
	startRelServe(t, remoteEnv, relBin, remoteDB)

	_, _, err := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "add", "--capability", "no-such-cap", "--", "echo", "hi")
	if err == nil {
		t.Fatalf("expected unknown capability to be refused, got nil error")
	}

	imgBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x01, 0x02, 0x03, 0x04}
	imgPath := filepath.Join(root, "shot.png")
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}
	copyOut := filepath.Join(root, "received.png")
	cwdOut := filepath.Join(root, "received.cwd")

	addOut, errOut, err := runRelCLI(
		t,
		localEnv,
		relBin,
		"--db", localDB,
		"job", "add",
		"--capability", "browser",
		"--cwd", remoteWorkDir,
		"--attach", imgPath,
		"--",
		"sh", "-c", fmt.Sprintf("pwd > %q && cp \"$RELAJO_ATTACHMENTS/shot.png\" %q", cwdOut, copyOut),
	)
	if err != nil {
		t.Fatalf("remote job add failed: %v out=%s err=%s", err, addOut, errOut)
	}
	jobID := strings.TrimSpace(addOut)
	if !strings.HasPrefix(jobID, "job-") {
		t.Fatalf("jobID = %q, want job-* prefix", jobID)
	}

	sshCalls, err := os.ReadFile(sshLog)
	if err != nil {
		t.Fatalf("read ssh log: %v", err)
	}
	if got := strings.Count(string(sshCalls), "\n"); got != 1 {
		t.Fatalf("ssh call count for add with attach = %d, want 1\nlog:\n%s", got, string(sshCalls))
	}

	listOut, errOut, err := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "list")
	if err != nil {
		t.Fatalf("local job list failed: %v out=%s err=%s", err, listOut, errOut)
	}
	if !strings.Contains(listOut, jobID) || !strings.Contains(listOut, "host=browserhost") {
		t.Fatalf("local job list = %q, want job id %q and host=browserhost", listOut, jobID)
	}

	deadline := time.Now().Add(subprocessHangGuard)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(copyOut); err == nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	gotImg, err := os.ReadFile(copyOut)
	if err != nil {
		t.Fatalf("read copied attachment: %v", err)
	}
	if !bytes.Equal(gotImg, imgBytes) {
		t.Fatalf("remote attachment bytes = %x, want %x", gotImg, imgBytes)
	}
	gotCwd, err := os.ReadFile(cwdOut)
	if err != nil {
		t.Fatalf("read remote cwd: %v", err)
	}
	wantRealCwd, err := filepath.EvalSymlinks(remoteWorkDir)
	if err != nil {
		wantRealCwd = remoteWorkDir
	}
	gotRealCwd, err := filepath.EvalSymlinks(strings.TrimSpace(string(gotCwd)))
	if err != nil {
		gotRealCwd = strings.TrimSpace(string(gotCwd))
	}
	if gotRealCwd != wantRealCwd {
		t.Fatalf("remote cwd = %q, want %q", gotRealCwd, wantRealCwd)
	}

	pidFile := filepath.Join(root, "stop.pid")
	stopAddOut, errOut, err := runRelCLI(
		t,
		localEnv,
		relBin,
		"--db", localDB,
		"job", "add",
		"--capability", "browser",
		"--",
		"sh", "-c", fmt.Sprintf("sleep 60 & echo $! > %q; wait", pidFile),
	)
	if err != nil {
		t.Fatalf("remote stop-target job add failed: %v out=%s err=%s", err, stopAddOut, errOut)
	}
	stopJobID := strings.TrimSpace(stopAddOut)

	var childPID int
	deadline = time.Now().Add(subprocessHangGuard)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(pidFile)
		if err == nil && strings.TrimSpace(string(data)) != "" {
			if p, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && p > 0 {
				childPID = p
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if childPID <= 0 {
		t.Fatalf("remote stop-target child pid was not recorded")
	}

	waitForRecordedJobProcess(t, remoteDB, stopJobID)
	stopOut, errOut, err := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "stop", stopJobID)
	if err != nil {
		t.Fatalf("local job stop failed: %v out=%s err=%s", err, stopOut, errOut)
	}
	if err := syscall.Kill(childPID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("remote child process %d still alive after stop: err=%v", childPID, err)
	}
}

func TestRemoteHostMaxOneAcrossTwoMachines(t *testing.T) {
	relBin := buildTestRelBinary(t)
	root := t.TempDir()

	remoteHome := filepath.Join(root, "remote")
	remoteDB := filepath.Join(remoteHome, "data", "relajo.db")
	remoteCfg := writeHostConfig(t, remoteHome, fmt.Sprintf("db = %q\n", remoteDB))

	machineAHome := filepath.Join(root, "machineA")
	machineADB := filepath.Join(machineAHome, "data", "relajo.db")
	writeHostConfig(t, machineAHome, fmt.Sprintf(`
db = %q

[hosts.browserhost]
ssh = "bot@browserhost.local"
capabilities = ["browser"]
`, machineADB))

	machineBHome := filepath.Join(root, "machineB")
	machineBDB := filepath.Join(machineBHome, "data", "relajo.db")
	writeHostConfig(t, machineBHome, fmt.Sprintf(`
db = %q

[hosts.browserhost]
ssh = "bot@browserhost.local"
capabilities = ["browser"]
`, machineBDB))

	sshLog := filepath.Join(root, "ssh.log")
	relDir := filepath.Dir(relBin)
	sshDir := setupFakeSSH(t, relBin, remoteDB, remoteCfg, sshLog)
	pathEnv := relDir + string(os.PathListSeparator) + sshDir + string(os.PathListSeparator) + os.Getenv("PATH")

	remoteEnv := []string{"HOME=" + remoteHome, "PATH=" + pathEnv}
	envA := []string{"HOME=" + machineAHome, "PATH=" + pathEnv}
	envB := []string{"HOME=" + machineBHome, "PATH=" + pathEnv}

	if out, errOut, err := runRelCLI(t, remoteEnv, relBin, "--db", remoteDB, "capability", "add", "browser", "--max", "1"); err != nil {
		t.Fatalf("remote capability add failed: %v out=%s err=%s", err, out, errOut)
	}
	startRelServe(t, remoteEnv, relBin, remoteDB)

	eventsFile := filepath.Join(root, "events.log")
	script := fmt.Sprintf(`label="$1"; echo "start:$label" >> %q; sleep 0.25; echo "end:$label" >> %q`, eventsFile, eventsFile)

	if out, errOut, err := runRelCLI(t, envA, relBin, "--db", machineADB, "job", "add", "--capability", "browser", "--", "sh", "-c", script, "sh", "A"); err != nil {
		t.Fatalf("machine A add failed: %v out=%s err=%s", err, out, errOut)
	}
	if out, errOut, err := runRelCLI(t, envB, relBin, "--db", machineBDB, "job", "add", "--capability", "browser", "--", "sh", "-c", script, "sh", "B"); err != nil {
		t.Fatalf("machine B add failed: %v out=%s err=%s", err, out, errOut)
	}

	deadline := time.Now().Add(subprocessHangGuard)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(eventsFile)
		if err == nil && len(strings.Split(strings.TrimSpace(string(data)), "\n")) >= 4 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	data, err := os.ReadFile(eventsFile)
	if err != nil {
		t.Fatalf("read events file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 4 {
		t.Fatalf("events = %v, want 4 lines", lines)
	}
	if (lines[0] == "start:A" && lines[1] == "end:A" && lines[2] == "start:B" && lines[3] == "end:B") ||
		(lines[0] == "start:B" && lines[1] == "end:B" && lines[2] == "start:A" && lines[3] == "end:A") {
		return
	}
	t.Fatalf("jobs overlapped: got events %v", lines)
}
