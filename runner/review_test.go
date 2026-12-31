package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionFamily(t *testing.T) {
	cases := []struct {
		name string
		sess Session
		want string
	}{
		{name: "claude default", sess: Session{Harness: HarnessClaude}, want: FamilyAnthropic},
		{name: "codex default", sess: Session{Harness: HarnessCodex}, want: FamilyOpenAI},
		{name: "agy default", sess: Session{Harness: HarnessAgy}, want: FamilyGoogle},
		{name: "explicit family overrides harness", sess: Session{Harness: HarnessClaude, Family: "google"}, want: FamilyGoogle},
		{name: "explicit family lowercased and trimmed", sess: Session{Harness: HarnessCodex, Family: " Anthropic "}, want: FamilyAnthropic},
		{name: "unknown harness empty family", sess: Session{Harness: "other"}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SessionFamily(tc.sess)
			if got != tc.want {
				t.Fatalf("SessionFamily(%+v) got %q, want %q", tc.sess, got, tc.want)
			}
		})
	}
}

func TestSaveAndListJobArtifactsSnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "changes.diff")
	if err := os.WriteFile(srcFile, []byte("original diff"), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := SaveJobArtifact(dbPath, "job-1", srcFile)
	if err != nil {
		t.Fatalf("SaveJobArtifact error = %v", err)
	}
	if name != "changes.diff" {
		t.Fatalf("name got %q, want %q", name, "changes.diff")
	}
	if err := os.WriteFile(srcFile, []byte("modified later"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotNames, err := ListJobArtifacts(dbPath, "job-1")
	if err != nil {
		t.Fatalf("ListJobArtifacts error = %v", err)
	}
	if len(gotNames) != 1 || gotNames[0] != "changes.diff" {
		t.Fatalf("ListJobArtifacts got %v, want [changes.diff]", gotNames)
	}
	savedPath := filepath.Join(JobArtifactsDir(dbPath, "job-1"), "changes.diff")
	data, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original diff" {
		t.Fatalf("saved artifact got %q, want %q", string(data), "original diff")
	}
}

func TestSaveJobArtifactRefusesSymlink(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	srcDir := t.TempDir()
	target := filepath.Join(srcDir, "real.txt")
	if err := os.WriteFile(target, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(srcDir, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveJobArtifact(dbPath, "job-1", link); err == nil {
		t.Fatal("SaveJobArtifact(symlink) got nil error, want error")
	}
}

func TestCheckReviewFamily(t *testing.T) {
	cases := []struct {
		name     string
		harness  string
		sessions []Session
		wantErr  bool
		wantSub  []string
	}{
		{
			name:     "different family allowed",
			harness:  HarnessCodex,
			sessions: []Session{{ID: "s-1", Harness: HarnessClaude}},
			wantErr:  false,
		},
		{
			name:     "same inferred family refused",
			harness:  HarnessClaude,
			sessions: []Session{{ID: "s-1", Harness: HarnessClaude}},
			wantErr:  true,
			wantSub:  []string{"anthropic", "s-1"},
		},
		{
			name:     "explicit family conflict refused",
			harness:  HarnessAgy,
			sessions: []Session{{ID: "s-1", Harness: HarnessCodex, Family: FamilyGoogle}},
			wantErr:  true,
			wantSub:  []string{"google", "s-1"},
		},
		{
			name:    "conflict with second worker session refused",
			harness: HarnessCodex,
			sessions: []Session{
				{ID: "s-1", Harness: HarnessClaude},
				{ID: "s-2", Harness: HarnessCodex},
			},
			wantErr: true,
			wantSub: []string{"openai", "s-2"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckReviewFamily(tc.harness, "", tc.sessions)
			if tc.wantErr && err == nil {
				t.Fatalf("CheckReviewFamily got nil error, want error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("CheckReviewFamily got error %v, want nil", err)
			}
			for _, sub := range tc.wantSub {
				if !strings.Contains(err.Error(), sub) {
					t.Fatalf("error got %q, want substring %q", err.Error(), sub)
				}
			}
		})
	}
}

func TestPrepareReviewDirHoldsOnlyArtifacts(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "relajo.db")
	srcDir := t.TempDir()
	for name, content := range map[string]string{"a.diff": "diff a", "b.txt": "body b"} {
		p := filepath.Join(srcDir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := SaveJobArtifact(dbPath, "job-1", p); err != nil {
			t.Fatal(err)
		}
	}
	reviewDir, err := PrepareReviewDir(dbPath, "job-1", []string{"a.diff", "b.txt"})
	if err != nil {
		t.Fatalf("PrepareReviewDir error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(reviewDir) })

	entries, err := os.ReadDir(reviewDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("reviewDir entries len got %d, want 2", len(entries))
	}
	gotNames := map[string]bool{}
	for _, e := range entries {
		gotNames[e.Name()] = true
	}
	if !gotNames["a.diff"] || !gotNames["b.txt"] {
		t.Fatalf("reviewDir entries got %v, want a.diff and b.txt", gotNames)
	}
}

func TestBuildReviewPromptContainsOnlyRubricPromisesArtifacts(t *testing.T) {
	promises := []Promise{
		{Body: "keep exit code zero on empty input"},
		{Body: "return sorted filenames"},
	}
	artifacts := []string{"patch.diff", "output.txt"}
	prompt := BuildReviewPrompt(promises, artifacts)
	for _, want := range []string{
		"Try to prove this work wrong",
		"keep exit code zero on empty input",
		"return sorted filenames",
		"patch.diff",
		"output.txt",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt got %q, want substring %q", prompt, want)
		}
	}
}

func TestBlindReviewEnvironStripsRelajoIdentity(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"RELAJO_SESSION=worker-123",
		"RELAJO_DB=/tmp/secret.db",
		"RELAJO_ROLE=worker",
		"RELAJO_ACCOUNT=primary",
	}
	got := BlindReviewEnviron(base, []string{"RELAJO_ROLE=reviewer"})
	joined := strings.Join(got, "\n")
	for _, forbidden := range []string{"RELAJO_SESSION=", "RELAJO_DB=", "RELAJO_ACCOUNT=", "RELAJO_ROLE=worker"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("BlindReviewEnviron kept %q in %q", forbidden, joined)
		}
	}
	if !strings.Contains(joined, "PATH=/usr/bin") {
		t.Fatalf("BlindReviewEnviron dropped PATH in %q", joined)
	}
	if !strings.Contains(joined, "RELAJO_ROLE=reviewer") {
		t.Fatalf("BlindReviewEnviron missing reviewer role in %q", joined)
	}
}
