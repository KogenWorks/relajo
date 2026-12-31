package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	FamilyAnthropic = "anthropic"
	FamilyOpenAI    = "openai"
	FamilyGoogle    = "google"

	ReviewRubric = "Try to prove this work wrong.\n" +
		"Check every promise against the artifacts in the current directory.\n" +
		"Look for missing requirements, edge-case bugs, broken assumptions, unverified claims, and regressions.\n" +
		"Report every defect you find with the artifact name and evidence."
)

func HarnessFamily(harness string) string {
	switch harness {
	case HarnessClaude:
		return FamilyAnthropic
	case HarnessCodex:
		return FamilyOpenAI
	case HarnessAgy:
		return FamilyGoogle
	default:
		return ""
	}
}

func SessionFamily(sess Session) string {
	if f := strings.TrimSpace(strings.ToLower(sess.Family)); f != "" {
		return f
	}
	return modelFamily(sess.Harness, sess.Model)
}

func modelFamily(harness, model string) string {
	name := strings.ToLower(strings.TrimSpace(model))
	for _, known := range []struct{ prefix, family string }{
		{"claude", FamilyAnthropic},
		{"sonnet", FamilyAnthropic},
		{"opus", FamilyAnthropic},
		{"haiku", FamilyAnthropic},
		{"gpt", FamilyOpenAI},
		{"gemini", FamilyGoogle},
	} {
		if strings.HasPrefix(name, known.prefix) {
			return known.family
		}
	}
	return HarnessFamily(harness)
}

func JobArtifactsDir(dbPath, jobID string) string {
	return filepath.Join(filepath.Dir(dbPath), "artifacts", jobID)
}

func SaveJobArtifact(dbPath, jobID, srcPath string) (string, error) {
	info, err := os.Lstat(srcPath)
	if err != nil {
		return "", fmt.Errorf("artifact %s: %w", srcPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("artifact %s: not a regular file", srcPath)
	}
	name := filepath.Base(srcPath)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("artifact %s: invalid filename", srcPath)
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return "", fmt.Errorf("artifact %s: %w", srcPath, err)
	}
	dir := JobArtifactsDir(dbPath, jobID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dstPath := filepath.Join(dir, name)
	if err := os.WriteFile(dstPath, data, 0o644); err != nil {
		return "", err
	}
	return name, nil
}

func ListJobArtifacts(dbPath, jobID string) ([]string, error) {
	dir := JobArtifactsDir(dbPath, jobID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func PrepareReviewDir(dbPath, jobID string, artifacts []string) (string, error) {
	dir, err := os.MkdirTemp("", "rel-review-*")
	if err != nil {
		return "", err
	}
	srcDir := JobArtifactsDir(dbPath, jobID)
	for _, name := range artifacts {
		srcPath := filepath.Join(srcDir, name)
		info, err := os.Lstat(srcPath)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("artifact %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("artifact %s: not a regular file", name)
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("artifact %s: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}

func BuildReviewPrompt(promises []Promise, artifacts []string) string {
	var b strings.Builder
	b.WriteString("## Rubric\n\n")
	b.WriteString(ReviewRubric)
	b.WriteString("\n\n## Promises\n\n")
	for _, p := range promises {
		b.WriteString("- ")
		b.WriteString(p.Body)
		b.WriteString("\n")
	}
	b.WriteString("\n## Artifacts\n\n")
	for _, name := range artifacts {
		b.WriteString("- ")
		b.WriteString(name)
		b.WriteString("\n")
	}
	return b.String()
}

func CheckReviewFamily(harness, model string, sessions []Session) error {
	reviewerFamily := modelFamily(harness, model)
	var conflicts []string
	for _, sess := range sessions {
		workerFamily := SessionFamily(sess)
		if workerFamily == reviewerFamily {
			conflicts = append(conflicts, fmt.Sprintf("reviewer harness %s (family %s) matches worker session %s (family %s)", harness, reviewerFamily, sess.ID, workerFamily))
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("review refused: %s", strings.Join(conflicts, "; "))
	}
	return nil
}

func BuildReviewCommand(harness, model, effort, prompt string, cfg Config) (HarnessCommand, error) {
	hc, err := BuildStartCommand(harness, model, effort, prompt, "", cfg)
	if err != nil {
		return HarnessCommand{}, err
	}
	var env []string
	for _, kv := range hc.Env {
		if strings.HasPrefix(kv, "RELAJO_SESSION=") || strings.HasPrefix(kv, "RELAJO_ROLE=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "RELAJO_ROLE=reviewer")
	hc.Env = env
	return hc, nil
}

func BlindReviewEnviron(base []string, extra []string) []string {
	var out []string
	for _, kv := range base {
		if strings.HasPrefix(kv, "RELAJO_SESSION=") ||
			strings.HasPrefix(kv, "RELAJO_DB=") ||
			strings.HasPrefix(kv, "RELAJO_ROLE=") ||
			strings.HasPrefix(kv, "RELAJO_ACCOUNT=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}
