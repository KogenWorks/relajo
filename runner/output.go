package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	LevelError   = "error"
	LevelWarning = "warning"
	LevelNote    = "note"

	DefaultListLimit           = 20
	DefaultOutputMaxBytes      = 1500
	JobResultPreviewRunes      = 400
	SessionSnippetPreviewRunes = 200
	ListPreviewRunes           = 80
	MaxJobSummaryRunes         = 2500
	JobAnswerFileName          = "answer.txt"
	JobErrorFileName           = "error.txt"
)

type Finding struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type Counts struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Notes    int `json:"notes"`
}

type Report struct {
	Findings []Finding
	JSONL    bool
	Out      io.Writer
}

func (r *Report) Add(path string, line, col int, level, message string) {
	r.Findings = append(r.Findings, Finding{
		Path:    path,
		Line:    line,
		Column:  col,
		Level:   level,
		Message: message,
	})
}

func (r *Report) Error(path, message string) {
	r.Add(path, 0, 0, LevelError, message)
}

func (r *Report) Warning(path, message string) {
	r.Add(path, 0, 0, LevelWarning, message)
}

func (r *Report) Note(path, message string) {
	r.Add(path, 0, 0, LevelNote, message)
}

func (r *Report) Counts() Counts {
	var c Counts
	for _, f := range r.Findings {
		switch f.Level {
		case LevelError:
			c.Errors++
		case LevelWarning:
			c.Warnings++
		case LevelNote:
			c.Notes++
		}
	}
	return c
}

func (r *Report) Flush() error {
	c := r.Counts()
	if r.JSONL {
		enc := json.NewEncoder(r.Out)
		enc.SetEscapeHTML(false)
		for _, f := range r.Findings {
			if err := enc.Encode(f); err != nil {
				return err
			}
		}
		return enc.Encode(c)
	}
	for _, f := range r.Findings {
		if _, err := fmt.Fprintf(r.Out, "%s:%d:%d: %s: %s\n", f.Path, f.Line, f.Column, f.Level, f.Message); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(r.Out, "%d errors, %d warnings, %d notes\n", c.Errors, c.Warnings, c.Notes)
	return err
}

func ShortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == string(filepath.Separator) {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, inside := strings.CutPrefix(path, home+string(filepath.Separator)); inside {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}

func FitRows(total int, fits func(shown int) (bool, error)) (int, error) {
	for shown := total; shown > 0; shown-- {
		ok, err := fits(shown)
		if err != nil || ok {
			return shown, err
		}
	}
	return 0, nil
}

func (r Report) FitsDefaultOutput() (bool, error) {
	var buf strings.Builder
	r.Out = &buf
	err := r.Flush()
	return buf.Len() <= DefaultOutputMaxBytes, err
}

func JobResultPath(dbPath, jobID string) string {
	return filepath.Join(filepath.Dir(dbPath), "results", filepath.Base(jobID)+".txt")
}

func JobOutputDir(dbPath, jobID string) string {
	return filepath.Join(filepath.Dir(dbPath), "results", filepath.Base(jobID))
}

func JobAnswerPath(dbPath, jobID string) string {
	return filepath.Join(JobOutputDir(dbPath, jobID), JobAnswerFileName)
}

func JobErrorPath(dbPath, jobID string) string {
	return filepath.Join(JobOutputDir(dbPath, jobID), JobErrorFileName)
}

func prepareJobOutputFiles(dbPath, jobID string) (*os.File, *os.File, error) {
	if dbPath == "" || jobID == "" {
		return nil, nil, nil
	}
	dir := JobOutputDir(dbPath, jobID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	answerFile, err := os.OpenFile(filepath.Join(dir, JobAnswerFileName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	errorFile, err := os.OpenFile(filepath.Join(dir, JobErrorFileName), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = answerFile.Close()
		return nil, nil, err
	}
	return answerFile, errorFile, nil
}

func writeJobFailureFiles(dbPath, jobID, message string) {
	answerFile, errorFile, err := prepareJobOutputFiles(dbPath, jobID)
	if err != nil || answerFile == nil || errorFile == nil {
		return
	}
	if message != "" {
		_, _ = io.WriteString(errorFile, message+"\n")
	}
	_ = answerFile.Close()
	_ = errorFile.Close()
}

func WriteJobResultFile(dbPath, jobID, result string) (string, error) {
	if dbPath == "" || jobID == "" {
		return "", nil
	}
	path := JobResultPath(dbPath, jobID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(result), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func TruncateRunes(text string, limit int) (string, bool) {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text, false
	}
	runes := []rune(text)
	return string(runes[:limit]) + "...", true
}

func extractTextFromAny(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []any:
		var parts []string
		for _, item := range val {
			if m, ok := item.(map[string]any); ok {
				if t, ok := m["text"].(string); ok && t != "" {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "")
	case map[string]any:
		if r, ok := val["response"].(string); ok && r != "" {
			return r
		}
		if t, ok := val["text"].(string); ok && t != "" {
			return t
		}
		if c, ok := val["content"]; ok {
			if s := extractTextFromAny(c); s != "" {
				return s
			}
		}
	}
	return ""
}

func ExtractStreamJSONAnswer(raw string) (string, bool) {
	sawEvent := false
	lastResult := ""
	lastMessage := ""
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
			continue
		}
		kind, _ := obj["event"].(string)
		if kind == "" {
			kind, _ = obj["type"].(string)
		}
		if kind == "" {
			continue
		}
		sawEvent = true
		switch kind {
		case "result", "final", "done":
			for _, key := range []string{"result", "response", "text", "output", "answer", "content"} {
				if v, ok := obj[key]; ok {
					if s := strings.TrimSpace(extractTextFromAny(v)); s != "" {
						lastResult = s
						break
					}
				}
			}
		case "assistant", "message", "text":
			for _, key := range []string{"text", "content", "message", "delta"} {
				if v, ok := obj[key]; ok {
					if s := strings.TrimSpace(extractTextFromAny(v)); s != "" {
						lastMessage = s
						break
					}
				}
			}
		}
	}
	if !sawEvent {
		return raw, false
	}
	if lastResult != "" {
		return lastResult, true
	}
	if lastMessage != "" {
		return lastMessage, true
	}
	return raw, false
}

func FormatJobResult(dbPath, jobID, result string, full bool) (string, bool, string, error) {
	if full {
		return result, false, "", nil
	}
	if extracted, ok := ExtractStreamJSONAnswer(result); ok {
		path, err := WriteJobResultFile(dbPath, jobID, result)
		if err != nil {
			return "", false, "", err
		}
		preview, truncated := TruncateRunes(extracted, JobResultPreviewRunes)
		return preview, truncated, path, nil
	}
	preview, truncated := TruncateRunes(result, JobResultPreviewRunes)
	if !truncated {
		return result, false, "", nil
	}
	path, err := WriteJobResultFile(dbPath, jobID, result)
	if err != nil {
		return "", false, "", err
	}
	return preview, true, path, nil
}
