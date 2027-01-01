package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

type seededStatusJob struct {
	id, status, host string
}

func seedStatusJobs(t *testing.T, dbPath string, jobs []seededStatusJob) {
	t.Helper()
	store, err := runner.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.AddCapability(t.Context(), "default", 1); err != nil {
		t.Fatal(err)
	}
	for _, job := range jobs {
		if _, err := store.AddJob(t.Context(), runner.AddJobParams{
			ID:         job.id,
			Namespace:  runner.DefaultNamespace,
			Capability: "default",
			Command:    []string{"true"},
			Cwd:        "/w",
			Host:       job.host,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.ExecContext(t.Context(), `UPDATE jobs SET status = ? WHERE id = ?`, job.status, job.id); err != nil {
			t.Fatal(err)
		}
	}
}

func listedJobIDs(out string) []string {
	var ids []string
	for line := range strings.Lines(out) {
		if id, rest, found := strings.Cut(line, ":"); found && strings.HasPrefix(id, "job-") && strings.Contains(rest, " note: ") {
			ids = append(ids, id)
		}
	}
	return ids
}

func TestJobListStatusFilter(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	seedStatusJobs(t, dbPath, []seededStatusJob{
		{id: "job-failed-1", status: runner.JobStatusFailed},
		{id: "job-failed-2", status: runner.JobStatusFailed},
		{id: "job-running-1", status: runner.JobStatusRunning},
		{id: "job-finished-1", status: runner.JobStatusFinished},
		{id: "job-unreachable-1", status: runner.JobStatusUnreachable},
		{id: "job-queued-1", status: runner.JobStatusQueued},
	})

	for _, tc := range []struct {
		name   string
		args   []string
		want   []string
		notice string
	}{
		{name: "queued", args: []string{"--status", "queued"}, want: []string{"job-queued-1"}},
		{name: "running", args: []string{"--status", "running"}, want: []string{"job-running-1"}},
		{name: "finished", args: []string{"--status", "finished"}, want: []string{"job-finished-1"}},
		{name: "failed", args: []string{"--status", "failed"}, want: []string{"job-failed-2", "job-failed-1"}},
		{name: "unreachable", args: []string{"--status", "unreachable"}, want: []string{"job-unreachable-1"}},
		{name: "limit counts matching jobs", args: []string{"--status", "failed", "--limit", "1"}, want: []string{"job-failed-2"}, notice: "showing 1 of 2"},
		{name: "other namespace is empty", args: []string{"--status", "failed", "--namespace", "other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runBoundCLI(t, append([]string{"--db", dbPath, "job", "list"}, tc.args...)...)
			if err != nil {
				t.Fatalf("got error %v, want nil, out=%s", err, out)
			}
			if got := listedJobIDs(out); !slices.Equal(got, tc.want) {
				t.Fatalf("got ids %v, want %v", got, tc.want)
			}
			if !strings.Contains(out, tc.notice) {
				t.Fatalf("got output %q, want %q", out, tc.notice)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		status string
		want   []string
	}{
		{name: "json matches", status: "failed", want: []string{"job-failed-2", "job-failed-1"}},
		{name: "json empty", status: "queued", want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--db", dbPath, "job", "list", "--json", "--status", tc.status}
			if len(tc.want) == 0 {
				args = append(args, "--namespace", "other")
			}
			out, err := runBoundCLI(t, args...)
			if err != nil {
				t.Fatalf("got error %v, want nil, out=%s", err, out)
			}
			var entries []struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal([]byte(out), &entries); err != nil {
				t.Fatalf("got output %q, want JSON array: %v", out, err)
			}
			got := []string{}
			for _, entry := range entries {
				got = append(got, entry.ID)
			}
			if entries == nil || !slices.Equal(got, tc.want) {
				t.Fatalf("got output %q, want ids %v", out, tc.want)
			}
		})
	}
}

func TestJobListRejectsUnknownStatus(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	for _, tc := range []struct {
		name  string
		value string
	}{
		{name: "synonym", value: "done"},
		{name: "empty", value: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runBoundCLI(t, "--db", dbPath, "job", "list", "--status", tc.value)
			if !errors.Is(err, errReported) {
				t.Fatalf("got error %v, want %v", err, errReported)
			}
			for _, word := range []string{fmt.Sprintf("%q", tc.value), "queued", "running", "finished", "failed", "unreachable"} {
				if !strings.Contains(out, word) {
					t.Fatalf("got output %q, want it to name %s", out, word)
				}
			}
		})
	}
}

func TestJobListStatusFiltersRefreshedRemoteJobs(t *testing.T) {
	relBin := buildTestRelBinary(t)
	home := t.TempDir()
	writeHostConfig(t, home, "[hosts.worker]\nssh = \"bot@worker.local\"\ncapabilities = [\"browser\"]\n")
	dbPath := filepath.Join(home, "rel.db")
	seedStatusJobs(t, dbPath, []seededStatusJob{
		{id: "job-remote-1", status: runner.JobStatusRunning, host: "worker"},
		{id: "job-remote-2", status: runner.JobStatusRunning, host: "worker"},
	})
	binDir := t.TempDir()
	calls := filepath.Join(binDir, "ssh.log")
	reply := filepath.Join(binDir, "reply.jsonl")
	var lines strings.Builder
	for _, id := range []string{"job-remote-1", "job-remote-2"} {
		fmt.Fprintf(&lines, `{"path":%q,"line":0,"column":0,"level":"note","message":"status=finished capability=default exit_code=0"}`+"\n", id)
	}
	if err := os.WriteFile(reply, []byte(lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\necho call >> %q\nexec cat %q\n", calls, reply)
	if err := os.WriteFile(filepath.Join(binDir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home, "PATH=" + binDir + string(os.PathListSeparator) + "/usr/bin:/bin"}

	for _, tc := range []struct {
		name   string
		status string
		want   []string
		calls  int
	}{
		{name: "stale running is not listed", status: "running", calls: 1},
		{name: "refreshed status is listed", status: "finished", want: []string{"job-remote-2", "job-remote-1"}, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, err := runRelCLI(t, env, relBin, "--db", dbPath, "job", "list", "--status", tc.status)
			if err != nil {
				t.Fatalf("got error %v, want nil, out=%s err=%s", err, out, errOut)
			}
			if got := listedJobIDs(out); !slices.Equal(got, tc.want) {
				t.Fatalf("got ids %v, want %v", got, tc.want)
			}
			log, err := os.ReadFile(calls)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(log), "call"); got != tc.calls {
				t.Fatalf("got %d ssh calls, want %d", got, tc.calls)
			}
		})
	}
}
