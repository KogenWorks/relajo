package runner

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultUsagePollInterval = 5 * time.Minute
	StaleUsageAge            = 2 * DefaultUsagePollInterval
	AgyGroupGemini           = "Gemini Models"
	AgyGroupClaudeGPT        = "Claude and GPT models"
)

const (
	ExpiringMinRemaining = 0.02
	expiringWithin       = 24 * time.Hour
	shortWindow          = 5 * time.Hour
	weeklyWindow         = 7 * 24 * time.Hour
	fractionTolerance    = 1e-9
)

const (
	ReasonEarliestReset = "earliest weekly reset"
	ReasonTieBreak      = "tie-break by preference order"
	ReasonMissingReset  = "fallback on missing reset timestamp"
)

type UsageReading struct {
	Account           string
	Harness           string
	WindowName        string
	RemainingFraction float64
	ResetAt           int64
	ReadAt            int64
}

type AccountDecision struct {
	Account       AccountConfig
	Selected      bool
	Reason        string
	WaitReason    string
	EarliestReset int64
	WeeklyReset   int64
}

type AgyUsageRunner interface {
	RunAgyUsage(ctx context.Context) ([]byte, error)
}

type ExecAgyUsageRunner struct{}

func (ExecAgyUsageRunner) RunAgyUsage(ctx context.Context) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "agy", "usage", "--json")
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

func clampFraction(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

func parseResetTime(raw any) int64 {
	switch v := raw.(type) {
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return 0
		}
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			return t.Unix()
		}
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t.Unix()
		}
		return 0
	case float64:
		if v <= 0 {
			return 0
		}
		if v > 1e12 {
			return int64(v / 1000)
		}
		return int64(v)
	case int64:
		if v <= 0 {
			return 0
		}
		if v > 1e12 {
			return v / 1000
		}
		return v
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return parseResetTime(n)
		}
		if f, err := v.Float64(); err == nil {
			return parseResetTime(f)
		}
		return 0
	default:
		return 0
	}
}

