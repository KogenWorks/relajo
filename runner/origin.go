package runner

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	RoleCoordinator  = "coordinator"
	RoleWorker       = "worker"
	RoleOrchestrator = "orchestrator"
	RoleDirect       = "direct"

	transcriptHeadLines      = 20
	transcriptTailBytes      = 1 << 20
	transcriptFirstTailBytes = 1 << 16
	maxAncestors             = 32
)

type OriginSignals struct {
	Role            string
	Entrypoint      string
	HeadlessProcess bool
}

type transcriptOrigin struct {
	subagent   bool
	headless   bool
	originator string
	entrypoint string
}

func SessionRole(in HookInput, signals OriginSignals) (string, error) {
	origin, err := readTranscriptOrigin(in.TranscriptPath)
	entrypoint := origin.entrypoint
	if entrypoint == "" {
		entrypoint = signals.Entrypoint
	}
	switch {
	case signals.Role == RoleDirect:
		return RoleDirect, err
	case in.AgentID != "" || origin.subagent:
		return RoleWorker, err
	case signals.Role != "":
		return signals.Role, err
	case signals.HeadlessProcess || origin.headless || headlessEntrypoint(entrypoint):
		return RoleWorker, err
	}
	return RoleCoordinator, err
}

func headlessEntrypoint(entrypoint string) bool {
	return strings.HasPrefix(entrypoint, "sdk-") || entrypoint == "mcp" || entrypoint == "claude-code-github-action"
}

func SessionNeedsKind(ctx context.Context, store *Store, in HookInput, envSession string) bool {
	id := in.EffectiveSessionID(envSession)
	if id == "" || in.AgentID != "" || in.Kind != "" {
		return false
	}
	sess, err := store.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	return err == nil && sess.Kind == ""
}

func KnownSessionKind(ctx context.Context, store *Store, in HookInput, envSession string) (string, error) {
	id := in.EffectiveSessionID(envSession)
	if in.Kind != "" || store == nil || id == "" {
		return in.Kind, nil
	}
	sess, err := store.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return sess.Kind, err
}

func KindForRole(role string) string {
	if role == RoleCoordinator || role == RoleOrchestrator || role == RoleDirect {
		return KindInteractive
	}
	return KindWorker
}

func (origin transcriptOrigin) sessionKind() string {
	switch {
	case origin.subagent || origin.headless || headlessEntrypoint(origin.entrypoint):
		return KindWorker
	case origin.originator != "" || origin.entrypoint != "":
		return KindInteractive
	}
	return ""
}

func readTranscriptOrigin(path string) (origin transcriptOrigin, err error) {
	if path == "" {
		return origin, nil
	}
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return origin, nil
	}
	if err != nil {
		return origin, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	head := bufio.NewReader(file)
	for range transcriptHeadLines {
		line, readErr := head.ReadBytes('\n')
		origin.readHeadLine(line)
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return origin, readErr
		}
	}

	info, err := file.Stat()
	if err != nil {
		return origin, err
	}
	origin.entrypoint, err = tailEntrypoint(file, info.Size())
	return origin, err
}

func tailEntrypoint(file io.ReaderAt, size int64) (string, error) {
	for _, window := range []int64{transcriptFirstTailBytes, transcriptTailBytes} {
		tail := make([]byte, min(size, window))
		read, err := file.ReadAt(tail, size-int64(len(tail)))
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if entrypoint := lastEntrypoint(tail[:read]); entrypoint != "" || window >= size {
			return entrypoint, nil
		}
	}
	return "", nil
}

func lastEntrypoint(lines []byte) string {
	for len(lines) > 0 {
		start := bytes.LastIndexByte(lines, '\n') + 1
		line := lines[start:]
		lines = lines[:max(0, start-1)]
		if !bytes.Contains(line, []byte(`"entrypoint"`)) {
			continue
		}
		var entry struct {
			Entrypoint string `json:"entrypoint"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Entrypoint != "" {
			return entry.Entrypoint
		}
	}
	return ""
}

func (origin *transcriptOrigin) readHeadLine(line []byte) {
	var entry struct {
		Type        string `json:"type"`
		IsSidechain bool   `json:"isSidechain"`
		Payload     struct {
			Originator string          `json:"originator"`
			Source     json.RawMessage `json:"source"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return
	}
	if entry.IsSidechain {
		origin.subagent = true
	}
	if entry.Type != "session_meta" {
		return
	}
	var source map[string]json.RawMessage
	if json.Unmarshal(entry.Payload.Source, &source) == nil && source["subagent"] != nil {
		origin.subagent = true
	}
	origin.originator = entry.Payload.Originator
	if entry.Payload.Originator == "codex_exec" || string(entry.Payload.Source) == `"exec"` {
		origin.headless = true
	}
}

type processEntry struct {
	parent int
	args   []string
}

func HarnessProcessIsHeadless(ctx context.Context, pid int) (bool, error) {
	out, err := exec.CommandContext(ctx, "ps", "-A", "-ww", "-o", "pid=,ppid=,command=").Output()
	if err != nil {
		return false, err
	}
	table := map[int]processEntry{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		id, idErr := strconv.Atoi(fields[0])
		parent, parentErr := strconv.Atoi(fields[1])
		if idErr == nil && parentErr == nil {
			table[id] = processEntry{parent: parent, args: fields[2:]}
		}
	}
	for range maxAncestors {
		entry, ok := table[pid]
		if !ok {
			break
		}
		if harness, args, found := harnessInvocation(entry.args); found {
			return headlessInvocation(harness, args), nil
		}
		pid = entry.parent
	}
	return false, nil
}

func harnessInvocation(argv []string) (string, []string, bool) {
	for i := range min(2, len(argv)) {
		name := filepath.Base(argv[i])
		if name == HarnessClaude || name == HarnessCodex || name == HarnessAgy {
			return name, argv[i+1:], true
		}
		if !slices.Contains([]string{"sh", "bash", "zsh", "node"}, name) {
			break
		}
	}
	return "", nil, false
}

func headlessInvocation(harness string, args []string) bool {
	if harness == HarnessCodex {
		for i := 0; i < len(args); i++ {
			if slices.Contains([]string{"-c", "--config", "-m", "--model", "-C", "--cd", "-p", "--profile", "-s", "--sandbox", "-a"}, args[i]) {
				i++
				continue
			}
			if !strings.HasPrefix(args[i], "-") {
				return args[i] == "exec" || args[i] == "e"
			}
		}
		return false
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "-p" || arg == "--print" || (harness == HarnessAgy && arg == "--prompt") {
			return true
		}
	}
	return false
}
