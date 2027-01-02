package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func sessionsCmd(opts *appOpts) *cobra.Command {
	sc := &cobra.Command{
		Use:   "sessions",
		Short: "Start, resume, stop, index, search, and sync agent sessions",
	}

	var fHarness, fHost, fKind, fOutcome, fRuntime, fCache, fCwd, fParent string
	var listLimit int
	var listFull, listJSON, listRefresh bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List and filter indexed sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			filter := runner.SessionFilter{
				Harness:      fHarness,
				Host:         fHost,
				Kind:         fKind,
				Outcome:      fOutcome,
				RuntimeState: fRuntime,
				CacheState:   fCache,
				Cwd:          fCwd,
				ParentID:     fParent,
			}
			if cmd.Flags().Changed("namespace") {
				filter.Namespace = opts.namespace
			}
			if listRefresh {
				if err := store.RefreshAliases(cmd.Context()); err != nil {
					return opts.fail("sessions", err.Error())
				}
			}
			if filter.ParentID, err = store.ResolveCachedAlias(cmd.Context(), filter.ParentID); err != nil {
				return opts.fail("sessions", err.Error())
			}
			if listLimit < 0 {
				return opts.fail("sessions", fmt.Sprintf("invalid --limit %d: must not be negative", listLimit))
			}
			now := time.Now()
			sessions, total, err := store.ListSessionsFilteredBounded(cmd.Context(), filter, cfg, now, listLimit, listFull)
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			compact := !listFull && !cmd.Flags().Changed("limit")
			localHost, err := os.Hostname()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			truncatedMsg := ""
			if !listFull && listLimit > 0 && total > listLimit {
				truncatedMsg = truncationMessage(listLimit, total, "sessions")
			}
			aliases, err := store.AliasNames(cmd.Context())
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			if listJSON {
				type sessionListEntry struct {
					runner.CatalogRow
					StartedAt         string   `json:"started_at,omitempty"`
					Aliases           []string `json:"aliases,omitempty"`
					LastAction        string   `json:"last_action,omitempty"`
					LastActionAt      string   `json:"last_action_at,omitempty"`
					DerivedCacheState string   `json:"cache_state"`
					LiveRuntimeState  string   `json:"live_runtime_state"`
				}
				entries := make([]sessionListEntry, 0, len(sessions))
				for _, s := range sessions {
					view := runner.ViewListedSession(cmd.Context(), store, s, now)
					row := runner.SessionToCatalogRow(s)
					row.State = view.State
					if compact {
						compactCatalogRow(&row, localHost)
					}
					lastActionAt := ""
					if view.LastEntryAt > 0 {
						lastActionAt = time.Unix(view.LastEntryAt, 0).UTC().Format(time.RFC3339)
					}
					entries = append(entries, sessionListEntry{
						CatalogRow:        row,
						StartedAt:         formatStartedAt(row.StartedAt),
						Aliases:           aliases[s.ID],
						LastAction:        view.LastAction,
						LastActionAt:      lastActionAt,
						DerivedCacheState: runner.DeriveCacheState(s, cfg, now),
						LiveRuntimeState:  runner.EffectiveRuntimeState(s),
					})
				}
				if compact {
					if entries, err = fitJSONRows(opts.errOut, entries, total, "sessions"); err != nil {
						return opts.fail("sessions", err.Error())
					}
				}
				return writeJSON(opts.out, entries)
			}
			r := opts.report(opts.out)
			for _, s := range sessions {
				view := runner.ViewListedSession(cmd.Context(), store, s, now)
				msg := "harness=" + s.Harness
				if !compact || s.Namespace != runner.DefaultNamespace {
					msg += " namespace=" + s.Namespace
				}
				if !compact || s.Host != "" && s.Host != localHost {
					msg += " host=" + s.Host
				}
				if !compact || view.State != "" {
					msg += " state=" + view.State
				}
				if startedAt := formatStartedAt(s.StartedAt); startedAt != "" {
					msg += " started_at=" + startedAt
				}
				msg += fmt.Sprintf(" runtime_state=%s cache_state=%s", runner.EffectiveRuntimeState(s), runner.DeriveCacheState(s, cfg, now))
				if view.LastAction != "" {
					msg += " last_action=" + view.LastAction
				}
				if view.LastEntryAt > 0 {
					msg += " time=" + time.Unix(view.LastEntryAt, 0).UTC().Format(time.RFC3339)
				}
				if s.JobID != "" {
					msg += " job=" + s.JobID
				}
				if names := aliases[s.ID]; len(names) > 0 {
					msg += " alias=" + strings.Join(names, ",")
				}
				if s.Family != "" {
					msg += " family=" + s.Family
				}
				if s.IsBase {
					msg += " base=true"
				}
				if s.Kind != "" {
					msg += " kind=" + s.Kind
				}
				if s.Outcome != "" {
					msg += " outcome=" + s.Outcome
				}
				if s.Cwd != "" {
					cwd := s.Cwd
					if compact {
						cwd = runner.ShortenHome(cwd)
					}
					msg += " cwd=" + cwd
				}
				if s.ParentSessionID != "" {
					msg += " parent=" + s.ParentSessionID
				}
				if s.ForkedFrom != "" {
					msg += " forked_from=" + s.ForkedFrom
				}
				if s.WakeupCount > 0 {
					msg += fmt.Sprintf(" wakeups=%d", s.WakeupCount)
				}
				if s.CompactionCount > 0 {
					msg += fmt.Sprintf(" compactions=%d", s.CompactionCount)
				}
				if s.Summary != "" {
					msg += " " + formatFindSnippet("summary", s.Summary, listFull, snippetRunes(compact))
				}
				r.Note(s.ID, msg)
			}
			render := func(shown int, notice string) *runner.Report {
				out := opts.report(opts.out)
				out.Findings = r.Findings[:shown:shown]
				if notice != "" {
					out.Warning("truncated", notice)
				}
				return out
			}
			shown := len(sessions)
			if compact {
				notice := func(n int) string {
					if n < total {
						return truncationMessage(n, total, "sessions")
					}
					return ""
				}
				shown, err = runner.FitRows(shown, func(n int) (bool, error) { return render(n, notice(n)).FitsDefaultOutput() })
				if err != nil {
					return opts.fail("sessions", err.Error())
				}
				truncatedMsg = notice(shown)
			}
			return render(shown, truncatedMsg).Flush()
		},
	}
	listCmd.Flags().StringVar(&fHarness, "harness", "", "filter by harness")
	listCmd.Flags().StringVar(&fHost, "host", "", "filter by host")
	listCmd.Flags().StringVar(&fKind, "kind", "", "filter by session kind")
	listCmd.Flags().StringVar(&fOutcome, "outcome", "", "filter by outcome")
	listCmd.Flags().StringVar(&fRuntime, "runtime-state", "", "filter by live runtime state")
	listCmd.Flags().StringVar(&fCache, "cache-state", "", "filter by derived cache state")
	listCmd.Flags().StringVar(&fCwd, "cwd", "", "filter by workspace folder")
	listCmd.Flags().StringVar(&fParent, "parent", "", "filter by parent session id")
	listCmd.Flags().IntVar(&listLimit, "limit", runner.DefaultListLimit, "maximum sessions to return (0 for unlimited)")
	listCmd.Flags().BoolVar(&listFull, "full", false, "return all matching sessions without truncation")
	listCmd.Flags().BoolVar(&listJSON, "json", false, "emit sessions as a JSON array")
	listCmd.Flags().BoolVar(&listRefresh, "refresh", false, "fetch session aliases from remote hosts over SSH before listing")

	var scanHome string
	scanCmd := &cobra.Command{
		Use:   "scan",
		Short: "Scan harness transcript directories for unindexed sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			host, _ := os.Hostname()
			count, err := runner.ScanAndIndexSessions(cmd.Context(), store, scanHome, opts.namespace, host, time.Now())
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			r := opts.report(opts.out)
			r.Note("scan", fmt.Sprintf("indexed=%d", count))
			return r.Flush()
		},
	}
	scanCmd.Flags().StringVar(&scanHome, "home", "", "home directory to scan")

	var findLimit int
	var findFull bool
	findCmd := &cobra.Command{
		Use:   "find <query>",
		Short: "Full-text search indexed sessions with zero model tokens",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			if findLimit < 0 {
				return opts.fail("sessions", fmt.Sprintf("invalid --limit %d: must not be negative", findLimit))
			}
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			sessions, total, err := store.SearchSessionsFTSBounded(cmd.Context(), query, findLimit, findFull)
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			now := time.Now()
			compact := !findFull && !cmd.Flags().Changed("limit")
			localHost, err := os.Hostname()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			render := func(shown int) *runner.Report {
				r := opts.report(opts.out)
				for _, s := range sessions[:shown] {
					msg := "harness=" + s.Harness
					if !compact || s.Host != "" && s.Host != localHost {
						msg += " host=" + s.Host
					}
					msg += fmt.Sprintf(" runtime_state=%s cache_state=%s", runner.EffectiveRuntimeState(s), runner.DeriveCacheState(s, cfg, now))
					if s.Outcome != "" {
						msg += " outcome=" + s.Outcome
					}
					if s.Summary != "" {
						msg += " " + formatFindSnippet("summary", s.Summary, findFull, snippetRunes(compact))
					} else if s.FirstPrompt != "" {
						msg += " " + formatFindSnippet("first_prompt", s.FirstPrompt, findFull, snippetRunes(compact))
					}
					r.Note(s.ID, msg)
				}
				if shown < total {
					r.Warning("truncated", truncationMessage(shown, total, "sessions"))
				}
				return r
			}
			shown := len(sessions)
			if compact {
				shown, err = runner.FitRows(shown, func(n int) (bool, error) { return render(n).FitsDefaultOutput() })
				if err != nil {
					return opts.fail("sessions", err.Error())
				}
			}
			return render(shown).Flush()
		},
	}
	findCmd.Flags().IntVar(&findLimit, "limit", runner.DefaultListLimit, "maximum sessions to return (0 for unlimited)")
	findCmd.Flags().BoolVar(&findFull, "full", false, "return all matching sessions without truncation")

	showCmd := &cobra.Command{
		Use:   "show <session>",
		Short: "Show detailed catalog record for a session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			s, err := runner.FindSession(cmd.Context(), store, cfg, nil, id)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, runner.MissingSessionMessage(id, "session not found"))
				}
				return opts.fail(id, err.Error())
			}
			if handled, err := opts.inspectOnOwningHost(cmd.Context(), store, cfg, s, []string{"sessions", "show", s.ID}); handled {
				return err
			}
			now := time.Now()
			view := runner.ViewSession(cmd.Context(), store, s, now)
			s.Summary = runner.ActivitySummary(cmd.Context(), s, view.Transcript)
			lastActionAt := ""
			if view.LastActionAt > 0 {
				lastActionAt = time.Unix(view.LastActionAt, 0).UTC().Format(time.RFC3339)
			}
			aliases, err := store.SessionAliasNames(cmd.Context(), s.ID)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			row := runner.SessionToCatalogRow(s)
			row.State = view.State
			payload := struct {
				runner.CatalogRow
				StartedAt         string   `json:"started_at,omitempty"`
				Aliases           []string `json:"aliases,omitempty"`
				LastAction        string   `json:"last_action,omitempty"`
				LastActionAt      string   `json:"last_action_at,omitempty"`
				DerivedCacheState string   `json:"cache_state"`
				LiveRuntimeState  string   `json:"live_runtime_state"`
			}{
				CatalogRow:        row,
				StartedAt:         formatStartedAt(row.StartedAt),
				Aliases:           aliases,
				LastAction:        view.LastAction,
				LastActionAt:      lastActionAt,
				DerivedCacheState: runner.DeriveCacheState(s, cfg, now),
				LiveRuntimeState:  runner.EffectiveRuntimeState(s),
			}
			encoded, err := json.MarshalIndent(payload, "", "  ")
			if err != nil {
				return opts.fail(id, err.Error())
			}
			_, err = fmt.Fprintln(opts.out, string(encoded))
			return err
		},
	}

	var tailTurns int
	tailCmd := &cobra.Command{
		Use:   "tail <session>",
		Short: "Read the last user and assistant turns of a session, redacted and bounded",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			defer store.Close()
			text, err := runner.TailSession(cmd.Context(), store, cfg, nil, id, tailTurns)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			_, err = fmt.Fprintln(opts.out, text)
			return err
		},
	}
	tailCmd.Flags().IntVar(&tailTurns, "turns", runner.DefaultTailTurns, "number of most recent turns to read")

	var bgSummarize bool
	var summarizeTrigger string
	summarizeCmd := &cobra.Command{
		Use:   "summarize <session>",
		Short: "Summarize a session incrementally from its stored transcript offset",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, dbPath, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			if id, err = store.ResolveAlias(cmd.Context(), id); err != nil {
				_ = store.Close()
				return opts.fail(args[0], err.Error())
			}
			if bgSummarize {
				_ = store.Close()
				if err := runner.SpawnBackgroundSummarize("", dbPath, id, summarizeTrigger); err != nil {
					return opts.fail(id, err.Error())
				}
				r := opts.report(opts.out)
				r.Note(id, "summarization=queued")
				return r.Flush()
			}
			defer store.Close()
			updated, _, err := runner.SummarizeSession(cmd.Context(), store, cfg, nil, id, runner.SummarizeOptions{
				DBPath:     dbPath,
				Trigger:    summarizeTrigger,
				Now:        time.Now(),
				WakeRunner: runner.ExecResumeRunner{},
			})
			if err != nil {
				return opts.fail(id, err.Error())
			}
			r := opts.report(opts.out)
			r.Note(id, fmt.Sprintf("outcome=%s offset=%d summary=%q", updated.Outcome, updated.SummaryOffset, updated.Summary))
			return r.Flush()
		},
	}
	summarizeCmd.Flags().BoolVar(&bgSummarize, "background", false, "spawn detached background summarization and exit immediately")
	summarizeCmd.Flags().StringVar(&summarizeTrigger, "trigger", "manual", "summarization trigger (manual, stop, compaction, exit, idle)")

	var retryMsg, retryModel, retryEffort string
	var retryPrint bool
	retryCmd := &cobra.Command{
		Use:   "retry <session>",
		Short: "Smart retry: resume when warm, or start fresh with summary when cold/bloated/stuck",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail(id, err.Error())
			}
			if id, err = store.ResolveAlias(cmd.Context(), id); err != nil {
				_ = store.Close()
				return opts.fail(args[0], err.Error())
			}
			sess, err := store.GetSession(cmd.Context(), id)
			_ = store.Close()
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return opts.fail(id, runner.MissingSessionMessage(id, "session not found"))
				}
				return opts.fail(id, err.Error())
			}
			if retryModel != "" {
				sess.Model = retryModel
			}
			dec, err := runner.DecideRetry(sess, cfg, retryMsg, retryEffort, time.Now())
			if err != nil {
				return opts.fail(id, err.Error())
			}
			launchAccount := ""
			if dec.Mode == runner.RetryModeFreshWithSummary && sess.Model == "" {
				launch, err := opts.selectLaunch(cmd.Context(), sess.Harness, runner.TierCheap)
				if err != nil {
					return opts.fail(id, err.Error())
				}
				dec.Command.Env = append(dec.Command.Env, launch.Env...)
				launchAccount = launch.Account
			}
			if retryPrint {
				r := opts.report(opts.out)
				r.Note(id, fmt.Sprintf("mode=%s cache_state=%s reason=%q command=%q", dec.Mode, dec.CacheState, dec.Reason, dec.Command.Format()))
				return r.Flush()
			}
			accountEnv, err := runner.AccountEnv(cmd.Context(), cfg, launchAccount)
			if err != nil {
				return opts.fail(id, err.Error())
			}
			execCmd := exec.CommandContext(cmd.Context(), dec.Command.Args[0], dec.Command.Args[1:]...)
			execCmd.Env = slices.Concat(os.Environ(), accountEnv, dec.Command.Env)
			if err := dec.Command.PrepareLeanAgent(execCmd.Environ()); err != nil {
				return opts.fail(id, err.Error())
			}
			execCmd.Stdin = os.Stdin
			execCmd.Stdout = opts.out
			execCmd.Stderr = opts.errOut
			if err := execCmd.Run(); err != nil {
				return opts.fail(id, err.Error())
			}
			return nil
		},
	}
	retryCmd.Flags().StringVar(&retryMsg, "message", "", "follow-up prompt")
	retryCmd.Flags().StringVar(&retryModel, "model", "", "model name (default: the session model, else the [tiers.cheap] model; else a resume uses the harness CLI default and a fresh session fails)")
	retryCmd.Flags().StringVar(&retryEffort, "effort", "", "reasoning effort (low, medium, high)")
	retryCmd.Flags().BoolVar(&retryPrint, "print", false, "print retry decision and command without running")

	var exportSince, exportID string
	var exportAliases, importAliasesOnly bool
	exportCmd := &cobra.Command{
		Use:   "export",
		Short: "Export redacted compact session catalog rows as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			ns := ""
			if cmd.Flags().Changed("namespace") {
				ns = opts.namespace
			}
			var since int64
			if exportSince != "" {
				if since, err = parseSince(exportSince); err != nil {
					return opts.fail("sessions", err.Error())
				}
			}
			var rows []runner.CatalogRow
			if exportAliases {
				rows, err = store.ExportAliasRows(cmd.Context(), since)
			} else {
				rows, err = store.ExportCatalogRows(cmd.Context(), ns, since)
			}
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			if exportID != "" {
				if exportID, err = store.ResolveAlias(cmd.Context(), exportID); err != nil {
					return opts.fail("sessions", err.Error())
				}
				if rows, err = ownedRows(rows, exportID); err != nil {
					return opts.fail(exportID, err.Error())
				}
			}
			encoded, err := json.Marshal(rows)
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			_, err = fmt.Fprintln(opts.out, string(encoded))
			return err
		},
	}

	exportCmd.Flags().StringVar(&exportSince, "since", "", "only rows updated at or after this time (RFC 3339 or Unix seconds)")
	exportCmd.Flags().StringVar(&exportID, "id", "", "only this session, if this machine owns it")

	exportCmd.Flags().BoolVar(&exportAliases, "aliases", false, "only routing fields and alias records of sessions that have or had an alias")

	importCmd := &cobra.Command{
		Use:   "import",
		Short: "Import redacted compact session catalog rows from stdin JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := io.ReadAll(os.Stdin)
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			var rows []runner.CatalogRow
			if err := json.Unmarshal(data, &rows); err != nil {
				return opts.fail("sessions", err.Error())
			}
			_, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			importRows := store.ImportCatalogRows
			if importAliasesOnly {
				importRows = store.MergeAliasRows
			}
			count, err := importRows(cmd.Context(), rows)
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			r := opts.report(opts.out)
			r.Note("import", fmt.Sprintf("imported=%d", count))
			return r.Flush()
		},
	}

	importCmd.Flags().BoolVar(&importAliasesOnly, "aliases", false, "apply aliases, adding only sessions this machine does not have")

	var syncPush, syncPull bool
	syncCmd := &cobra.Command{
		Use:   "sync <host>",
		Short: "Sync compact session catalog rows with a configured SSH host without transcripts or secrets",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			hostName := args[0]
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("sessions", err.Error())
			}
			defer store.Close()
			hostCfg, ok := cfg.Hosts[hostName]
			if !ok || hostCfg.SSH == "" {
				return opts.fail(hostName, fmt.Sprintf("host %q is not configured with ssh", hostName))
			}
			if !syncPush && !syncPull {
				syncPush = true
				syncPull = true
			}
			pushed, pulled, err := runner.SyncCatalogWithHost(cmd.Context(), store, nil, hostCfg, syncPush, syncPull)
			if err != nil {
				return opts.fail(hostName, err.Error())
			}
			if err := runner.LearnHostName(cmd.Context(), store, nil, hostCfg); err != nil {
				fmt.Fprintf(opts.errOut, "rel: hostname not cached: %v\n", err)
			}
			r := opts.report(opts.out)
			r.Note(hostName, fmt.Sprintf("pushed=%d pulled=%d", pushed, pulled))
			return r.Flush()
		},
	}
	syncCmd.Flags().BoolVar(&syncPush, "push", false, "push local catalog rows to remote host")
	syncCmd.Flags().BoolVar(&syncPull, "pull", false, "pull remote catalog rows into local store")

	sc.AddCommand(listCmd, scanCmd, findCmd, showCmd, tailCmd, summarizeCmd, retryCmd, exportCmd, importCmd, syncCmd)
	sc.AddCommand(sessionOpenCmd(opts), sessionAliasCmd(opts))
	sc.AddCommand(sessionLifecycleCmds(opts)...)
	return sc
}

