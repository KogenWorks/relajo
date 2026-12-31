package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func guardCmd(opts *appOpts) *cobra.Command {
	gc := &cobra.Command{
		Use:   "guard",
		Short: "Manage pre-tool guardrail owner overrides",
	}

	oc := &cobra.Command{
		Use:   "override",
		Short: "Manage explicit owner override records for destructive commands",
	}

	var cmdText, rule, reason, approvedBy, expiresStr string
	addCmd := &cobra.Command{
		Use:   "add",
		Short: "Record an explicit owner override for an exact command",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(cmdText) == "" {
				return opts.fail("guard", "--command is required")
			}
			if strings.TrimSpace(approvedBy) == "" {
				return opts.fail("guard", "--approved-by is required")
			}
			ov := runner.GuardOverride{
				Namespace:  opts.namespace,
				Command:    cmdText,
				Rule:       rule,
				Reason:     reason,
				ApprovedBy: approvedBy,
			}
			if expiresStr != "" {
				if t, err := time.Parse(time.RFC3339, expiresStr); err == nil {
					ov.ExpiresAt = sql.NullInt64{Int64: t.Unix(), Valid: true}
				} else if d, err := time.ParseDuration(expiresStr); err == nil && d > 0 {
					ov.ExpiresAt = sql.NullInt64{Int64: time.Now().Add(d).Unix(), Valid: true}
				} else {
					return opts.fail("guard", fmt.Sprintf("invalid --expires value %q (want RFC3339 or positive duration)", expiresStr))
				}
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("guard", err.Error())
			}
			defer store.Close()
			saved, err := store.AddGuardOverride(cmd.Context(), ov)
			if err != nil {
				return opts.fail("guard", err.Error())
			}
			r := opts.report(opts.out)
			r.Note(saved.ID, fmt.Sprintf("approved_by=%s command=%q", saved.ApprovedBy, saved.Command))
			return r.Flush()
		},
	}
	addCmd.Flags().StringVar(&cmdText, "command", "", "exact command string to allow")
	addCmd.Flags().StringVar(&rule, "rule", "", "guard rule name")
	addCmd.Flags().StringVar(&reason, "reason", "", "reason for override")
	addCmd.Flags().StringVar(&approvedBy, "approved-by", "", "owner approving the override")
	addCmd.Flags().StringVar(&expiresStr, "expires", "", "optional expiry (RFC3339 timestamp or duration like 1h)")

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List owner override records",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("guard", err.Error())
			}
			defer store.Close()
			overrides, err := store.ListGuardOverrides(cmd.Context())
			if err != nil {
				return opts.fail("guard", err.Error())
			}
			r := opts.report(opts.out)
			for _, ov := range overrides {
				msg := fmt.Sprintf("approved_by=%s command=%q", ov.ApprovedBy, ov.Command)
				if ov.Rule != "" {
					msg += " rule=" + ov.Rule
				}
				if ov.ExpiresAt.Valid {
					msg += " expires_at=" + time.Unix(ov.ExpiresAt.Int64, 0).UTC().Format(time.RFC3339)
				}
				if ov.Reason != "" {
					msg += fmt.Sprintf(" reason=%q", ov.Reason)
				}
				r.Note(ov.ID, msg)
			}
			return r.Flush()
		},
	}

	removeCmd := &cobra.Command{
		Use:   "remove <id>",
		Short: "Delete an owner override record",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			if err := store.DeleteGuardOverride(cmd.Context(), id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, "override not found")
				}
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, "removed")
			return r.Flush()
		},
	}

	oc.AddCommand(addCmd, listCmd, removeCmd)
	gc.AddCommand(oc)
	return gc
}
