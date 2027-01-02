package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddJobSignalsListeningRunner(t *testing.T) {
	dir, err := os.MkdirTemp("", "q")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(dir, "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	if err := store.AddCapability(ctx, "worker", 1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path+queueSocketSuffix, nil, privateFileMode); err != nil {
		t.Fatal(err)
	}
	listener, err := listenForQueuedJobs(store.Path, t.Logf)
	if err != nil {
		t.Fatalf("listen over a stale socket file: got %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := listener.close(); err != nil {
			t.Error(err)
		}
	})

	if _, err := store.AddJob(ctx, AddJobParams{Capability: "worker", Command: []string{"true"}, Cwd: dir}); err != nil {
		t.Fatal(err)
	}

	select {
	case <-listener.queued:
	case <-time.After(10 * time.Second):
		t.Fatal("wake signal: got none, want one")
	}
}