func ParseAgyUsage(account string, data []byte, readAt time.Time) ([]UsageReading, error) {
	var envelope struct {
		Command struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         any     `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	ts := readAt.Unix()
	var out []UsageReading
	for _, g := range envelope.Command.Data.Groups {
		for _, b := range g.Buckets {
			win := strings.TrimSpace(b.Window)
			if win == "" {
				continue
			}
			if g.Name != "" {
				win = g.Name + ":" + win
			}
			out = append(out, UsageReading{
				Account:           account,
				Harness:           HarnessAgy,
				WindowName:        win,
				RemainingFraction: clampFraction(b.RemainingFraction),
				ResetAt:           parseResetTime(b.ResetTime),
				ReadAt:            ts,
			})
		}
	}
	return out, nil
}

func codexWindowName(fallback string, windowMinutes int) string {
	switch windowMinutes {
	case 300:
		return "5h"
	case 10080:
		return "weekly"
	default:
		if windowMinutes > 0 {
			return fmt.Sprintf("%dm", windowMinutes)
		}
		return fallback
	}
}

type codexRateWindow struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes int      `json:"window_minutes"`
	ResetsAt      any      `json:"resets_at"`
}

type codexRateLimits struct {
	Primary   *codexRateWindow `json:"primary"`
	Secondary *codexRateWindow `json:"secondary"`
}

func parseCodexRateLimitsObject(account string, rl *codexRateLimits, readAt time.Time) []UsageReading {
	if rl == nil {
		return nil
	}
	ts := readAt.Unix()
	var out []UsageReading
	for _, item := range []struct {
		name string
		w    *codexRateWindow
	}{
		{"primary", rl.Primary},
		{"secondary", rl.Secondary},
	} {
		if item.w == nil || item.w.UsedPercent == nil {
			continue
		}
		rem := clampFraction(1.0 - (*item.w.UsedPercent / 100.0))
		out = append(out, UsageReading{
			Account:           account,
			Harness:           HarnessCodex,
			WindowName:        codexWindowName(item.name, item.w.WindowMinutes),
			RemainingFraction: rem,
			ResetAt:           parseResetTime(item.w.ResetsAt),
			ReadAt:            ts,
		})
	}
	return out
}

func ReadCodexUsage(account, home string) ([]UsageReading, error) {
	if home == "" {
		return nil, nil
	}
	root := filepath.Join(home, "sessions")
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}
	var newestTime time.Time
	var newest []UsageReading
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".jsonl" {
			return nil
		}
		fi, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		f, openErr := os.Open(path)
		if openErr != nil {
			return nil
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
		for scanner.Scan() {
			line := scanner.Bytes()
			if !strings.Contains(string(line), "rate_limits") {
				continue
			}
			var entry struct {
				Timestamp  any              `json:"timestamp"`
				RateLimits *codexRateLimits `json:"rate_limits"`
				Payload    *struct {
					RateLimits *codexRateLimits `json:"rate_limits"`
				} `json:"payload"`
			}
			if err := json.Unmarshal(line, &entry); err != nil {
				continue
			}
			rl := entry.RateLimits
			if rl == nil && entry.Payload != nil {
				rl = entry.Payload.RateLimits
			}
			if rl == nil {
				continue
			}
			ts := parseTimestamp(entry.Timestamp)
			if ts.IsZero() {
				ts = fi.ModTime()
			}
			readings := parseCodexRateLimitsObject(account, rl, ts)
			if len(readings) == 0 {
				continue
			}
			if newestTime.IsZero() || !ts.Before(newestTime) {
				newestTime = ts
				newest = readings
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return newest, nil
}

func ParseClaudeRateLimitEvent(account, line string, readAt time.Time) ([]UsageReading, bool) {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "rate_limit_event") {
		return nil, false
	}
	type claudeWindow struct {
		Utilization *float64 `json:"utilization"`
		ResetsAt    any      `json:"resetsAt"`
	}
	var ev struct {
		Type           string                  `json:"type"`
		UnifiedWindows map[string]claudeWindow `json:"unifiedWindows"`
		RateLimitInfo  *struct {
			UnifiedWindows map[string]claudeWindow `json:"unifiedWindows"`
		} `json:"rate_limit_info"`
	}
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return nil, false
	}
	if ev.Type != "rate_limit_event" {
		return nil, false
	}
	windows := ev.UnifiedWindows
	if len(windows) == 0 && ev.RateLimitInfo != nil {
		windows = ev.RateLimitInfo.UnifiedWindows
	}
	if len(windows) == 0 {
		return nil, false
	}
	keys := make([]string, 0, len(windows))
	for k := range windows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ts := readAt.Unix()
	var out []UsageReading
	for _, k := range keys {
		w := windows[k]
		if w.Utilization == nil {
			continue
		}
		u := *w.Utilization
		if u > 1 {
			u = u / 100.0
		}
		out = append(out, UsageReading{
			Account:           account,
			Harness:           HarnessClaude,
			WindowName:        k,
			RemainingFraction: clampFraction(1.0 - u),
			ResetAt:           parseResetTime(w.ResetsAt),
			ReadAt:            ts,
		})
	}
	return out, len(out) > 0
}

func AgyModelGroup(model string) string {
	m := strings.ToLower(model)
	if strings.Contains(m, "gemini") {
		return AgyGroupGemini
	}
	if strings.Contains(m, "claude") || strings.Contains(m, "gpt") {
		return AgyGroupClaudeGPT
	}
	return ""
}

func EffectiveRemaining(r UsageReading, now time.Time) float64 {
	if r.ResetAt > 0 && !now.Before(time.Unix(r.ResetAt, 0)) {
		return 1.0
	}
	return r.RemainingFraction
}

func isUsableReading(r UsageReading, now time.Time) bool {
	if r.ResetAt <= 0 || !now.Before(time.Unix(r.ResetAt, 0)) {
		return false
	}
	if r.ReadAt > 0 && now.Sub(time.Unix(r.ReadAt, 0)) > StaleUsageAge {
		return false
	}
	return true
}

func taperedFloor(minRem float64, timeLeft time.Duration) float64 {
	if minRem <= ExpiringMinRemaining || timeLeft >= expiringWithin {
		return minRem
	}
	if timeLeft <= 0 {
		return ExpiringMinRemaining
	}
	return ExpiringMinRemaining + (minRem-ExpiringMinRemaining)*(float64(timeLeft)/float64(expiringWithin))
}

func windowDuration(windowName string) time.Duration {
	name := windowName[strings.LastIndex(windowName, ":")+1:]
	switch {
	case name == "weekly" || strings.HasPrefix(name, "seven_day"):
		return weeklyWindow
	case name == "5h" || name == "five_hour":
		return shortWindow
	}
	if minutes, ok := strings.CutSuffix(name, "m"); ok {
		if n, err := strconv.Atoi(minutes); err == nil {
			return time.Duration(n) * time.Minute
		}
	}
	return 0
}

func longestWindow(readings []UsageReading) time.Duration {
	longest := shortWindow
	for _, r := range readings {
		longest = max(longest, windowDuration(r.WindowName))
	}
	return longest
}

func SelectAccount(cfg Config, harness, model string, readings []UsageReading, now time.Time) AccountDecision {
	accounts := OrderedAccounts(cfg, harness)
	if len(accounts) == 0 {
		return AccountDecision{
			Selected:   false,
			WaitReason: fmt.Sprintf("no %s account configured", harness),
		}
	}
	minRem := EffectiveMinRemaining(cfg)
	byAccount := map[string][]UsageReading{}
	for _, r := range readings {
		if r.Harness != "" && r.Harness != harness {
			continue
		}
		if !isUsableReading(r, now) {
			continue
		}
		byAccount[r.Account] = append(byAccount[r.Account], r)
	}
	agyGroup := ""
	if harness == HarnessAgy {
		agyGroup = AgyModelGroup(model)
	}
	nowUnix := now.Unix()
	var earliestFuture int64
	var earliestAny int64
	var best AccountDecision
	var bestReset int64
	tied := false
	for _, acct := range accounts {
		var acctReadings []UsageReading
		for _, r := range byAccount[acct.Name] {
			if agyGroup == "" || strings.HasPrefix(r.WindowName, agyGroup+":") {
				acctReadings = append(acctReadings, r)
			}
		}
		longest := longestWindow(acctReadings)
		var reset int64
		blocked := false
		for _, r := range acctReadings {
			floor := minRem
			under := EffectiveRemaining(r, now) < floor
			if longest > shortWindow && windowDuration(r.WindowName) == longest && r.ResetAt > nowUnix {
				if reset == 0 || r.ResetAt < reset {
					reset = r.ResetAt
				}
				timeLeft := time.Duration(r.ResetAt-nowUnix) * time.Second
				if timeLeft <= expiringWithin {
					floor = taperedFloor(minRem, timeLeft)
					under = r.RemainingFraction <= floor+fractionTolerance
				}
			}
			if under {
				blocked = true
				if r.ResetAt > nowUnix {
					if earliestFuture == 0 || r.ResetAt < earliestFuture {
						earliestFuture = r.ResetAt
					}
				} else if r.ResetAt > 0 {
					if earliestAny == 0 || r.ResetAt < earliestAny {
						earliestAny = r.ResetAt
					}
				}
			}
		}
		switch {
		case blocked:
		case len(accounts) == 1:
			return AccountDecision{Account: acct, Selected: true, WeeklyReset: reset}
		case !best.Selected || reset > 0 && (bestReset == 0 || reset < bestReset):
			best = AccountDecision{Account: acct, Selected: true, WeeklyReset: reset}
			bestReset = reset
			tied = false
		case reset == bestReset:
			tied = true
		}
	}
	if best.Selected {
		switch {
		case bestReset == 0:
			best.Reason = ReasonMissingReset + "; preference order"
		case tied:
			best.Reason = ReasonTieBreak + "; weekly reset " + time.Unix(bestReset, 0).UTC().Format(time.RFC3339)
		default:
			best.Reason = ReasonEarliestReset + " " + time.Unix(bestReset, 0).UTC().Format(time.RFC3339)
		}
		return best
	}
	earliest := earliestFuture
	if earliest == 0 {
		earliest = earliestAny
	}
	var reason string
	if earliest > 0 {
		reason = fmt.Sprintf("all %s accounts below min_remaining=%.2f; earliest reset %s", harness, minRem, time.Unix(earliest, 0).UTC().Format(time.RFC3339))
	} else {
		reason = fmt.Sprintf("all %s accounts below min_remaining=%.2f; reset unknown", harness, minRem)
	}
	return AccountDecision{
		Selected:      false,
		WaitReason:    reason,
		EarliestReset: earliest,
	}
}

func JobHarnessAndModel(j Job, cfg Config) (string, string) {
	for i := 0; i < len(j.Command)-2; i++ {
		if j.Command[i] == "sessions" && j.Command[i+1] == "start" && ValidHarness(j.Command[i+2]) {
			harness := j.Command[i+2]
			model := extractModelFlag(j.Command[i+3:])
			if model == "" && j.Tier != "" {
				if t, ok := cfg.Tiers[j.Tier]; ok && t.Model != "" {
					model = t.Model
				}
			}
			return harness, model
		}
	}
	if j.Tier != "" {
		if t, ok := cfg.Tiers[j.Tier]; ok && ValidHarness(t.Harness) {
			return t.Harness, t.Model
		}
	}
	if len(j.Command) > 0 {
		base := filepath.Base(j.Command[0])
		if ValidHarness(base) {
			return base, extractModelFlag(j.Command[1:])
		}
	}
	return "", ""
}

func extractModelFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if a == "--model" && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(a, "--model=") {
			return strings.TrimPrefix(a, "--model=")
		}
	}
	return ""
}

func (s *Store) RecordUsageReading(ctx context.Context, r UsageReading) error {
	if r.Account == "" || r.WindowName == "" {
		return errors.New("account and window name are required")
	}
	if r.ReadAt == 0 {
		r.ReadAt = s.nowUnix()
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO usage_readings (account, harness, window_name, remaining_fraction, reset_at, read_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(account, window_name) DO UPDATE SET
			harness = excluded.harness,
			remaining_fraction = excluded.remaining_fraction,
			reset_at = excluded.reset_at,
			read_at = excluded.read_at
		WHERE excluded.read_at >= usage_readings.read_at`,
		r.Account, r.Harness, r.WindowName, r.RemainingFraction, r.ResetAt, r.ReadAt,
	)
	return err
}