func parseSince(value string) (int64, error) {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		return seconds, nil
	}
	stamp, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return 0, fmt.Errorf("invalid --since: got %q, want RFC 3339 or Unix seconds", value)
	}
	seconds := stamp.Unix()
	if stamp.Nanosecond() > 0 {
		seconds++
	}
	return seconds, nil
}

func applyListLimit[T any](items []T, limit int, full bool, label string) ([]T, string, error) {
	if limit < 0 {
		return nil, "", fmt.Errorf("invalid --limit %d: must not be negative", limit)
	}
	if full || limit == 0 || len(items) <= limit {
		return items, "", nil
	}
	return items[:limit], truncationMessage(limit, len(items), label), nil
}

func formatStartedAt(unix int64) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

func truncationMessage(shown, total int, label string) string {
	return fmt.Sprintf("showing %d of %d %s; pass --limit %d or --full for more", shown, total, label, total)
}

func compactCatalogRow(row *runner.CatalogRow, localHost string) {
	if row.Namespace == runner.DefaultNamespace {
		row.Namespace = ""
	}
	if row.Host == localHost {
		row.Host = ""
	}
	row.Cwd = runner.ShortenHome(row.Cwd)
	row.Summary, _ = runner.TruncateRunes(row.Summary, runner.ListPreviewRunes)
	row.FirstPrompt, _ = runner.TruncateRunes(row.FirstPrompt, runner.ListPreviewRunes)
	row.Pointers = nil
}

