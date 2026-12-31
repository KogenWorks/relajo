package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

func formatIntPtr(p *int64) string {
	if p == nil {
		return "unset"
	}
	return fmt.Sprintf("%d", *p)
}

func formatCostPtr(p *float64) string {
	if p == nil {
		return "unset"
	}
	return fmt.Sprintf("$%.6f", *p)
}

func formatUsageLine(u runner.TokenUsage) string {
	return fmt.Sprintf("input=%s output=%s cache_read=%s cache_write=%s reasoning=%s cost=%s",
		formatIntPtr(u.InputTokens),
		formatIntPtr(u.OutputTokens),
		formatIntPtr(u.CacheReadTokens),
		formatIntPtr(u.CacheWriteTokens),
		formatIntPtr(u.ReasoningTokens),
		formatCostPtr(u.CostUSD),
	)
}

func statsCmd(opts *appOpts) *cobra.Command {
	var sinceStr, tierFilter, harnessFilter string
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Report local token usage, cache totals, compactions, and guardrail blocks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("stats", err.Error())
			}
			defer store.Close()

			now := time.Now()
			if sinceStr == "" {
				days := cfg.EventRetentionDays
				if days <= 0 {
					days = runner.DefaultEventRetentionDays
				}
				sinceStr = fmt.Sprintf("%dd", days)
			}
			sinceUnix, err := runner.ParseWindowSince(sinceStr, now)
			if err != nil {
				return opts.fail("stats", err.Error())
			}
			q := runner.StatsQuery{
				Harness:   harnessFilter,
				Tier:      tierFilter,
				SinceUnix: sinceUnix,
				UntilUnix: now.Unix(),
			}
			if cmd.Flags().Changed("namespace") {
				q.Namespace = opts.namespace
			}
			rep, err := store.ComputeStats(cmd.Context(), q)
			if err != nil {
				return opts.fail("stats", err.Error())
			}
			if opts.jsonl {
				enc := json.NewEncoder(opts.out)
				enc.SetEscapeHTML(false)
				if err := enc.Encode(rep); err != nil {
					return err
				}
				for _, group := range [][]runner.StatsBucket{rep.ByTier, rep.ByHarness, rep.ByNamespace} {
					for _, b := range group {
						if err := enc.Encode(b); err != nil {
							return err
						}
					}
				}
				return nil
			}

			var out strings.Builder
			windowLabel := "all"
			if rep.WindowStart > 0 {
				windowLabel = time.Unix(rep.WindowStart, 0).UTC().Format(time.RFC3339) + " .. " + time.Unix(rep.WindowEnd, 0).UTC().Format(time.RFC3339)
			}
			fmt.Fprintf(&out, "Window: %s\n", windowLabel)
			fmt.Fprintf(&out, "Sessions: %d  Jobs: %d\n", rep.Sessions, rep.Jobs)
			fmt.Fprintf(&out, "Totals: %s\n", formatUsageLine(rep.Usage))
			fmt.Fprintf(&out, "Compactions: %d  Guard blocks: %d  Guard overrides: %d\n", rep.Compactions, rep.GuardBlocks, rep.GuardOverrides)
			if len(rep.EventsByKind) > 0 {
				keys := make([]string, 0, len(rep.EventsByKind))
				for k := range rep.EventsByKind {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				parts := make([]string, 0, len(keys))
				for _, k := range keys {
					parts = append(parts, fmt.Sprintf("%s=%d", k, rep.EventsByKind[k]))
				}
				fmt.Fprintf(&out, "Events: %s\n", strings.Join(parts, " "))
			}
			writeBuckets := func(title string, buckets []runner.StatsBucket) {
				if len(buckets) == 0 {
					return
				}
				fmt.Fprintf(&out, "\nBy %s:\n", title)
				for _, b := range buckets {
					fmt.Fprintf(&out, "  %s: sessions=%d jobs=%d %s\n", b.Key, b.Sessions, b.Jobs, formatUsageLine(b.Usage))
				}
			}
			writeBuckets("tier", rep.ByTier)
			writeBuckets("harness", rep.ByHarness)
			writeBuckets("namespace", rep.ByNamespace)
			_, err = fmt.Fprint(opts.out, out.String())
			return err
		},
	}
	cmd.Flags().StringVar(&sinceStr, "since", "", "window start (duration like 24h, 7d, 30d, RFC3339 timestamp, or all)")
	cmd.Flags().StringVar(&tierFilter, "tier", "", "filter by job tier")
	cmd.Flags().StringVar(&harnessFilter, "harness", "", "filter by harness")

	var pruneDays int
	var pruneOlderThan string
	pruneCmd := &cobra.Command{
		Use:   "prune",
		Short: "Prune expired operational events honoring retention while preserving session summaries",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("stats", err.Error())
			}
			defer store.Close()

			now := time.Now()
			var cutoffUnix int64
			switch {
			case cmd.Flags().Changed("older-than"):
				cutoffUnix, err = runner.ParseWindowSince(pruneOlderThan, now)
				if err != nil {
					return opts.fail("stats", err.Error())
				}
			case cmd.Flags().Changed("days"):
				if pruneDays < 0 {
					return opts.fail("stats", fmt.Sprintf("days must be non-negative, got %d", pruneDays))
				}
				cutoffUnix = now.Add(-time.Duration(pruneDays) * 24 * time.Hour).Unix()
			default:
				days := cfg.EventRetentionDays
				if days <= 0 {
					days = runner.DefaultEventRetentionDays
				}
				cutoffUnix = now.Add(-time.Duration(days) * 24 * time.Hour).Unix()
			}
			deleted, err := store.PruneEvents(cmd.Context(), cutoffUnix)
			if err != nil {
				return opts.fail("stats", err.Error())
			}
			r := opts.report(opts.out)
			r.Note("prune", fmt.Sprintf("pruned=%d before=%s", deleted, time.Unix(cutoffUnix, 0).UTC().Format(time.RFC3339)))
			return r.Flush()
		},
	}
	pruneCmd.Flags().IntVar(&pruneDays, "days", 0, "override retention in days")
	pruneCmd.Flags().StringVar(&pruneOlderThan, "older-than", "", "override retention window (e.g. 24h, 7d, 30d, RFC3339)")

	cmd.AddCommand(pruneCmd)
	return cmd
}
