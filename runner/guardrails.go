package runner

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	GuardRuleForcePush          = "force_push"
	GuardRuleHistoryRewritePush = "history_rewrite_push"
	GuardRuleRepoDelete         = "repo_delete"
	GuardRuleRepoVisibilityPub  = "repo_visibility_public"
	GuardRuleWorkerSleepLoop    = "worker_sleep_loop"
	GuardRuleSpawnAgentDirect   = "spawn_agent_direct"
	GuardRuleCoordinatorDirect  = "coordinator_direct_shell"
	DefaultLongSleepThreshold   = 30 * time.Second
)

type GuardDecision struct {
	Denied     bool
	Rule       string
	Reason     string
	Overridden bool
	OverrideID string
}

func CommandIsDestructiveRepo(cmd string) (string, string, bool) {
	for _, seg := range splitShellSegments(cmd) {
		words := skipEnvAssignments(splitShellWords(seg))
		if len(words) == 0 {
			continue
		}
		base := filepath.Base(words[0])
		args := words[1:]

		if base == "git" {
			subIdx := gitSubcommandIndex(args)
			if subIdx >= 0 && args[subIdx] == "push" {
				pushArgs := args[subIdx+1:]
				for _, a := range pushArgs {
					if a == "--" {
						break
					}
					if a == "-f" || a == "--force" || a == "--force-with-lease" || a == "--force-if-includes" ||
						strings.HasPrefix(a, "--force-with-lease=") {
						return GuardRuleForcePush, fmt.Sprintf("refused: destructive git force-push (%s) requires an explicit owner override", a), true
					}
					if a == "--mirror" {
						return GuardRuleHistoryRewritePush, "refused: history-rewriting git push (--mirror) requires an explicit owner override", true
					}
					if strings.HasPrefix(a, "+") && len(a) > 1 {
						return GuardRuleHistoryRewritePush, fmt.Sprintf("refused: history-rewriting git push refspec (%s) requires an explicit owner override", a), true
					}
				}
			}
		}

		if (base == "gh" || base == "glab" || base == "tea") && len(args) >= 2 && args[0] == "repo" && args[1] == "delete" {
			return GuardRuleRepoDelete, fmt.Sprintf("refused: repository deletion (%s repo delete) requires an explicit owner override", base), true
		}

		if base == "gh" && len(args) >= 2 && args[0] == "repo" && args[1] == "edit" {
			if hasFlagValue(args[2:], "--visibility", "public") {
				return GuardRuleRepoVisibilityPub, "refused: changing repository visibility to public requires an explicit owner override", true
			}
		}

		if base == "glab" && len(args) >= 2 && args[0] == "repo" && args[1] == "update" {
			if hasFlagValue(args[2:], "--visibility", "public") {
				return GuardRuleRepoVisibilityPub, "refused: changing repository visibility to public requires an explicit owner override", true
			}
		}
	}
	return "", "", false
}

func gitSubcommandIndex(args []string) int {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "-C" || a == "-c" || a == "--git-dir" || a == "--work-tree" || a == "--namespace" || a == "--exec-path" {
			i += 2
			continue
		}
		if strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree=") || strings.HasPrefix(a, "--namespace=") || strings.HasPrefix(a, "-") {
			i++
			continue
		}
		return i
	}
	return -1
}

func hasFlagValue(args []string, flag, want string) bool {
	wantLower := strings.ToLower(want)
	prefix := flag + "="
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, prefix) {
			if strings.ToLower(strings.TrimSpace(strings.TrimPrefix(a, prefix))) == wantLower {
				return true
			}
			continue
		}
		if a == flag && i+1 < len(args) {
			if strings.ToLower(strings.TrimSpace(args[i+1])) == wantLower {
				return true
			}
		}
	}
	return false
}

func CommandIsLongWorkerSleepOrPoll(cmd string, threshold time.Duration) (string, string, bool) {
	if threshold <= 0 {
		threshold = DefaultLongSleepThreshold
	}
	for _, seg := range splitShellSegments(cmd) {
		words := skipEnvAssignments(splitShellWords(seg))
		if len(words) == 0 {
			continue
		}
		for i, w := range words {
			if w == "sleep" || filepath.Base(w) == "sleep" {
				isCmdPos := i == 0 || (i > 0 && (words[i-1] == "do" || words[i-1] == "then" || words[i-1] == "else" || words[i-1] == "exec"))
				if !isCmdPos {
					continue
				}
				if i+1 < len(words) {
					if dur, ok := ParseSleepDuration(words[i+1]); ok && dur >= threshold {
						return GuardRuleWorkerSleepLoop, fmt.Sprintf("refused: long sleep (%s) is not allowed; %s", words[i+1], relajoRedirect), true
					}
				}
			}
		}
	}
	if sleepsInLoop(cmd, 0) {
		return GuardRuleWorkerSleepLoop, "refused: polling loop with sleep is not allowed; " + relajoRedirect, true
	}
	return "", "", false
}

func sleepsInLoop(script string, depth int) bool {
	for _, words := range scanShell(script).segments {
		words = skipEnvAssignments(words)
		if len(words) == 0 {
			continue
		}
		if words[0] == "done" {
			depth--
			continue
		}
		if opensLoop(words) {
			depth++
		}
		command := stripShellWrappers(words)
		if len(command) == 0 {
			continue
		}
		if depth > 0 && filepath.Base(command[0]) == "sleep" {
			return true
		}
		if inner, ok := shellCommandScript(command); ok && sleepsInLoop(inner, depth) {
			return true
		}
	}
	return false
}

func opensLoop(words []string) bool {
	for _, word := range words {
		switch word {
		case "while", "until", "for":
			return true
		case "do", "then", "else", "if", "!", "{", "time":
		default:
			return false
		}
	}
	return false
}

func ParseSleepDuration(arg string) (time.Duration, bool) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return 0, false
	}
	multiplier := time.Second
	numPart := arg
	switch {
	case strings.HasSuffix(arg, "s"):
		multiplier = time.Second
		numPart = strings.TrimSuffix(arg, "s")
	case strings.HasSuffix(arg, "m"):
		multiplier = time.Minute
		numPart = strings.TrimSuffix(arg, "m")
	case strings.HasSuffix(arg, "h"):
		multiplier = time.Hour
		numPart = strings.TrimSuffix(arg, "h")
	case strings.HasSuffix(arg, "d"):
		multiplier = 24 * time.Hour
		numPart = strings.TrimSuffix(arg, "d")
	}
	v, err := strconv.ParseFloat(numPart, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return time.Duration(v * float64(multiplier)), true
}
