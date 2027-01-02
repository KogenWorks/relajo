package runner_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/KogenWorks/relajo/runner"
)

func TestExportAliasRowsKeepsOnlyRoutingFieldsAndAliasRecords(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if err := store.UpsertSession(ctx, runner.Session{
		ID:           "named",
		Namespace:    "work",
		Harness:      runner.HarnessClaude,
		Kind:         runner.KindWorker,
		Host:         "farbox",
		Cwd:          "/repo",
		Model:        "some-model",
		SupersededBy: "successor",
		Summary:      "long summary",
		FirstPrompt:  "long prompt",
		Pointers:     []string{"file:a.go"},
		Outcome:      runner.OutcomePartial,
		InputTokens:  10,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAlias(ctx, "outreach", "named"); err != nil {
		t.Fatal(err)
	}

	rows, err := store.ExportAliasRows(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || len(rows[0].AliasRecords) != 1 || rows[0].AliasRecords[0].Name != "outreach" {
		t.Fatalf("rows: got %+v, want one row with the alias outreach", rows)
	}
	got := rows[0]
	got.AliasRecords = nil
	want := runner.CatalogRow{
		ID:           "named",
		Namespace:    "work",
		Harness:      runner.HarnessClaude,
		Kind:         runner.KindWorker,
		Host:         "farbox",
		Cwd:          "/repo",
		Model:        "some-model",
		SupersededBy: "successor",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("row: got %+v, want %+v", got, want)
	}
}
