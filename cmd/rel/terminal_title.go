package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/mattn/go-isatty"
)

const (
	shortSessionIDLength = 8
	unidentifiedSession  = "new"
)

func writeTerminalTitle(out io.Writer, alias, sessionID, harness string) error {
	if !isTerminal(out) {
		return nil
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, terminalTitle(alias, sessionID, harness, host))
	return err
}

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && isatty.IsTerminal(file.Fd())
}

func (o *appOpts) runsOnTerminal() bool {
	terminalType := os.Getenv("TERM")
	return terminalType != "" && terminalType != "dumb" && isTerminal(os.Stdin) && isTerminal(o.out)
}

func terminalTitle(alias, sessionID, harness, host string) string {
	label := withoutControlCharacters(alias)
	if label == "" {
		shortID := []rune(withoutControlCharacters(sessionID))
		label = string(shortID[:min(len(shortID), shortSessionIDLength)])
	}
	if label == "" {
		label = unidentifiedSession
	}
	title := withoutControlCharacters(fmt.Sprintf("%s · %s (%s)", label, harness, host))
	return "\x1b]2;" + title + "\x07"
}

func withoutControlCharacters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
