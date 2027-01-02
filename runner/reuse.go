package runner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	ReuseWarm    = "warm"
	ReuseCold    = "cold"
	ReuseBloated = "bloated"
	ReuseStuck   = "stuck"
)

const reuseReportType = "relajo_reuse"

type ReuseRequest struct {
	Alias      string
	Harness    string
	Model      string
	Cwd        string
	ConfigHome string
	Task       string
	Preview    bool
}

type Reuse struct {
	Decision string
	Reason   string
	Previous Session
	ResumeID string
	Prompt   string
}

type ReuseReport struct {
	Type             string `json:"type"`
	Decision         string `json:"decision"`
	Reason           string `json:"reason"`
	SessionID        string `json:"session_id"`
	CacheReadTokens  *int64 `json:"cache_read_tokens"`
	CacheWriteTokens *int64 `json:"cache_write_tokens"`
}

func (r Reuse) Report(sessionID string, usage TokenUsage) (string, error) {
	data, err := json.Marshal(ReuseReport{
		Type:             reuseReportType,
		Decision:         r.Decision,
		Reason:           r.Reason,
		SessionID:        sessionID,
		CacheReadTokens:  usage.CacheReadTokens,
		CacheWriteTokens: usage.CacheWriteTokens,
	})
	return string(data), err
}

func reuseSummaryLine(line string) (string, bool) {
	var report ReuseReport
	if err := json.Unmarshal([]byte(line), &report); err != nil || report.Type != reuseReportType {
		return "", false
	}
	count := func(tokens *int64) string {
		if tokens == nil {
			return "unknown"
		}
		return strconv.FormatInt(*tokens, 10)
	}
	return fmt.Sprintf("reuse=%s session_id=%s cache_read_tokens=%s cache_write_tokens=%s",
		report.Decision, report.SessionID, count(report.CacheReadTokens), count(report.CacheWriteTokens)), true
}

func (s *Store) DecideReuse(ctx context.Context, cfg Config, req ReuseRequest) (Reuse, error) {
	sess, found, err := s.aliasedSession(ctx, req.Alias)
	if err != nil {
		return Reuse{}, err
	}
	if !found {
		return Reuse{Decision: ReuseCold, Reason: "no session has this alias", Prompt: req.Task}, nil
	}
	if sess.Transcript == "" {
		sess.Transcript = FindTranscript(sess.Harness, sess.ID)
	}
	reuse := Reuse{Previous: sess}
	reuse.Decision, reuse.Reason, err = classifyReuse(cfg, sess, req, s.nowTime())
	if err != nil {
		return Reuse{}, err
	}
	sessionID, err := harnessSessionID(sess.Harness, sess.ID)
	if err != nil {
		return Reuse{}, err
	}
	if reuse.Decision == ReuseWarm && !req.Preview {
		claimed, err := s.claimSessionForReuse(ctx, sess)
		if err != nil {
			return Reuse{}, err
		}
		if !claimed {
			reuse.Decision, reuse.Reason = ReuseCold, "session is already running"
		}
	}
	if reuse.Decision == ReuseWarm {
		reuse.ResumeID, reuse.Prompt = sessionID, req.Task
		return reuse, nil
	}
	sess.Summary = ActivitySummary(ctx, sess, sess.Transcript)
	reuse.Prompt = freshSeedPrompt(sessionID, reuse.Reason, sess, req.Task)
	return reuse, nil
}

func (s *Store) aliasedSession(ctx context.Context, alias string) (Session, bool, error) {
	id, err := s.ResolveAlias(ctx, alias)
	if err != nil {
		return Session{}, false, err
	}
	sess, err := s.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	return sess, err == nil, err
}

