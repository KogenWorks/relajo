package main

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"testing"
)

func TestReconnectOnDrop(t *testing.T) {
	cases := []struct {
		name         string
		statuses     []int
		wantConnects int
		wantPauses   int
		wantStatus   int
	}{
		{name: "normal exit", statuses: []int{0}, wantConnects: 1},
		{name: "drops then normal exit", statuses: []int{255, 255, 0}, wantConnects: 3, wantPauses: 2},
		{name: "other failure", statuses: []int{255, 1}, wantConnects: 2, wantPauses: 1, wantStatus: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var connects, pauses, status int
			err := reconnectOnDrop(t.Context(), func(context.Context) error {
				pauses++
				return nil
			}, func() error {
				connects++
				return exec.CommandContext(t.Context(), "/bin/sh", "-c", "exit "+strconv.Itoa(tc.statuses[connects-1])).Run()
			})
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				status = exit.ExitCode()
			} else if err != nil {
				t.Fatalf("got %v, want an exit status", err)
			}
			if connects != tc.wantConnects || pauses != tc.wantPauses || status != tc.wantStatus {
				t.Errorf("got connects=%d pauses=%d status=%d, want connects=%d pauses=%d status=%d", connects, pauses, status, tc.wantConnects, tc.wantPauses, tc.wantStatus)
			}
		})
	}
}
