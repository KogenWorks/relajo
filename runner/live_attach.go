package runner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const (
	liveSessionMarker = "relajo-live-session"
	shownAttach       = "tmux attach-session"
	detachNote        = "relajo: attaching to the live session; press Ctrl-b then d, or close this terminal, to detach and leave it running"
	endedLiveSession  = "relajo: the live session ended before rel could attach; to start it again add --force"

	findLivePaneScript = `find_live_pane() {
command -v tmux >/dev/null 2>&1 || return 0
for socket in "${TMUX_TMPDIR:-/tmp}/tmux-$(id -u)"/*; do
[ -S "$socket" ] || continue
panes=$(tmux -S "$socket" list-panes -a -F '#{pane_pid} #{session_id}:#{window_id}.#{pane_id}' 2>/dev/null) || continue
target=$({ printf '%s\n' "$panes"; echo ---; ps -A -ww -o pid=,ppid=,args=; } | awk -v harness="$harness" -v id="$id" '
$0 == "---" { listing = 1; next }
!listing { pane[$1] = $2; next }
{
parent[$1] = $2
program = $3; sub(/.*\//, "", program)
script = $4; sub(/.*\//, "", script)
if (program != harness && script != harness) next
line = $0 " "
if (index(line, " --print ") || index(line, " exec ")) next
resumed = index(line, " --resume " id " ") || index(line, " --conversation " id " ") || (index(line, " resume ") && index(line, " " id " "))
if (index(line, " --session-id " id " ") || (resumed && !index(line, " --fork-session "))) found[$1] = 1
}
END { for (pid in found) for (p = pid; p > 1; p = parent[p]) if (p in pane) { print pane[p]; exit } }
')
[ -n "$target" ] && return 0
done
target=
}
`
)

func liveSessionScript(harness, sessionID, body string) string {
	return "harness=" + shellQuote(harness) + "\nid=" + shellQuote(sessionID) + "\n" + findLivePaneScript + "find_live_pane\n" + body
}

func attachOrRunScript(harness, sessionID string, otherwise HarnessCommand) string {
	attach := `if [ -n "$target" ]; then
echo ` + shellQuote(detachNote) + ` >&2
sleep 2
exec env -u TMUX tmux -S "$socket" attach-session -t "$target"
fi
exec ` + otherwise.withEnvInArgs().Format()
	return liveSessionScript(harness, sessionID, attach)
}

func RefuseRestart(resume HarnessCommand) HarnessCommand {
	resume.Args = []string{"/bin/sh", "-c", "echo " + shellQuote(endedLiveSession) + " >&2; exit 1"}
	resume.Env = nil
	resume.Shown = shownAttach
	return resume
}

func SessionLive(ctx context.Context, store *Store, sshRunner SSHRunner, cfg Config, sess Session, resume HarnessCommand) (bool, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	host, isRemote, err := owningRemoteHost(ctx, store, sshRunner, cfg, sess)
	if err != nil {
		return false, err
	}
	probe := liveSessionScript(sess.Harness, resume.Session, `if [ -n "$target" ]; then echo `+liveSessionMarker+`; fi`)
	if !isRemote {
		return localSessionLive(ctx, probe)
	}
	out, err := sshRunner.RunSSH(ctx, host.SSH, []string{"sh", "-c", `exec "$SHELL" -lic ` + shellQuote("exec /bin/sh -c "+shellQuote(probe))}, nil)
	if err != nil {
		return false, fmt.Errorf("host %q unreachable: %w", host.Name, errors.Join(ctx.Err(), err))
	}
	return strings.Contains(string(out), liveSessionMarker), nil
}

func localSessionLive(ctx context.Context, probe string) (bool, error) {
	out, err := exec.CommandContext(ctx, "/bin/sh", "-c", probe).Output()
	if err != nil {
		return false, fmt.Errorf("look for a live session: %w", errors.Join(ctx.Err(), err))
	}
	return strings.Contains(string(out), liveSessionMarker), nil
}
