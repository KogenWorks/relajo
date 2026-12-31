package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func sessionOpenCmd(opts *appOpts) *cobra.Command {
	var launch runner.InteractiveLaunch
	var cwd string
	var printOnly bool
	cmd := &cobra.Command{
		Use:   "open <claude|codex|agy> --mode <orchestrator|direct>",
		Short: "Open an interactive terminal session as an orchestrator or for direct work",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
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
			hc, err := runner.BuildInteractiveCommand(launch)
			if err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			for _, w := range hc.Warnings {
				fmt.Fprintf(opts.errOut, "%s:0:0: warning: %s\n", launch.Harness, w)
			}
			if printOnly {
				_, err = fmt.Fprintln(opts.out, hc.Format())
				return err
			}
			if err := replaceProcess(hc, cwd); err != nil {
				return opts.fail(launch.Harness, err.Error())
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&launch.Mode, "mode", "", "orchestrator (delegate through relajo_spawn) or direct (no tool is blocked)")
	cmd.Flags().StringVar(&launch.Model, "model", "", "model name (default: the harness default)")
	cmd.Flags().StringVar(&launch.Effort, "effort", "", "reasoning effort (low, medium, high)")
	cmd.Flags().StringVar(&cwd, "cwd", "", "workspace folder (default: the current directory)")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print command without running")
	_ = cmd.MarkFlagRequired("mode")
	return cmd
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
