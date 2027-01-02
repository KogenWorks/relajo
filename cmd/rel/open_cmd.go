package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func sessionOpenCmd(opts *appOpts) *cobra.Command {
	var launch runner.InteractiveLaunch
	var cwd string
	var printOnly bool
	var alias string
	cmd := &cobra.Command{
		Use:   "open <claude|codex|agy> [--mode <orchestrator|direct>]",
		Short: "Open an interactive terminal session as an orchestrator or for direct work",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			launch.Harness = args[0]
			var err error
			if launch.RelBin, err = os.Executable(); err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			if opts.dbPath != "" {
				if launch.DBPath, err = filepath.Abs(opts.dbPath); err != nil {
					return opts.fail(launch.Harness, err.Error())
				}
			}
			cfg, err := runner.LoadConfig("")
			if err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			launch.AllowBypass = cfg.AllowBypass
			hc, err := runner.BuildInteractiveCommand(launch)
			if err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			if alias != "" {
				if err := runner.ValidateAliasName(alias); err != nil {
					return opts.fail(launch.Harness, err.Error())
				}
				if hc.Session == "" {
					return opts.fail(launch.Harness, fmt.Sprintf("--alias needs a session id at launch, which %s does not have; use rel sessions alias set once it runs", launch.Harness))
				}
			}
			for _, w := range hc.Warnings {
				fmt.Fprintf(opts.errOut, "%s:0:0: warning: %s\n", launch.Harness, w)
			}
			run := hc
			if opts.runsOnTerminal() {
				if run, err = inTmuxWhenInstalled(hc, alias); err != nil {
					return opts.fail(launch.Harness, err.Error())
				}
			}
			if printOnly {
				_, err = fmt.Fprintln(opts.out, run.Format())
				return err
			}
			if alias != "" {
				if err := opts.nameOpenedSession(command.Context(), hc, cwd, alias); err != nil {
					return opts.fail(launch.Harness, err.Error())
				}
			}
			if err := writeTerminalTitle(opts.out, alias, hc.Session, launch.Harness); err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			if err := replaceProcess(run, cwd); err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&launch.Mode, "mode", runner.RoleOrchestrator, "orchestrator (delegate through relajo_spawn) or direct (no tool is blocked)")
	cmd.Flags().StringVar(&launch.Model, "model", "", "model name (default: the harness default)")
	cmd.Flags().StringVar(&launch.Effort, "effort", "", "reasoning effort (low, medium, high)")
	cmd.Flags().StringVar(&cwd, "cwd", "", "workspace folder (default: the current directory)")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print command without running")
	cmd.Flags().StringVar(&alias, "alias", "", "name the session with this alias (claude only); a name in use moves to it")
	return cmd
}

func (o *appOpts) nameOpenedSession(ctx context.Context, hc runner.HarnessCommand, cwd, alias string) (err error) {
	if _, err := exec.LookPath(hc.Args[0]); err != nil {
		return err
	}
	workDir, err := runner.ResolveWorkDir(cmp.Or(cwd, "."))
	if err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	_, _, store, err := o.openEnv()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	startedAt := time.Now().Unix()
	if err := store.UpsertSession(ctx, runner.Session{
		ID:             hc.Session,
		Namespace:      o.namespace,
		Harness:        runner.HarnessClaude,
		Host:           host,
		Cwd:            workDir,
		StartedAt:      startedAt,
		LastActivityAt: startedAt,
	}); err != nil {
		return err
	}
	return store.SetAlias(ctx, alias, hc.Session)
}

func inTmuxWhenInstalled(hc runner.HarnessCommand, alias string) (runner.HarnessCommand, error) {
	tmux, installed, err := runner.FindTmux()
	if err != nil || !installed {
		return hc, err
	}
	if _, err := exec.LookPath(hc.Args[0]); err != nil {
		return hc, err
	}
	id := cmp.Or(hc.Session, uuid.NewString()[:shortSessionIDLength])
	session := runner.TmuxSession{Name: runner.TmuxSessionName(hc.Args[0], id), Title: tmuxTitle(alias, hc.Session, hc.Args[0])}
	hc.Args = runner.TmuxAttachOrCreateArgs(tmux, session, hc.Args)
	return hc, nil
}

func replaceProcess(hc runner.HarnessCommand, cwd string) error {
	program, err := exec.LookPath(hc.Args[0])
	if err != nil {
		return err
	}
	if program, err = filepath.Abs(program); err != nil {
		return err
	}
	if cwd != "" {
		dir, err := runner.ResolveWorkDir(cwd)
		if err != nil {
			return err
		}
		if err := os.Chdir(dir); err != nil {
			return err
		}
		if err := os.Setenv("PWD", dir); err != nil {
			return err
		}
	}
	inherited := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return slices.Contains([]string{"RELAJO_ROLE", "RELAJO_SESSION", runner.JobEnvKey}, name)
	})
	return syscall.Exec(program, hc.Args, append(inherited, hc.Env...))
}
