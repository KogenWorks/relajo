package runner

import (
	"path/filepath"
	"slices"
	"strings"
)

type shellScan struct {
	segments [][]string
	plain    bool
}

func scanShell(cmd string) shellScan {
	scan := shellScan{plain: true}
	var words []string
	var word strings.Builder
	var quote byte
	hasWord := false
	endWord := func() {
		if hasWord {
			words = append(words, word.String())
		}
		word.Reset()
		hasWord = false
	}
	endSegment := func() {
		endWord()
		if len(words) > 0 {
			scan.segments = append(scan.segments, words)
		}
		words = nil
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		rest := cmd[i:]
		switch {
		case quote == '\'':
			if c == quote {
				quote = 0
			} else {
				word.WriteByte(c)
			}
		case c == '\\' && i+1 < len(cmd):
			i++
			if cmd[i] != '\n' {
				word.WriteByte(cmd[i])
				hasWord = true
			}
		case quote == '"':
			if c == quote {
				quote = 0
				continue
			}
			if c == '`' || strings.HasPrefix(rest, "$(") {
				scan.plain = false
			}
			word.WriteByte(c)
		case c == '\'' || c == '"':
			if hasWord && strings.HasSuffix(word.String(), "$") {
				scan.plain = false
			}
			quote = c
			hasWord = true
		case c == '#' && !hasWord:
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				i = len(cmd)
			} else {
				i += end - 1
			}
		case c == ' ' || c == '\t' || c == '\r':
			endWord()
		case c == '>' || (c == '&' && strings.HasPrefix(rest, "&>")):
			length, harmless := harmlessRedirect(rest)
			if !harmless {
				scan.plain = false
				endWord()
				continue
			}
			if word.String() == "1" || word.String() == "2" {
				word.Reset()
				hasWord = false
			}
			endWord()
			i += length - 1
		case c == '<':
			scan.plain = false
			endWord()
		case strings.HasPrefix(rest, "&&") || strings.HasPrefix(rest, "||"):
			endSegment()
			i++
		case c == ';' || c == '\n' || c == '|':
			endSegment()
		case c == '&' || c == '(' || c == ')' || c == '`':
			scan.plain = false
			endSegment()
		default:
			word.WriteByte(c)
			hasWord = true
		}
	}
	if quote != 0 {
		scan.plain = false
	}
	endSegment()
	return scan
}

func harmlessRedirect(rest string) (int, bool) {
	for _, redirect := range []string{">&1", ">&2", "&>/dev/null", "&> /dev/null", ">>/dev/null", ">> /dev/null", ">/dev/null", "> /dev/null"} {
		if !strings.HasPrefix(rest, redirect) {
			continue
		}
		after := rest[len(redirect):]
		if after == "" || strings.ContainsRune(" \t\n;|&)", rune(after[0])) {
			return len(redirect), true
		}
	}
	return 0, false
}

func unwrappedCommands(cmd string) [][]string {
	var out [][]string
	for _, words := range scanShell(cmd).segments {
		out = append(out, unwrapWords(words)...)
	}
	return out
}

func unwrapWords(words []string) [][]string {
	words = stripShellWrappers(words)
	if len(words) == 0 {
		return nil
	}
	if script, ok := shellCommandScript(words); ok {
		return unwrappedCommands(script)
	}
	return [][]string{words}
}

func shellCommandScript(words []string) (string, bool) {
	switch filepath.Base(words[0]) {
	case "sh", "bash", "zsh":
		for i := 1; i+1 < len(words); i++ {
			if strings.HasPrefix(words[i], "-") && strings.HasSuffix(words[i], "c") {
				return words[i+1], true
			}
		}
	}
	return "", false
}

func stripShellWrappers(words []string) []string {
	words = skipEnvAssignments(words)
	if len(words) == 0 {
		return nil
	}
	base := filepath.Base(words[0])
	switch base {
	case "env", "nohup", "nice", "exec", "command", "time", "setsid", "timeout", "stdbuf", "xargs", "do", "then", "else", "if", "while", "until", "!", "{":
		rest := words[1:]
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			takesValue := slices.Contains([]string{"-n", "-s", "-k", "-u", "-I"}, rest[0])
			rest = rest[1:]
			if takesValue && len(rest) > 0 {
				rest = rest[1:]
			}
		}
		if base == "timeout" && len(rest) > 0 {
			rest = rest[1:]
		}
		return stripShellWrappers(rest)
	}
	return words
}
