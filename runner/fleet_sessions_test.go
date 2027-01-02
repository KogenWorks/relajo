package runner

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFleetSessionsQueryDoesNotScanSessionHistory(t *testing.T) {
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "rel.db"))
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	plan := explainPlan(t, store, fleetSessionsQuery, 0, `["job"]`, `["session"]`)
	for _, want := range []string{"idx_sessions_activity", "idx_sessions_job_id"} {
		if !strings.Contains(plan, want) {
			t.Errorf("got plan %s, want %s", plan, want)
		}
	}
	for line := range strings.SplitSeq(plan, "\n") {
		if strings.HasPrefix(line, "SCAN sessions") {
			t.Errorf("got plan %s, want no scan of sessions", plan)
		}
	}
}
