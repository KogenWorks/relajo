package runner

import (
	"encoding/json"
	"fmt"
	"io"
)

const (
	LevelError   = "error"
	LevelWarning = "warning"
	LevelNote    = "note"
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