func fitJSONRows[T any](errOut io.Writer, rows []T, total int, label string) ([]T, error) {
	shown, err := runner.FitRows(len(rows), func(n int) (bool, error) {
		var buf bytes.Buffer
		err := writeJSON(&buf, rows[:n])
		return buf.Len() <= runner.DefaultOutputMaxBytes, err
	})
	if err != nil {
		return nil, err
	}
	if shown < total {
		if _, err := fmt.Fprintln(errOut, truncationMessage(shown, total, label)); err != nil {
			return nil, err
		}
	}
	return rows[:shown], nil
}

func snippetRunes(compact bool) int {
	if compact {
		return runner.ListPreviewRunes
	}
	return runner.SessionSnippetPreviewRunes
}

func formatFindSnippet(field, text string, full bool, limit int) string {
	if full {
		return fmt.Sprintf("%s=%q", field, text)
	}
	preview, truncated := runner.TruncateRunes(text, limit)
	if !truncated {
		return fmt.Sprintf("%s=%q", field, text)
	}
	return fmt.Sprintf("%s=%q %s_truncated=true", field, preview, field)
}

func ownedRows(rows []runner.CatalogRow, id string) ([]runner.CatalogRow, error) {
	host, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	owned := []runner.CatalogRow{}
	for _, row := range rows {
		if row.ID == id && (row.Host == "" || row.Host == host) {
			owned = append(owned, row)
		}
	}
	return owned, nil
}
