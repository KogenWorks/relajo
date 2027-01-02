package runner

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFirstPromptIsTheFirstRealRequest(t *testing.T) {
	const notice = "<task-notification>\n<task-id>b1</task-id>\n</task-notification>"
	cases := []struct {
		name    string
		prompts []string
		want    string
	}{
		{name: "notice after request", prompts: []string{"fix the test", notice}, want: "fix the test"},
		{name: "later request", prompts: []string{"fix the test", "now commit"}, want: "fix the test"},
		{name: "notice before request", prompts: []string{notice, "fix the test"}, want: "fix the test"},
		{name: "only notice", prompts: []string{notice}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, err := OpenStoreOnCurrentSchemaCopy(filepath.Join(t.TempDir(), "relajo.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			for _, prompt := range tc.prompts {
				if err := store.UpsertSession(ctx, Session{ID: "s1", Harness: HarnessClaude, FirstPrompt: prompt}); err != nil {
					t.Fatal(err)
				}
			}
			sess, err := store.GetSession(ctx, "s1")
			if err != nil {
				t.Fatal(err)
			}
			if sess.FirstPrompt != tc.want {
				t.Fatalf("got %q, want %q", sess.FirstPrompt, tc.want)
			}
		})
	}
}
