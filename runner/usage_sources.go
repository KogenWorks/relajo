package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const usageSourceTimeout = 10 * time.Second

type usageResult struct {
	index    int
	readings []UsageReading
	err      error
}

type UsageFailure struct {
	Account string
	Err     error
}

func RefreshUsage(ctx context.Context, store *Store, cfg Config, agy AgyUsageRunner) []UsageFailure {
	accounts := OrderedAccounts(cfg, "")
	now := store.nowTime()
	results := make(chan usageResult, len(accounts))
	for i, acct := range accounts {
		go func() {
			sourceCtx, cancel := context.WithTimeout(ctx, usageSourceTimeout)
			defer cancel()
			readings, err := readAccountUsage(sourceCtx, acct, agy, now)
			results <- usageResult{index: i, readings: readings, err: err}
		}()
	}

	errs := make([]error, len(accounts))
	for range accounts {
		result := <-results
		err := result.err
		for _, r := range result.readings {
			err = errors.Join(err, store.RecordUsageReading(ctx, r))
		}
		errs[result.index] = errors.Join(err, store.recordUsageRefresh(ctx, accounts[result.index].Name, err))
	}

	var failures []UsageFailure
	for i, acct := range accounts {
		if errs[i] != nil {
			failures = append(failures, UsageFailure{Account: acct.Name, Err: errs[i]})
		}
	}
	return failures
}

func readAccountUsage(ctx context.Context, acct AccountConfig, agy AgyUsageRunner, now time.Time) ([]UsageReading, error) {
	if acct.MeterCommand != "" {
		return readMeterCommand(ctx, acct, now)
	}
	switch acct.Harness {
	case HarnessAgy:
		return readAgyUsage(ctx, acct.Name, agy, now)
	case HarnessCodex:
		return ReadCodexUsage(acct.Name, EffectiveAccountHome(acct))
	case HarnessClaude:
		return readClaudeUsage(acct.Name, acct.Home)
	default:
		return nil, nil
	}
}

func readAgyUsage(ctx context.Context, account string, agy AgyUsageRunner, now time.Time) ([]UsageReading, error) {
	data, err := agy.RunAgyUsage(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agy usage: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	readings, err := ParseAgyUsage(account, data, now)
	if err != nil {
		return nil, fmt.Errorf("agy usage output: %w", err)
	}
	return readings, nil
}

func readClaudeUsage(account, home string) ([]UsageReading, error) {
	if home == "" {
		return nil, nil
	}
	newest := map[string]UsageReading{}
	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if path == home && !errors.Is(walkErr, fs.ErrNotExist) {
				return walkErr
			}
			return nil
		}
		if !d.Type().IsRegular() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		file, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer file.Close()
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.Contains(line, "rate_limit_event") {
				continue
			}
			var entry struct {
				Timestamp any `json:"timestamp"`
			}
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				continue
			}
			readAt := parseTimestamp(entry.Timestamp)
			if readAt.IsZero() {
				readAt = info.ModTime()
			}
			readings, _ := ParseClaudeRateLimitEvent(account, line, readAt)
			for _, r := range readings {
				if r.ReadAt >= newest[r.WindowName].ReadAt {
					newest[r.WindowName] = r
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var out []UsageReading
	for _, r := range newest {
		out = append(out, r)
	}
	return out, nil
}

func readMeterCommand(ctx context.Context, acct AccountConfig, now time.Time) ([]UsageReading, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", acct.MeterCommand)
	cmd.WaitDelay = time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Env = withEnvVar(os.Environ(), "RELAJO_ACCOUNT", acct.Name)
	if key, home, ok := accountHomeEnv(acct); ok {
		cmd.Env = withEnvVar(cmd.Env, key, home)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("meter_command: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	readings, err := parseMeterCommandOutput(acct, data, now)
	if err != nil {
		return nil, fmt.Errorf("meter_command output: %w", err)
	}
	return readings, nil
}

func parseMeterCommandOutput(acct AccountConfig, data []byte, now time.Time) ([]UsageReading, error) {
	var output struct {
		Windows []struct {
			Group             string   `json:"group"`
			Window            string   `json:"window"`
			RemainingFraction *float64 `json:"remaining_fraction"`
			ResetAt           any      `json:"reset_at"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(data, &output); err != nil {
		return nil, err
	}
	if len(output.Windows) == 0 {
		return nil, errors.New("no windows")
	}
	var out []UsageReading
	for _, w := range output.Windows {
		if w.Window == "" || w.RemainingFraction == nil {
			return nil, errors.New("every window needs window and remaining_fraction")
		}
		name := harnessWindowName(acct.Harness, w.Window)
		if w.Group != "" {
			name = w.Group + ":" + name
		}
		out = append(out, UsageReading{
			Account:           acct.Name,
			Harness:           acct.Harness,
			WindowName:        name,
			RemainingFraction: clampFraction(*w.RemainingFraction),
			ResetAt:           parseResetTime(w.ResetAt),
			ReadAt:            now.Unix(),
		})
	}
	return out, nil
}

func harnessWindowName(harness, window string) string {
	if harness != HarnessClaude {
		return window
	}
	switch window {
	case "5h":
		return "five_hour"
	case "weekly":
		return "seven_day"
	default:
		return window
	}
}
