package runner

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const (
	GuardRuleLocalDestructive = "local_destructive"
)

func coordinatorDestructiveCommand(words []string) (string, bool) {
	base := filepath.Base(words[0])
	args := words[1:]
	if base == "rm" && hasShortFlag(args, "rR", "--recursive") && slices.ContainsFunc(args, func(a string) bool { return filepath.Base(a) == ".git" }) {
		return "rm -r .git", true
	}
	if base != "git" {
		return "", false
	}
	index := gitSubcommandIndex(args)
	if index < 0 {
		return "", false
	}
	sub, rest := args[index], args[index+1:]
	destructive := false
	switch sub {
	case "reset":
		destructive = slices.Contains(rest, "--hard")
	case "clean":
		destructive = hasShortFlag(rest, "f", "--force") && !hasShortFlag(rest, "n", "--dry-run")
	case "checkout":
		destructive = slices.Contains(rest, ".") || hasShortFlag(rest, "f", "--force")
	case "restore":
		destructive = slices.Contains(rest, ".")
	case "branch":
		destructive = hasShortFlag(rest, "D", "")
	case "push":
		destructive = hasShortFlag(rest, "d", "--delete") || slices.ContainsFunc(rest, func(a string) bool { return strings.HasPrefix(a, ":") })
	case "stash":
		destructive = len(rest) > 0 && (rest[0] == "drop" || rest[0] == "clear")
	}
	return "git " + sub, destructive
}

func hasShortFlag(args []string, letters, long string) bool {
	for _, a := range args {
		if long != "" && a == long {
			return true
		}
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a[1:], letters) {
			return true
		}
	}
	return false
}

func coordinatorAgentLaunch(words []string) (string, bool) {
	base := filepath.Base(words[0])
	var inspect []string
	switch base {
	case "claude":
		inspect = []string{"--version", "-v", "--help", "-h", "mcp", "doctor", "config"}
	case "agy":
		if len(words) > 2 && words[1] == "agentapi" && words[2] != "new-conversation" {
			return "", false
		}
		inspect = []string{"--version", "--help", "-h", "help", "models", "usage", "conversations", "agent", "agents", "changelog", "mcp", "plugin", "plugins"}
	case "codex":
		return "codex", true
	default:
		return "", false
	}
	if len(words) > 1 && slices.Contains(inspect, words[1]) {
		return "", false
	}
	return base, true
}

func coordinatorHardBlock(cmd string) (string, string, bool) {
	for _, words := range unwrappedCommands(cmd) {
		joined := joinShellWords(words)
		if rule, reason, ok := CommandIsDestructiveRepo(joined); ok {
			return rule, reason, true
		}
		if name, ok := coordinatorDestructiveCommand(words); ok {
			return GuardRuleLocalDestructive, fmt.Sprintf("refused: destructive repository command (%s) requires an explicit owner override", name), true
		}
		if name, ok := coordinatorAgentLaunch(words); ok {
			return GuardRuleSpawnAgentDirect, fmt.Sprintf("refused: starting another agent (%s) directly is not allowed; use relajo_spawn instead", name), true
		}
		if rule, reason, ok := CommandIsLongWorkerSleepOrPoll(joined, DefaultLongSleepThreshold); ok {
			return rule, reason, true
		}
	}
	return "", "", false
}

func joinShellWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = shellQuote(w)
	}
	return strings.Join(quoted, " ")
}

func coordinatorRoutineCommand(cmd string) bool {
	scan := scanShell(cmd)
	if !scan.plain || len(scan.segments) == 0 {
		return false
	}
	for _, words := range scan.segments {
		if !routineSegment(words) {
			return false
		}
	}
	return true
}

func routineSegment(words []string) bool {
	harmlessAssignments := []string{"CGO_ENABLED", "GOOS", "GOARCH", "GOCACHE", "TMPDIR", "CI", "NODE_ENV", "RAILS_ENV", "MIX_ENV"}
	command := skipEnvAssignments(words)
	for _, assignment := range words[:len(words)-len(command)] {
		name, _, _ := strings.Cut(assignment, "=")
		if !slices.Contains(harmlessAssignments, name) {
			return false
		}
	}
	if len(command) == 0 {
		return false
	}
	name, args := command[0], command[1:]
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	if name == "bin/rails" {
		return first == "test"
	}
	if filepath.Base(name) == "rel" {
		return true
	}
	switch name {
	case "ls", "pwd", "cat", "head", "tail", "wc", "grep", "stat", "file", "du", "df", "which", "echo", "printf", "date", "uname", "diff", "cut", "tr", "jq", "cd", "test", "true", "ps", "printenv", "sleep", "pytest":
		return true
	case "rg":
		return !hasArgPrefix(args, "--pre")
	case "find":
		return !hasArgPrefix(args, "-exec", "-ok", "-delete", "-fprint", "-fls")
	case "sort", "tree":
		return !hasArgPrefix(args, "-o", "--output")
	case "git":
		return routineGit(args)
	case "go":
		if hasArgPrefix(args, "-exec", "-toolexec", "-vettool") {
			return false
		}
		if first == "env" {
			return !hasArgPrefix(args, "-w", "-u")
		}
		return slices.Contains([]string{"build", "test", "vet", "list", "version", "doc"}, first)
	case "gofmt":
		return (slices.Contains(args, "-l") || slices.Contains(args, "-d")) && !slices.Contains(args, "-w")
	case "make":
		return len(args) > 0 && !slices.ContainsFunc(args, func(a string) bool {
			return !slices.Contains([]string{"test", "build", "check", "lint"}, a)
		})
	case "npm", "pnpm", "yarn":
		if first == "run" && len(args) > 1 {
			return slices.Contains([]string{"build", "test", "lint", "typecheck", "check"}, args[1])
		}
		return first == "test"
	case "cargo":
		return slices.Contains([]string{"build", "test", "check", "clippy"}, first)
	case "mix":
		return first == "test" || first == "compile"
	case "swift":
		return first == "build" || first == "test"
	case "rails":
		return first == "test"
	case "gh":
		return len(args) > 1 && slices.Contains([]string{"pr", "issue", "run", "repo"}, first) && slices.Contains([]string{"view", "list", "status", "checks", "diff"}, args[1])
	}
	return false
}

func hasArgPrefix(args []string, prefixes ...string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(a, p) })
	})
}

func routineGit(args []string) bool {
	for len(args) > 0 {
		if args[0] == "--no-pager" {
			args = args[1:]
		} else if args[0] == "-C" && len(args) > 1 {
			args = args[2:]
		} else {
			break
		}
	}
	if len(args) == 0 {
		return false
	}
	sub, rest := args[0], args[1:]
	if hasArgPrefix(rest, "--output", "--open-files-in-pager", "-O", "--ext-diff") {
		return false
	}
	only := func(allowed ...string) bool {
		return !slices.ContainsFunc(rest, func(a string) bool { return !slices.Contains(allowed, a) })
	}
	switch sub {
	case "status", "log", "diff", "show", "rev-parse", "ls-files", "ls-tree", "blame", "grep", "describe":
		return true
	case "branch":
		return only("-a", "-r", "-v", "-vv", "--list", "--all", "--show-current")
	case "tag":
		return only("-l", "--list")
	case "remote":
		return only("-v") || (len(rest) > 0 && (rest[0] == "show" || rest[0] == "get-url"))
	case "stash":
		return len(rest) > 0 && (rest[0] == "list" || rest[0] == "show")
	case "config":
		return len(rest) > 0 && (rest[0] == "--get" || rest[0] == "--list" || rest[0] == "-l")
	}
	return false
}
