package main

import (
	"fmt"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func sessionAliasCmd(opts *appOpts) *cobra.Command {
	ac := &cobra.Command{
		Use:   "alias",
		Short: "Name sessions with short aliases that work wherever a session id is accepted",
	}

	setCmd := &cobra.Command{
		Use:   "set <name> <session>",
		Short: "Give a session an alias, moving the name if another session has it",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, target := args[0], args[1]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(name, err.Error())
			}
			defer store.Close()
			sess, err := runner.AssignAlias(cmd.Context(), store, cfg, nil, name, target)
			if err != nil {
				return opts.fail(name, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(name, "session="+sess.ID)
			return r.Flush()
		},
	}

	clearCmd := &cobra.Command{
		Use:   "clear <name>",
		Short: "Remove an alias",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(name, err.Error())
			}
			defer store.Close()
			if err := store.ClearAlias(cmd.Context(), name); err != nil {
				return opts.fail(name, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(name, "cleared")
			return r.Flush()
		},
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List aliases with their session and owning host",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			if err := store.RefreshAliases(cmd.Context()); err != nil {
				return opts.fail("sessions", err.Error())
			}
			aliases, err := store.ListAliases(cmd.Context())
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			r := opts.report(opts.out)
			for _, alias := range aliases {
				if alias.Cleared {
					continue
				}
				sess, err := store.GetSession(cmd.Context(), alias.SessionID)
				if err != nil {
					return opts.fail(alias.Name, err.Error())
				}
				r.Note(alias.Name, fmt.Sprintf("session=%s host=%s", sess.ID, sess.Host))
			}
			return r.Flush()
		},
	}

	ac.AddCommand(setCmd, clearCmd, listCmd)
	return ac
}
