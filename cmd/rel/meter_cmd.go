package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/KogenWorks/relajo/runner"
	"github.com/spf13/cobra"
)

type meterReading struct {
	Account    string   `json:"account"`
	Harness    string   `json:"harness"`
	Group      string   `json:"group,omitempty"`
	Window     string   `json:"window,omitempty"`
	Remaining  *float64 `json:"remaining"`
	ResetAt    string   `json:"reset_at,omitempty"`
	ReadAt     string   `json:"read_at,omitempty"`
	AgeSeconds *int64   `json:"age_seconds"`
	Stale      bool     `json:"stale"`
	LastError  string   `json:"last_error,omitempty"`
}

type meterSelection struct {
	Harness string `json:"harness"`
	Account string `json:"account"`
	Reason  string `json:"reason"`
}

type meterListing struct {
	Readings []meterReading   `json:"readings"`
	Selected []meterSelection `json:"selected"`
}

func loadMeterListing(ctx context.Context, store *runner.Store, cfg runner.Config, now time.Time) (meterListing, error) {
	listing := meterListing{Readings: []meterReading{}, Selected: []meterSelection{}}
	readings, err := store.ListUsageReadings(ctx)
	if err != nil {
		return listing, err
	}
	lastErrors, err := store.ListUsageErrors(ctx)
	if err != nil {
		return listing, err
	}
	byAccount := map[string][]runner.UsageReading{}
	for _, rd := range readings {
		byAccount[rd.Account] = append(byAccount[rd.Account], rd)
	}
	for _, acct := range runner.OrderedAccounts(cfg, "") {
		unknown := meterReading{Account: acct.Name, Harness: acct.Harness, LastError: lastErrors[acct.Name]}
		if len(byAccount[acct.Name]) == 0 {
			listing.Readings = append(listing.Readings, unknown)
			continue
		}
		for _, rd := range byAccount[acct.Name] {
			entry := unknown
			entry.Window = rd.WindowName
			if acct.Harness == runner.HarnessAgy {
				if group, window, ok := strings.Cut(rd.WindowName, ":"); ok {
					entry.Group, entry.Window = group, window
				}
			}
			remaining := runner.EffectiveRemaining(rd, now)
			entry.Remaining = &remaining
			if rd.ResetAt > 0 {
				entry.ResetAt = time.Unix(rd.ResetAt, 0).UTC().Format(time.RFC3339)
			}
			readAt := time.Unix(rd.ReadAt, 0)
			age := max(now.Sub(readAt).Truncate(time.Second), 0)
			ageSeconds := int64(age / time.Second)
			entry.ReadAt = readAt.UTC().Format(time.RFC3339)
			entry.AgeSeconds = &ageSeconds
			entry.Stale = age > runner.StaleUsageAge
			listing.Readings = append(listing.Readings, entry)
		}
	}
	for _, harness := range []string{runner.HarnessClaude, runner.HarnessCodex} {
		if decision := runner.SelectAccount(cfg, harness, "", readings, now); decision.Reason != "" {
			listing.Selected = append(listing.Selected, meterSelection{Harness: harness, Account: decision.Account.Name, Reason: decision.Reason})
		}
	}
	return listing, nil
}

func (r meterReading) text() string {
	line := "harness=" + r.Harness
	if r.Group != "" {
		line += fmt.Sprintf(" group=%q", r.Group)
	}
	if r.Window != "" {
		line += " window=" + r.Window
	}
	if r.Remaining == nil {
		line += " remaining=unknown reset=unknown age=unknown"
	} else {
		reset := r.ResetAt
		if reset == "" {
			reset = "unknown"
		}
		line += fmt.Sprintf(" remaining=%.2f reset=%s age=%s", *r.Remaining, reset, time.Duration(*r.AgeSeconds)*time.Second)
	}
	if r.Stale {
		line += " stale=true"
	}
	if r.LastError != "" {
		line += fmt.Sprintf(" last_error=%q", r.LastError)
	}
	return line
}

func meterListCmd(opts *appOpts) *cobra.Command {
	var refresh, asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List cached usage readings per account and window",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, store, err := opts.openEnv()
			if err != nil {
				return opts.fail("meter", err.Error())
			}
			defer store.Close()
			r := opts.report(opts.out)
			if refresh {
				for _, failure := range runner.RefreshUsage(cmd.Context(), store, cfg, runner.ExecAgyUsageRunner{}) {
					r.Warning(failure.Account, fmt.Sprintf("usage poll: %v", failure.Err))
				}
			}
			listing, err := loadMeterListing(cmd.Context(), store, cfg, time.Now())
			if err != nil {
				return opts.fail("meter", err.Error())
			}
			if asJSON {
				encoder := json.NewEncoder(opts.out)
				encoder.SetEscapeHTML(false)
				return encoder.Encode(listing)
			}
			for _, reading := range listing.Readings {
				r.Note(reading.Account, reading.text())
			}
			for _, selection := range listing.Selected {
				r.Note(selection.Account, fmt.Sprintf("harness=%s selected reason=%q", selection.Harness, selection.Reason))
			}
			return r.Flush()
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "read every account live and update the cache before listing")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the listing as one JSON object")
	return cmd
}