func classifyReuse(cfg Config, sess Session, req ReuseRequest, now time.Time) (decision, reason string, err error) {
	stuck := EffectiveRuntimeState(sess) == RuntimeStuck
	if sess.Transcript != "" {
		summary, err := ParseTranscript(sess.Harness, sess.Transcript, now, sess.StuckClearedCount, sess.State == StateStuck)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		stuck = stuck || summary.State == StateStuck
		if !summary.LastEntryAt.IsZero() {
			sess.LastEntryAt = max(sess.LastEntryAt, summary.LastEntryAt.Unix())
		}
		tokens, err := transcriptContextTokens(sess.Harness, sess.Transcript)
		if err != nil {
			return "", "", err
		}
		if tokens > 0 {
			sess.ContextTokens = tokens
		}
	}
	cacheState := DeriveCacheState(sess, cfg, now)
	localHost, err := os.Hostname()
	if err != nil {
		return "", "", err
	}
	switch {
	case stuck:
		return ReuseStuck, "session is stuck", nil
	case cacheState == CacheBloated:
		return ReuseBloated, "session context is bloated past token limit", nil
	case cacheState == CacheLikelyCold:
		return ReuseCold, "session cache is likely_cold", nil
	case sess.Harness != req.Harness:
		return ReuseCold, "session used another harness", nil
	case sess.Host != "" && sess.Host != localHost:
		return ReuseCold, "session is on another host", nil
	case !sameModel(sess.Model, req.Model):
		return ReuseCold, "session used another model", nil
	case sess.Cwd != "" && !sameDirectory(sess.Cwd, req.Cwd):
		return ReuseCold, "session ran in another directory", nil
	case inOtherAccountHome(cfg, sess, req.ConfigHome):
		return ReuseCold, "session belongs to another account", nil
	case sessionRunning(sess):
		return ReuseCold, "session is already running", nil
	}
	return ReuseWarm, "session cache is warm and within token bounds", nil
}

func sameModel(previous, requested string) bool {
	return previous == "" || requested == "" || strings.Contains(previous, requested) || strings.Contains(requested, previous)
}

func sameDirectory(a, b string) bool {
	first, firstErr := os.Stat(a)
	second, secondErr := os.Stat(b)
	return firstErr == nil && secondErr == nil && os.SameFile(first, second)
}

func inOtherAccountHome(cfg Config, sess Session, configHome string) bool {
	for _, account := range OrderedAccounts(cfg, sess.Harness) {
		home := EffectiveAccountHome(account)
		if home != "" && strings.HasPrefix(sess.Transcript, filepath.Clean(home)+string(filepath.Separator)) {
			return filepath.Clean(home) != filepath.Clean(configHome)
		}
	}
	return false
}

func ConfigHome(harness string, env []string) string {
	key, _, ok := accountHomeEnv(AccountConfig{Harness: harness})
	if !ok {
		return ""
	}
	for _, entry := range slices.Backward(env) {
		if value, found := strings.CutPrefix(entry, key+"="); found && value != "" {
			return value
		}
	}
	return DefaultHarnessHome(harness)
}

func sessionRunning(sess Session) bool {
	if SessionProcessExited(sess) {
		return false
	}
	switch sess.RuntimeState {
	case RuntimeStarting, RuntimeBusy, RuntimeCompacting:
		return true
	}
	return sess.PID.Valid
}

func (s *Store) claimSessionForReuse(ctx context.Context, sess Session) (bool, error) {
	pid := os.Getpid()
	startTime, err := ProcessStartTime(pid)
	if err != nil {
		return false, err
	}
	now := s.nowUnix()
	result, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET pid = ?, pgid = NULL, proc_start_time = ?, exited_at = NULL, runtime_state = ?,
			summary_notified_at = 0, last_activity_at = ?, updated_at = ?
		WHERE id = ? AND pid IS ? AND exited_at IS ?`,
		pid, startTime, RuntimeStarting, now, now, sess.ID, sess.PID, sess.ExitedAt,
	)
	if err != nil {
		return false, err
	}
	claimed, err := result.RowsAffected()
	return claimed == 1, err
}

func transcriptContextTokens(harness, path string) (int64, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var tokens int64
	for line := range strings.Lines(string(data)) {
		var entry struct {
			Type        string `json:"type"`
			IsSidechain bool   `json:"isSidechain"`
			Message     struct {
				Usage *struct {
					Input      int64 `json:"input_tokens"`
					CacheRead  int64 `json:"cache_read_input_tokens"`
					CacheWrite int64 `json:"cache_creation_input_tokens"`
					Output     int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Payload struct {
				Type string `json:"type"`
				Info struct {
					Last struct {
						Total int64 `json:"total_tokens"`
					} `json:"last_token_usage"`
				} `json:"info"`
			} `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		usage := entry.Message.Usage
		switch {
		case harness == HarnessClaude && entry.Type == "assistant" && !entry.IsSidechain && usage != nil:
			tokens = usage.Input + usage.CacheRead + usage.CacheWrite + usage.Output
		case harness == HarnessCodex && entry.Payload.Type == "token_count" && entry.Payload.Info.Last.Total > 0:
			tokens = entry.Payload.Info.Last.Total
		}
	}
	return tokens, nil
}
