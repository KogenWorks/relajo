package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/KogenWorks/relajo/runner"
)

const (
	runs    = 100
	rounds  = 100
	writers = 8
)

func main() {
	var err error
	if os.Args[2] == "overlap" {
		err = overlap(context.Background(), os.Args[1], os.Args[3])
	} else {
		err = run(context.Background(), os.Args[1], os.Args[2], os.Args[3])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, db, event, kind string) error {
	fastest := time.Duration(1<<63 - 1)
	for i := -1; i < runs; i++ {
		in := runner.HookInput{SessionID: "timed-session", Cwd: "/work/timed", ToolName: "Bash", ToolInput: map[string]any{"command": "ls"}, ToolResponse: "ok"}
		switch kind {
		case "new":
			in.SessionID = fmt.Sprintf("new-%s-%d", event, i)
		case "changed":
			in.Cwd = fmt.Sprintf("/work/timed-%d", i)
		}
		started := time.Now()
		if err := handle(ctx, db, event, in); err != nil {
			return err
		}
		if i >= 0 {
			fastest = min(fastest, time.Since(started))
		}
		if i >= 4 && fastest > 100*time.Millisecond {
			break
		}
	}
	fmt.Println(float64(fastest.Microseconds()) / 1000)
	return nil
}

func handle(ctx context.Context, db, event string, in runner.HookInput) (err error) {
	store, err := runner.OpenStore(db)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	switch event {
	case runner.HookPreToolUse:
		if err := runner.RecordHookSessionActivity(ctx, store, in, "", false, true); err != nil {
			return err
		}
		_, err = runner.HandlePreToolUseWithStore(ctx, store, in, "direct", runner.DefaultNamespace)
		return err
	case runner.HookPostToolUse:
		if _, err := runner.HandlePostToolUseWithStore(ctx, store, in, runner.Config{}, "", runner.DefaultNamespace); err != nil {
			return err
		}
		if err := runner.RecordHookSessionActivity(ctx, store, in, "", false, true); err != nil {
			return err
		}
		_, err = store.TakeUndeliveredMessages(ctx, in.SessionID)
		return err
	}
	return fmt.Errorf("unknown hook event %q", event)
}

func overlap(ctx context.Context, db, session string) (err error) {
	stores := make([]*runner.Store, writers)
	for w := range stores {
		store, err := runner.OpenStore(db)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, store.Close()) }()
		stores[w] = store
	}
	for round := range rounds {
		start := make(chan struct{})
		failures := make([]error, writers)
		var group sync.WaitGroup
		for w, store := range stores {
			group.Go(func() {
				<-start
				in := runner.HookInput{SessionID: session, Cwd: fmt.Sprintf("/work/overlap-%d-%d", round, w), ToolName: "Bash"}
				failures[w] = runner.RecordHookSessionActivity(ctx, store, in, "", false, true)
			})
		}
		close(start)
		group.Wait()
		if err := errors.Join(failures...); err != nil {
			return err
		}
		var rows int
		if err := stores[0].DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions_fts WHERE id = ?`, session).Scan(&rows); err != nil {
			return err
		}
		if rows != 1 {
			return fmt.Errorf("got %d search rows for %s after overlapping writes in round %d, want 1", rows, session, round)
		}
	}
	return nil
}
