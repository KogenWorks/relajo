package main

import (
	"cmp"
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

func writeTerminalTitle(out io.Writer, alias, sessionID, harness, remoteHost string) error {
	if !isTerminal(out) {
		return nil
	}
	localHost, err := os.Hostname()
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, terminalTitle(alias, sessionID, harness, cmp.Or(remoteHost, localHost)))
	return err
}

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && isatty.IsTerminal(file.Fd())
}

func terminalTitle(alias, sessionID, harness, host string) string {
	title := withoutControlCharacters(fmt.Sprintf("%s (%s)", sessionTitle(alias, sessionID, harness), host))
	return "\x1b]2;" + title + "\x07"
}

func sessionTitle(alias, sessionID, harness string) string {
	label := withoutControlCharacters(alias)
	if label == "" {
		shortID := []rune(withoutControlCharacters(sessionID))
		label = string(shortID[:min(len(shortID), shortSessionIDLength)])
	}
	if label == "" {
		label = unidentifiedSession
	}
	return withoutControlCharacters(fmt.Sprintf("%s · %s", label, harness))
}

func withoutControlCharacters(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
