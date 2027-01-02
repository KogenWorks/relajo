package runner

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFleetSnapshotBoundAndFull(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Now().Unix()
	const activeJobs = 120
	const endedJobs = 40
	const extraSessions = 120
	for i := range activeJobs {
		id := fmt.Sprintf("job-active-%03d", i)
		_, err := store.DB.ExecContext(ctx,
			`INSERT INTO jobs (id, capability, command_json, cwd, status, tier, created_at, updated_at) VALUES (?, 'claude', '["true"]', '/', 'running', 'cheap', ?, ?)`,
			id, now-int64(i), now-int64(i))
		if err != nil {
			t.Fatalf("insert active job %s: %v", id, err)
		}
	}
	for i := range endedJobs {
		id := fmt.Sprintf("job-ended-%03d", i)
		_, err := store.DB.ExecContext(ctx,
			`INSERT INTO jobs (id, capability, command_json, cwd, status, tier, created_at, finished_at, updated_at) VALUES (?, 'claude', '["true"]', '/', 'finished', 'cheap', ?, ?, ?)`,
			id, now-int64(200+i), now-int64(100+i), now-int64(100+i))
		if err != nil {
			t.Fatalf("insert ended job %s: %v", id, err)
		}
	}
	for i := range extraSessions {
		id := fmt.Sprintf("sess-old-%03d", i)
		_, err := store.DB.ExecContext(ctx,
			`INSERT INTO sessions (id, harness, state, started_at, last_entry_at, last_activity_at, created_at, updated_at) VALUES (?, 'claude', 'idle', ?, ?, ?, ?, ?)`,
			id, now-int64(86400*10+i), now-int64(86400*10+i), now-int64(86400*10+i), now-int64(86400*10+i), now-int64(86400*10+i))
		if err != nil {
			t.Fatalf("insert session %s: %v", id, err)
		}
	}

	cases := []struct {
		name      string
		localOnly bool
		full      bool
	}{
		{name: "default bounded", localOnly: false, full: false},
		{name: "local bounded", localOnly: true, full: false},
		{name: "full unbounded", localOnly: false, full: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := FleetQuery{Store: store, Config: Config{}, LocalOnly: tc.localOnly, Full: tc.full}.Snapshot(ctx)
			if err != nil {
				t.Fatalf("snapshot: %v", err)
			}
			var jsonl bytes.Buffer
			if err := snap.WriteJSONL(&jsonl); err != nil {
				t.Fatalf("write jsonl: %v", err)
			}
			text := snap.Text() + "\n"
			if tc.full {
				if snap.OmittedNodes != 0 {
					t.Fatalf("got omitted=%d, want 0", snap.OmittedNodes)
				}
				wantTotal := activeJobs + endedJobs + extraSessions
				if len(snap.Nodes) != wantTotal {
					t.Fatalf("got %d nodes, want %d", len(snap.Nodes), wantTotal)
				}
				if jsonl.Len() <= fleetMaxOutputBytes {
					t.Fatalf("got full jsonl %d bytes, want > %d", jsonl.Len(), fleetMaxOutputBytes)
				}
				if strings.Contains(text, "truncated:") {
					t.Fatalf("got unexpected truncation footer in full text")
				}
				return
			}
			if jsonl.Len() >= fleetMaxOutputBytes {
				t.Fatalf("got jsonl %d bytes, want < %d", jsonl.Len(), fleetMaxOutputBytes)
			}
			if len(text) >= fleetMaxOutputBytes {
				t.Fatalf("got text %d bytes, want < %d", len(text), fleetMaxOutputBytes)
			}
			if snap.OmittedNodes == 0 {
				t.Fatalf("got omitted=0, want > 0")
			}
			if !strings.Contains(text, "truncated:") {
				t.Fatalf("got text without truncation footer: %s", text)
			}
			if !strings.Contains(jsonl.String(), `"type":"truncated"`) {
				t.Fatalf("got jsonl without truncated record")
			}
			for _, node := range snap.Nodes {
				if node.Status == JobStatusFinished || node.Status == JobStatusFailed {
					t.Fatalf("got ended node %s in saturated active fleet", node.ID)
				}
			}
		})
	}
}

type captureSSHRunner struct {
	args []string
}

func (c *captureSSHRunner) RunSSH(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, error) {
	c.args = append([]string(nil), args...)
	return []byte(`{"type":"host","name":"farbox","location":"remote","reachable":true,"capabilities":[]}` + "\n"), nil
}

func TestFleetInspectRemotePassesFullFlag(t *testing.T) {
	cases := []struct {
		name     string
		full     bool
		wantFull bool
	}{
		{name: "default omits full flag", full: false, wantFull: false},
		{name: "full includes full flag", full: true, wantFull: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ssh := &captureSSHRunner{}
			q := FleetQuery{SSHRunner: ssh, Full: tc.full}
			if _, _, _, err := q.inspectRemote(context.Background(), HostConfig{SSH: "bot@farbox"}); err != nil {
				t.Fatalf("inspectRemote: %v", err)
			}
			cmd := strings.Join(ssh.args, " ")
			gotFull := strings.Contains(cmd, "--full")
			if gotFull != tc.wantFull {
				t.Fatalf("got args %q (has --full=%v), want %v", cmd, gotFull, tc.wantFull)
			}
		})
	}
}
