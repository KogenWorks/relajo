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