func (s *Store) recordUsageRefresh(ctx context.Context, account string, refreshErr error) error {
	if refreshErr == nil {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM usage_errors WHERE account = ?`, account)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO usage_errors (account, last_error, failed_at)
		VALUES (?, ?, ?)
		ON CONFLICT(account) DO UPDATE SET
			last_error = excluded.last_error,
			failed_at = excluded.failed_at`,
		account, refreshErr.Error(), s.nowUnix(),
	)
	return err
}

func (s *Store) ListUsageErrors(ctx context.Context) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT account, last_error FROM usage_errors`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var account, lastError string
		if err := rows.Scan(&account, &lastError); err != nil {
			return nil, err
		}
		out[account] = lastError
	}
	return out, rows.Err()
}

func (s *Store) ListUsageReadings(ctx context.Context) ([]UsageReading, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT account, harness, window_name, remaining_fraction, reset_at, read_at
		FROM usage_readings
		ORDER BY account ASC, window_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageReading
	for rows.Next() {
		var r UsageReading
		if err := rows.Scan(&r.Account, &r.Harness, &r.WindowName, &r.RemainingFraction, &r.ResetAt, &r.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) SetJobWaitReason(ctx context.Context, id, reason string) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs SET wait_reason = ?, updated_at = ?
		WHERE id = ? AND status = ? AND wait_reason != ?`,
		reason, now, id, JobStatusQueued, reason,
	)
	return err
}

