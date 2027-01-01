package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractStreamJSONAnswer(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		want   string
		wantOK bool
	}{
		{
			name:   "init and result event",
			raw:    "{\"event\":\"init\",\"tools\":[\"read_file\",\"write_file\"]}\n{\"event\":\"result\",\"result\":\"OK1\"}\n",
			want:   "OK1",
			wantOK: true,
		},
		{
			name:   "init and assistant message content",
			raw:    "{\"event\":\"init\",\"tools\":[\"a\"]}\n{\"event\":\"assistant\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"DONE\"}]}}\n",
			want:   "DONE",
			wantOK: true,
		},
		{
			name:   "init and text event",
			raw:    "{\"type\":\"system\",\"subtype\":\"init\"}\n{\"type\":\"result\",\"response\":\"ALL GOOD\"}\n",
			want:   "ALL GOOD",
			wantOK: true,
		},
		{
			name:   "nested result response",
			raw:    "{\"event\":\"init\",\"tools\":[\"a\"]}\n{\"event\":\"result\",\"result\":{\"response\":\"CLEAN_OK\\n\"}}\n",
			want:   "CLEAN_OK",
			wantOK: true,
		},
		{
			name:   "plain text unchanged",
			raw:    "OK1\n",
			want:   "OK1\n",
			wantOK: false,
		},
		{
			name:   "init only without answer falls back",
			raw:    "{\"event\":\"init\",\"tools\":[\"a\"]}\n",
			want:   "{\"event\":\"init\",\"tools\":[\"a\"]}\n",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ExtractStreamJSONAnswer(tc.raw)
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestFormatJobResultExtractsStreamJSONAndWritesRawFile(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rel.db")
	raw := "{\"event\":\"init\",\"tools\":[\"read_file\",\"write_file\"]}\n{\"event\":\"result\",\"result\":\"OK1\"}\n"

	preview, truncated, resultPath, err := FormatJobResult(dbPath, "job-stream-1", raw, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if truncated {
		t.Fatalf("got truncated=true, want false")
	}
	if preview != "OK1" {
		t.Fatalf("got preview %q, want %q", preview, "OK1")
	}
	if strings.Contains(preview, `"event":"init"`) {
		t.Fatalf("preview unexpectedly contains init event: %q", preview)
	}
	if resultPath == "" {
		t.Fatalf("got empty resultPath, want raw stream file path")
	}
	data, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatalf("failed to read resultPath: %v", err)
	}
	if string(data) != raw {
		t.Fatalf("got raw file %q, want %q", string(data), raw)
	}
}

func TestHarnessFinalAnswerReadsAgyNestedResponse(t *testing.T) {
	got, ok := harnessFinalAnswer(HarnessAgy, `{"event":"result","result":{"response":"CLEAN_OK\n"}}`)
	if !ok || got != "CLEAN_OK" {
		t.Fatalf("got (%q, %v), want (%q, true)", got, ok, "CLEAN_OK")
	}
}
