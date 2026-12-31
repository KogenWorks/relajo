package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func commitmentCmd(opts *appOpts) *cobra.Command {
	cc := &cobra.Command{
		Use:   "commitment",
		Short: "Extract, inspect, close, and re-inject session commitments",
	}

	var sessionID string
	var includeAll bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List commitments for a session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if sessionID == "" {
				return opts.fail("commitment", "session id is required")
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("commitment", err.Error())
			}
			defer store.Close()
			if sessionID, err = store.ResolveAlias(cmd.Context(), sessionID); err != nil {
				return opts.fail("commitment", err.Error())
			}
			var items []runner.Commitment
			if includeAll {
				items, err = store.ListCommitments(cmd.Context(), sessionID)
			} else {
				items, err = store.ListActiveCommitments(cmd.Context(), sessionID)
			}
			if err != nil {
				return opts.fail(sessionID, err.Error())
			}
			r := opts.report(opts.out)
			for _, c := range items {
				msg := fmt.Sprintf("kind=%s status=%s role=%s loc=%s:%d:%d verbatim=%q",
					c.Kind, c.Status, c.SourceRole, c.Locator.Path, c.Locator.Line, c.Locator.Offset, c.Verbatim)
				if c.SupersededBy != "" {
					msg += " superseded_by=" + c.SupersededBy
				}
				if c.ProofType != "" {
					msg += " proof_type=" + c.ProofType
				}
				if c.ProofRef != "" {
					msg += fmt.Sprintf(" proof_ref=%q", c.ProofRef)
				}
				r.Note(c.ID, msg)
			}
			return r.Flush()
		},
	}
	listCmd.Flags().StringVar(&sessionID, "session", "", "session id")
	listCmd.Flags().BoolVar(&includeAll, "all", false, "include closed and superseded commitments")
	_ = listCmd.MarkFlagRequired("session")

	var transcriptPath string
	var forceExtract bool
	extractCmd := &cobra.Command{
		Use:   "extract <session>",
		Short: "Incrementally extract commitments from a session transcript",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			if id, err = store.ResolveAlias(cmd.Context(), id); err != nil {
				return opts.fail(args[0], err.Error())
			}
			added, err := runner.ExtractSessionCommitments(cmd.Context(), store, cfg, nil, id, runner.ExtractCommitmentsOptions{
				TranscriptPath: transcriptPath,
				Trigger:        "manual",
				Force:          forceExtract,
				Now:            time.Now(),
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, "session not found")
				}
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, fmt.Sprintf("extracted=%d", len(added)))
			return r.Flush()
		},
	}
	extractCmd.Flags().StringVar(&transcriptPath, "transcript", "", "override transcript path")
	extractCmd.Flags().BoolVar(&forceExtract, "force", false, "force extraction regardless of delta threshold")

	var closeStatus, proofType, proofRef, proofNote, supersededBy string
	closeCmd := &cobra.Command{
		Use:   "close <id>",
		Short: "Close a commitment with explicit proof, cancellation, or superseding link",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			updated, err := store.CloseCommitment(cmd.Context(), runner.CommitmentCloseRequest{
				ID:        id,
				Status:    closeStatus,
				ProofType: proofType,
				ProofRef:  proofRef,
				ProofNote: proofNote,
				ByID:      supersededBy,
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, "commitment not found")
				}
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			msg := "status=" + updated.Status
			if updated.ProofType != "" {
				msg += " proof_type=" + updated.ProofType
			}
			if updated.ProofRef != "" {
				msg += fmt.Sprintf(" proof_ref=%q", updated.ProofRef)
			}
			if updated.SupersededBy != "" {
				msg += " superseded_by=" + updated.SupersededBy
			}
			r.Note(updated.ID, msg)
			return r.Flush()
		},
	}
	closeCmd.Flags().StringVar(&closeStatus, "status", runner.CommitmentStatusVerifiedDone, "target status (verified_done, cancelled, superseded)")
	closeCmd.Flags().StringVar(&proofType, "proof-type", "", "proof type (check_output, commit, artifact, external_id)")
	closeCmd.Flags().StringVar(&proofRef, "proof-ref", "", "proof reference")
	closeCmd.Flags().StringVar(&proofNote, "note", "", "optional note or cancellation reason")
	closeCmd.Flags().StringVar(&supersededBy, "by", "", "replacement commitment id when superseding")

	var remindJSON bool
	remindCmd := &cobra.Command{
		Use:   "remind <session>",
		Short: "Print the bounded data-framed commitment reminder for a session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			if id, err = store.ResolveAlias(cmd.Context(), id); err != nil {
				return opts.fail(args[0], err.Error())
			}
			active, err := store.ListActiveCommitments(cmd.Context(), id)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			reminder := runner.FormatCommitmentReminder(active, cfg.StandingOrdersPointers)
			if remindJSON {
				encoded, err := json.Marshal(struct {
					SessionID string `json:"session_id"`
					Reminder  string `json:"reminder"`
					Length    int    `json:"length"`
				}{
					SessionID: id,
					Reminder:  reminder,
					Length:    len(reminder),
				})
				if err != nil {
					return opts.fail(id, err.Error())
				}
				_, err = fmt.Fprintln(opts.out, string(encoded))
				return err
			}
			_, err = io.WriteString(opts.out, reminder)
			return err
		},
	}
	remindCmd.Flags().BoolVar(&remindJSON, "json", false, "emit reminder as JSON")

	cc.AddCommand(listCmd, extractCmd, closeCmd, remindCmd)
	cc.AddCommand(jobCommitmentCmds(opts)...)
	return cc
}
