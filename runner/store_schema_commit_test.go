package runner

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenStoreCommitsSchemaOnce(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "rel.db")
	holder, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatalf("open holder: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := holder.Close(); err != nil {
			t.Errorf("close holder: got %v, want nil", err)
		}
	})
	var objects int
	if err := holder.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&objects); err != nil {
		t.Fatalf("read holder: got %v, want nil", err)
	}

	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close: got %v, want nil", err)
		}
	})

	if got := countWALCommits(t, path+"-wal"); got != 1 {
		t.Fatalf("commits: got %d, want 1", got)
	}
}

func countWALCommits(t *testing.T, path string) int {
	t.Helper()
	const headerBytes, frameHeaderBytes = 32, 24
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: got %v, want nil", err)
	}
	if len(log) < headerBytes {
		t.Fatalf("log size: got %d, want at least %d", len(log), headerBytes)
	}
	frameBytes := frameHeaderBytes + int(binary.BigEndian.Uint32(log[8:12]))
	salts := log[16:24]
	commits := 0
	for at := headerBytes; at+frameBytes <= len(log); at += frameBytes {
		if binary.BigEndian.Uint32(log[at+4:at+8]) != 0 && bytes.Equal(log[at+8:at+16], salts) {
			commits++
		}
	}
	return commits
}
