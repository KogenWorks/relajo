package runner

import (
	"path/filepath"
	"testing"
)

func TestOpenStoreMigratesOnlyOutdatedSchema(t *testing.T) {
	cases := []struct {
		name        string
		rewind      bool
		wantIndexes int
	}{
		{name: "current version skips schema statements", rewind: false, wantIndexes: 0},
		{name: "older version migrates again", rewind: true, wantIndexes: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rel.db")
			first, err := OpenStore(path)
			if err != nil {
				t.Fatalf("OpenStore: got %v, want nil", err)
			}
			stmts := []string{`DROP INDEX idx_sessions_host`}
			if tc.rewind {
				stmts = append(stmts, `PRAGMA user_version = 0`)
			}
			for _, stmt := range stmts {
				if _, err := first.DB.Exec(stmt); err != nil {
					t.Fatalf("%s: got %v, want nil", stmt, err)
				}
			}
			if err := first.Close(); err != nil {
				t.Fatalf("Close: got %v, want nil", err)
			}

			second, err := OpenStore(path)
			if err != nil {
				t.Fatalf("OpenStore again: got %v, want nil", err)
			}
			t.Cleanup(func() {
				if err := second.Close(); err != nil {
					t.Errorf("Close: got %v, want nil", err)
				}
			})
			var got int
			if err := second.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'idx_sessions_host'`).Scan(&got); err != nil {
				t.Fatalf("count index: got %v, want nil", err)
			}
			if got != tc.wantIndexes {
				t.Fatalf("index count: got %d, want %d", got, tc.wantIndexes)
			}
		})
	}
}

func TestOpenStoreDropsLeftoverSessionsStatsCoveringIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rel.db")
	first, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	for _, stmt := range []string{
		`CREATE INDEX idx_sessions_stats_covering ON sessions(job_id, namespace, harness, created_at)`,
		`PRAGMA user_version = 6`,
	} {
		if _, err := first.DB.Exec(stmt); err != nil {
			t.Fatalf("%s: got %v, want nil", stmt, err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: got %v, want nil", err)
	}

	second, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore again: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	for _, tc := range []struct {
		name  string
		index string
		want  int
	}{
		{name: "leftover index is dropped", index: "idx_sessions_stats_covering", want: 0},
		{name: "active index stays", index: "idx_sessions_stats", want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got int
			if err := second.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, tc.index).Scan(&got); err != nil {
				t.Fatalf("count index: got %v, want nil", err)
			}
			if got != tc.want {
				t.Fatalf("index count: got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestOpenStoreUpgradesPreviousVersionWithItsSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rel.db")
	first, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	for _, stmt := range []string{
		`INSERT INTO sessions (id, harness, created_at, updated_at) VALUES ('kept', 'claude', 1, 1)`,
		`DROP INDEX idx_sessions_updated_at`,
		`PRAGMA user_version = 7`,
	} {
		if _, err := first.DB.Exec(stmt); err != nil {
			t.Fatalf("%s: got %v, want nil", stmt, err)
		}
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: got %v, want nil", err)
	}

	second, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore again: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})
	var indexes, sessions int
	if err := second.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM sqlite_master WHERE name = 'idx_sessions_updated_at'), (SELECT COUNT(*) FROM sessions WHERE id = 'kept')`).Scan(&indexes, &sessions); err != nil {
		t.Fatalf("count: got %v, want nil", err)
	}
	if indexes != 1 || sessions != 1 {
		t.Fatalf("upgrade: got %d indexes and %d sessions, want 1 and 1", indexes, sessions)
	}
}
