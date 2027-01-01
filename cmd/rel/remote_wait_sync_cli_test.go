package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteHostWaitAndListSync(t *testing.T) {
	relBin := buildTestRelBinary(t)
	root := t.TempDir()

	remoteHome := filepath.Join(root, "remote")
	remoteDB := filepath.Join(remoteHome, "data", "relajo.db")
	remoteCfg := writeHostConfig(t, remoteHome, fmt.Sprintf("db = %q\n", remoteDB))

	localHome := filepath.Join(root, "local")
	localDB := filepath.Join(localHome, "data", "relajo.db")
	writeHostConfig(t, localHome, fmt.Sprintf(`
db = %q

[hosts.worker]
ssh = "bot@worker.local"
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

	addOut, errOut, err := runRelCLI(
		t,
		localEnv,
		relBin,
		"--db", localDB,
		"job", "add",
		"--capability", "browser",
		"--",
		"sh", "-c", "sleep 0.15; echo synced-ok",
	)
	if err != nil {
		t.Fatalf("remote job add failed: %v out=%s err=%s", err, addOut, errOut)
	}
	jobID := strings.TrimSpace(addOut)
	if !strings.HasPrefix(jobID, "job-") {
		t.Fatalf("got job id %q, want job-* prefix", jobID)
	}

	waitOut, waitErr, err := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "wait", "--timeout", "10s", jobID)
	if err != nil {
		t.Fatalf("local job wait failed: %v out=%s err=%s", err, waitOut, waitErr)
	}
	if !strings.Contains(waitOut, "status=finished") || !strings.Contains(waitOut, "synced-ok") {
		t.Fatalf("got wait output %q, want status=finished and synced-ok", waitOut)
	}

	listOut, listErr, err := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "list")
	if err != nil {
		t.Fatalf("local job list failed: %v out=%s err=%s", err, listOut, listErr)
	}
	if !strings.Contains(listOut, jobID) || !strings.Contains(listOut, "status=finished") || !strings.Contains(listOut, "synced-ok") {
		t.Fatalf("got list output %q, want %s status=finished synced-ok", listOut, jobID)
	}

	addOut2, errOut2, err := runRelCLI(
		t,
		localEnv,
		relBin,
		"--db", localDB,
		"job", "add",
		"--capability", "browser",
		"--",
		"sh", "-c", "echo list-synced-ok",
	)
	if err != nil {
		t.Fatalf("second remote job add failed: %v out=%s err=%s", err, addOut2, errOut2)
	}
	jobID2 := strings.TrimSpace(addOut2)

	var seenFinished bool
	for range 100 {
		out2, _, listErr2 := runRelCLI(t, localEnv, relBin, "--db", localDB, "job", "list")
		if listErr2 == nil && strings.Contains(out2, jobID2) && strings.Contains(out2, "list-synced-ok") && strings.Contains(out2, "status=finished") {
			seenFinished = true
			break
		}
	}
	if !seenFinished {
		t.Fatalf("rel job list did not observe completion of remote job %s", jobID2)
	}
}