func (s *Store) claimBlocker(ctx context.Context, host string, job Job) (string, error) {
	limit, err := s.GetHostCapability(ctx, host, job.Capability)
	if errors.Is(err, sql.ErrNoRows) {
		limit, err = s.GetCapability(ctx, job.Capability)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Sprintf("capability %q is not registered on host %s", job.Capability, host), nil
	}
	if err != nil {
		return "", err
	}
	var running int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE capability = ? AND status = ? AND host = ''`,
		job.Capability, JobStatusRunning).Scan(&running); err != nil {
		return "", err
	}
	if running < limit.MaxConcurrent {
		return "", nil
	}
	return fmt.Sprintf("waiting for capacity: capability %q has %d of %d jobs running", job.Capability, running, limit.MaxConcurrent), nil
}

const queuedLocalJobsQuery = `
	SELECT ` + jobColumns + ` FROM jobs
	WHERE status = ? AND host = ''
	ORDER BY created_at ASC, rowid ASC`

func (s *Store) ListQueuedLocalJobs(ctx context.Context) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx, queuedLocalJobsQuery, JobStatusQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) ClaimJob(ctx context.Context, id string, leaseDuration time.Duration, account string) (*Job, error) {
	return s.ClaimJobForHost(ctx, id, "", leaseDuration, account)
}

func (s *Store) ClaimJobForHost(ctx context.Context, id, host string, leaseDuration time.Duration, account string) (*Job, error) {
	return s.claim(ctx, id, host, leaseDuration, account, nil)
}

func (s *Store) claimRoutedJob(ctx context.Context, routed Job, host string, leaseDuration time.Duration, account string) (*Job, error) {
	return s.claim(ctx, routed.ID, host, leaseDuration, account, &routed)
}

func (s *Store) claim(ctx context.Context, id, host string, leaseDuration time.Duration, account string, routed *Job) (*Job, error) {
	var claimed *Job
	err := s.withSQLiteRetry(ctx, func() error {
		job, err := s.claimOnce(ctx, id, host, leaseDuration, account, routed)
		if err != nil {
			return err
		}
		claimed = job
		return nil
	})
	return claimed, err
}

func (s *Store) claimOnce(ctx context.Context, id, host string, leaseDuration time.Duration, account string, routed *Job) (*Job, error) {
	now := s.nowUnix()
	leaseExpires := s.nowTime().Add(leaseDuration).Unix()
	bootID, err := BootSessionID()
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if routed != nil {
		command, err := json.Marshal(routed.Command)
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET capability = ?, command_json = ? WHERE id = ? AND status = ?`,
			routed.Capability, string(command), id, JobStatusQueued); err != nil {
			return nil, err
		}
	}
	row := tx.QueryRowContext(ctx, `
		SELECT j.id, j.namespace, j.capability, j.command_json, j.cwd, j.status,
		       j.exit_code, j.result, j.idempotent, j.parent_session_id, j.session_id, j.tier,
		       j.depth, j.warn_depth_exceeded, j.pid, j.pgid, j.proc_start_time, j.lease_expires_at,
		       j.wake_sent, j.host, j.account, j.wait_reason, j.attachments_dir, j.checks_json, j.check_status, j.check_results_json,
		       j.env_json, j.timeout_ms,
		       j.created_at, j.started_at, j.finished_at, j.updated_at
		FROM jobs j
		JOIN capabilities c ON c.name = j.capability
		  AND c.host = COALESCE((SELECT c2.host FROM capabilities c2 WHERE c2.name = j.capability AND c2.host = ?), '')
		WHERE j.id = ? AND j.status = ? AND j.host = ''
		  AND (SELECT COUNT(*) FROM jobs r WHERE r.capability = j.capability AND r.status = ? AND r.host = '') < c.max_concurrent`,
		host, id, JobStatusQueued, JobStatusRunning,
	)
	j, err := scanJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE jobs SET status = ?, account = ?, wait_reason = '', boot_id = ?, started_at = ?, lease_expires_at = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		JobStatusRunning, account, bootID, now, leaseExpires, now, j.ID, JobStatusQueued,
	)
	if err != nil {
		return nil, err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if aff == 0 {
		return nil, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	j.Status = JobStatusRunning
	j.Account = account
	j.WaitReason = ""
	j.StartedAt = sql.NullInt64{Int64: now, Valid: true}
	j.LeaseExpiresAt = sql.NullInt64{Int64: leaseExpires, Valid: true}
	return &j, nil
}
