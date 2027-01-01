package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func handoffCmd(opts *appOpts) *cobra.Command {
	hc := &cobra.Command{
		Use:   "handoff",
		Short: "Track and complete baton handoffs between sessions",
	}

	var proof string
	var pointers []string
	doneCmd := &cobra.Command{
		Use:   "done <id>",
		Short: "Mark a tracked handoff done and forward the completion envelope to its notify target",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			h, msgRes, err := runner.CompleteAndNotifyHandoff(cmd.Context(), store, cfg, runner.CompleteHandoffOptions{
				DBPath:     dbPath,
				ID:         id,
				Proof:      proof,
				Pointers:   pointers,
				WakeRunner: runner.ExecResumeRunner{},
				Logger:     log.New(opts.errOut, "", log.LstdFlags),
				Now:        time.Now(),
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, "handoff not found")
				}
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			msg := fmt.Sprintf("status=%s notify=%s message=%s", h.Status, msgRes.TargetSession.ID, msgRes.Message.ID)
			if h.Proof != "" {
				msg += fmt.Sprintf(" proof=%q", h.Proof)
			}
			if msgRes.Remote {
				msg += " remote_host=" + msgRes.RemoteHost
			}
			r.Note(h.ID, msg)
			return r.Flush()
		},
	}
	doneCmd.Flags().StringVar(&proof, "proof", "", "verification proof for the completed handoff")
	doneCmd.Flags().StringArrayVar(&pointers, "pointer", nil, "artifact or commit pointer (repeatable)")

	var statusFilter string
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List tracked handoffs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("handoff", err.Error())
			}
			defer store.Close()
			handoffs, err := store.ListHandoffs(cmd.Context(), statusFilter)
			if err != nil {
				return opts.fail("handoff", err.Error())
			}
			r := opts.report(opts.out)
			for _, h := range handoffs {
				from := h.FromSessionID
				if from == "" {
					from = "-"
				}
				msg := fmt.Sprintf("status=%s from=%s to=%s notify=%s message=%s", h.Status, from, h.ToSessionID, h.ThenNotifySessionID, h.MessageID)
				if h.Proof != "" {
					msg += fmt.Sprintf(" proof=%q", h.Proof)
				}
				if h.ResultMessageID != "" {
					msg += " result_message=" + h.ResultMessageID
				}
				r.Note(h.ID, msg)
			}
			return r.Flush()
		},
	}
	listCmd.Flags().StringVar(&statusFilter, "status", "", "filter by status (open, done)")

	hc.AddCommand(doneCmd, listCmd)
	return hc
}

func inboxCmd(opts *appOpts) *cobra.Command {
	var ownerOnly bool
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "List pending messages or owner-gated approval requests",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("inbox", err.Error())
			}
			defer store.Close()
			var msgs []runner.Message
			if ownerOnly {
				msgs, err = store.ListOwnerInbox(cmd.Context())
			} else {
				msgs, err = store.ListUndeliveredMessages(cmd.Context())
			}
			if err != nil {
				return opts.fail("inbox", err.Error())
			}
			r := opts.report(opts.out)
			for _, m := range msgs {
				sender := m.SenderSessionID
				if sender == "" {
					sender = "-"
				}
				status := "undelivered"
				if m.NeedsOwner && !m.DeliveredAt.Valid {
					status = "awaiting_owner"
				} else if m.DeliveredAt.Valid {
					status = "delivered"
				}
				alias, err := store.AliasField(cmd.Context(), "receiver_alias", m.SessionID)
				if err != nil {
					return opts.fail("inbox", err.Error())
				}
				body, err := runner.InjectedMessageBody(store.Path, m)
				if err != nil {
					return opts.fail("inbox", err.Error())
				}
				msg := fmt.Sprintf("sender=%s receiver=%s%s status=%s needs_owner=%t text=%q", sender, m.SessionID, alias, status, m.NeedsOwner, body)
				r.Note(m.ID, msg)
			}
			return r.Flush()
		},
	}
	cmd.Flags().BoolVar(&ownerOnly, "owner", false, "list messages marked --needs-owner awaiting human approval")
	return cmd
}
