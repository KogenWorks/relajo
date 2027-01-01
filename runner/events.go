package runner

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	EventGuardDenial     = "guard_denial"
	EventGuardOverride   = "guard_override"
	EventCompaction      = "compaction"
	EventStuckDetected   = "stuck_detected"
	EventMeterWait       = "meter_wait"
	EventHeadroomRefusal = "headroom_refusal"
	EventWakeDecision    = "wake_decision"
	EventOutputSpool     = "output_spool"
)

type TokenUsage struct {
	InputTokens      *int64   `json:"input_tokens,omitempty"`
	OutputTokens     *int64   `json:"output_tokens,omitempty"`
	CacheReadTokens  *int64   `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int64   `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  *int64   `json:"reasoning_tokens,omitempty"`
	CostUSD          *float64 `json:"cost_usd,omitempty"`
}

func (u TokenUsage) IsEmpty() bool {
	return u.InputTokens == nil &&
		u.OutputTokens == nil &&
		u.CacheReadTokens == nil &&
		u.CacheWriteTokens == nil &&
		u.ReasoningTokens == nil &&
		u.CostUSD == nil
}

func (u *TokenUsage) Add(other TokenUsage) {
	u.InputTokens = addInt64Ptr(u.InputTokens, other.InputTokens)
	u.OutputTokens = addInt64Ptr(u.OutputTokens, other.OutputTokens)
	u.CacheReadTokens = addInt64Ptr(u.CacheReadTokens, other.CacheReadTokens)
	u.CacheWriteTokens = addInt64Ptr(u.CacheWriteTokens, other.CacheWriteTokens)
	u.ReasoningTokens = addInt64Ptr(u.ReasoningTokens, other.ReasoningTokens)
	u.CostUSD = addFloat64Ptr(u.CostUSD, other.CostUSD)
}

func addInt64Ptr(dst, src *int64) *int64 {
	if src == nil {
		return dst
	}
	if dst == nil {
		v := *src
		return &v
	}
	v := *dst + *src
	return &v
}

func addFloat64Ptr(dst, src *float64) *float64 {
	if src == nil {
		return dst
	}
	if dst == nil {
		v := *src
		return &v
	}
	v := *dst + *src
	return &v
}

func nullInt64FromPtr(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullFloat64FromPtr(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}

func ptrFromNullInt64(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func ptrFromNullFloat64(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func (s *Store) RecordSessionUsage(ctx context.Context, sessionID string, u TokenUsage) error {
	if sessionID == "" || u.IsEmpty() {
		return nil
	}
	now := s.nowUnix()
	inVal := nullInt64FromPtr(u.InputTokens)
	outVal := nullInt64FromPtr(u.OutputTokens)
	crVal := nullInt64FromPtr(u.CacheReadTokens)
	cwVal := nullInt64FromPtr(u.CacheWriteTokens)
	rsVal := nullInt64FromPtr(u.ReasoningTokens)
	costVal := nullFloat64FromPtr(u.CostUSD)
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET
			usage_input_tokens = CASE WHEN ? IS NULL THEN usage_input_tokens ELSE ? END,
			usage_output_tokens = CASE WHEN ? IS NULL THEN usage_output_tokens ELSE ? END,
			cache_read_tokens = CASE WHEN ? IS NULL THEN cache_read_tokens ELSE ? END,
			cache_write_tokens = CASE WHEN ? IS NULL THEN cache_write_tokens ELSE ? END,
			reasoning_tokens = CASE WHEN ? IS NULL THEN reasoning_tokens ELSE ? END,
			cost_usd = CASE WHEN ? IS NULL THEN cost_usd ELSE ? END,
			input_tokens = CASE WHEN ? IS NOT NULL AND ? > input_tokens THEN ? ELSE input_tokens END,
			output_tokens = CASE WHEN ? IS NOT NULL AND ? > output_tokens THEN ? ELSE output_tokens END,
			updated_at = ?
		WHERE id = ?`,
		inVal, inVal,
		outVal, outVal,
		crVal, crVal,
		cwVal, cwVal,
		rsVal, rsVal,
		costVal, costVal,
		inVal, inVal, inVal,
		outVal, outVal, outVal,
		now,
		sessionID,
	)
	return err
}

func (s *Store) RecordJobUsage(ctx context.Context, jobID string, u TokenUsage) error {
	if jobID == "" || u.IsEmpty() {
		return nil
	}
	now := s.nowUnix()
	inVal := nullInt64FromPtr(u.InputTokens)
	outVal := nullInt64FromPtr(u.OutputTokens)
	crVal := nullInt64FromPtr(u.CacheReadTokens)
	cwVal := nullInt64FromPtr(u.CacheWriteTokens)
	rsVal := nullInt64FromPtr(u.ReasoningTokens)
	costVal := nullFloat64FromPtr(u.CostUSD)
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs SET
			input_tokens = CASE WHEN ? IS NULL THEN input_tokens ELSE ? END,
			output_tokens = CASE WHEN ? IS NULL THEN output_tokens ELSE ? END,
			cache_read_tokens = CASE WHEN ? IS NULL THEN cache_read_tokens ELSE ? END,
			cache_write_tokens = CASE WHEN ? IS NULL THEN cache_write_tokens ELSE ? END,
			reasoning_tokens = CASE WHEN ? IS NULL THEN reasoning_tokens ELSE ? END,
			cost_usd = CASE WHEN ? IS NULL THEN cost_usd ELSE ? END,
			updated_at = ?
		WHERE id = ?`,
		inVal, inVal,
		outVal, outVal,
		crVal, crVal,
		cwVal, cwVal,
		rsVal, rsVal,
		costVal, costVal,
		now,
		jobID,
	)
	return err
}

func (s *Store) GetSessionUsage(ctx context.Context, sessionID string) (TokenUsage, error) {
	var inVal, outVal, crVal, cwVal, rsVal sql.NullInt64
	var costVal sql.NullFloat64
	err := s.DB.QueryRowContext(ctx, `
		SELECT usage_input_tokens, usage_output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, cost_usd
		FROM sessions WHERE id = ?`, sessionID).Scan(&inVal, &outVal, &crVal, &cwVal, &rsVal, &costVal)
	if err != nil {
		return TokenUsage{}, err
	}
	return TokenUsage{
		InputTokens:      ptrFromNullInt64(inVal),
		OutputTokens:     ptrFromNullInt64(outVal),
		CacheReadTokens:  ptrFromNullInt64(crVal),
		CacheWriteTokens: ptrFromNullInt64(cwVal),
		ReasoningTokens:  ptrFromNullInt64(rsVal),
		CostUSD:          ptrFromNullFloat64(costVal),
	}, nil
}

func (s *Store) GetJobUsage(ctx context.Context, jobID string) (TokenUsage, error) {
	var inVal, outVal, crVal, cwVal, rsVal sql.NullInt64
	var costVal sql.NullFloat64
	err := s.DB.QueryRowContext(ctx, `
		SELECT input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, cost_usd
		FROM jobs WHERE id = ?`, jobID).Scan(&inVal, &outVal, &crVal, &cwVal, &rsVal, &costVal)
	if err != nil {
		return TokenUsage{}, err
	}
	return TokenUsage{
		InputTokens:      ptrFromNullInt64(inVal),
		OutputTokens:     ptrFromNullInt64(outVal),
		CacheReadTokens:  ptrFromNullInt64(crVal),
		CacheWriteTokens: ptrFromNullInt64(cwVal),
		ReasoningTokens:  ptrFromNullInt64(rsVal),
		CostUSD:          ptrFromNullFloat64(costVal),
	}, nil
}

func ParseHarnessUsageLine(harness, line string) (TokenUsage, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "{") {
		return TokenUsage{}, false
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return TokenUsage{}, false
	}
	var u TokenUsage
	extractMap := func(m map[string]any) {
		if m == nil {
			return
		}
		if v, ok := asInt64(m["input_tokens"]); ok && u.InputTokens == nil {
			u.InputTokens = &v
		}
		if v, ok := asInt64(m["output_tokens"]); ok && u.OutputTokens == nil {
			u.OutputTokens = &v
		}
		for _, k := range []string{"cache_read_input_tokens", "cache_read_tokens", "cached_input_tokens"} {
			if v, ok := asInt64(m[k]); ok && u.CacheReadTokens == nil {
				u.CacheReadTokens = &v
				break
			}
		}
		for _, k := range []string{"cache_creation_input_tokens", "cache_write_tokens"} {
			if v, ok := asInt64(m[k]); ok && u.CacheWriteTokens == nil {
				u.CacheWriteTokens = &v
				break
			}
		}
		for _, k := range []string{"reasoning_tokens", "reasoning_output_tokens"} {
			if v, ok := asInt64(m[k]); ok && u.ReasoningTokens == nil {
				u.ReasoningTokens = &v
				break
			}
		}
		for _, k := range []string{"total_cost_usd", "cost_usd", "cost"} {
			if v, ok := asFloat64(m[k]); ok && u.CostUSD == nil {
				u.CostUSD = &v
				break
			}
		}
	}

	if usageMap, ok := raw["usage"].(map[string]any); ok {
		extractMap(usageMap)
	}
	if msgMap, ok := raw["message"].(map[string]any); ok {
		if usageMap, ok := msgMap["usage"].(map[string]any); ok {
			extractMap(usageMap)
		}
	}
	if harness == HarnessCodex || harness == HarnessAgy || harness == HarnessClaude || harness == "" {
		if v, ok := asFloat64(raw["total_cost_usd"]); ok && u.CostUSD == nil {
			u.CostUSD = &v
		}
		if v, ok := asFloat64(raw["cost_usd"]); ok && u.CostUSD == nil {
			u.CostUSD = &v
		}
	}
	if _, hasUsage := raw["usage"]; !hasUsage {
		if harness == HarnessAgy {
			extractMap(raw)
		}
	}
	if u.IsEmpty() {
		return TokenUsage{}, false
	}
	return u, true
}

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return i, true
	default:
		return 0, false
	}
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

type Event struct {
	ID        string         `json:"id"`
	Namespace string         `json:"namespace"`
	SessionID string         `json:"session_id,omitempty"`
	JobID     string         `json:"job_id,omitempty"`
	Harness   string         `json:"harness,omitempty"`
	Tier      string         `json:"tier,omitempty"`
	Kind      string         `json:"kind"`
	Reason    string         `json:"reason,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
	CreatedAt int64          `json:"created_at"`
}

type EventFilter struct {
	Namespace string
	Kind      string
	Harness   string
	Tier      string
	SessionID string
	SinceUnix int64
	UntilUnix int64
	Limit     int
}

func (s *Store) RecordEvent(ctx context.Context, ev Event) (Event, error) {
	if ev.Kind == "" {
		return Event{}, errors.New("event kind is required")
	}
	if ev.ID == "" {
		id, err := NewID("evt")
		if err != nil {
			return Event{}, err
		}
		ev.ID = id
	}
	if ev.Namespace == "" {
		ev.Namespace = DefaultNamespace
	}
	if ev.CreatedAt == 0 {
		ev.CreatedAt = s.nowUnix()
	}
	detailJSON := "{}"
	if len(ev.Detail) > 0 {
		b, err := json.Marshal(ev.Detail)
		if err != nil {
			return Event{}, err
		}
		detailJSON = string(b)
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO events (id, namespace, session_id, job_id, harness, tier, kind, reason, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.Namespace, ev.SessionID, ev.JobID, ev.Harness, ev.Tier, ev.Kind, ev.Reason, detailJSON, ev.CreatedAt,
	)
	if err != nil {
		return Event{}, err
	}
	return ev, nil
}

func (s *Store) ListEvents(ctx context.Context, f EventFilter) ([]Event, error) {
	var clauses []string
	var args []any
	if f.Namespace != "" {
		clauses = append(clauses, "namespace = ?")
		args = append(args, f.Namespace)
	}
	if f.Kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Harness != "" {
		clauses = append(clauses, "harness = ?")
		args = append(args, f.Harness)
	}
	if f.Tier != "" {
		clauses = append(clauses, "tier = ?")
		args = append(args, f.Tier)
	}
	if f.SessionID != "" {
		clauses = append(clauses, "session_id = ?")
		args = append(args, f.SessionID)
	}
	if f.SinceUnix > 0 {
		clauses = append(clauses, "created_at >= ?")
		args = append(args, f.SinceUnix)
	}
	if f.UntilUnix > 0 {
		clauses = append(clauses, "created_at <= ?")
		args = append(args, f.UntilUnix)
	}
	query := `SELECT id, namespace, session_id, job_id, harness, tier, kind, reason, detail_json, created_at FROM events`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC"
	if f.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", f.Limit)
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var ev Event
		var detailJSON string
		if err := rows.Scan(&ev.ID, &ev.Namespace, &ev.SessionID, &ev.JobID, &ev.Harness, &ev.Tier, &ev.Kind, &ev.Reason, &detailJSON, &ev.CreatedAt); err != nil {
			return nil, err
		}
		if detailJSON != "" && detailJSON != "{}" {
			_ = json.Unmarshal([]byte(detailJSON), &ev.Detail)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) PruneEvents(ctx context.Context, beforeUnix int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM events WHERE created_at < ?`, beforeUnix)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type GuardOverride struct {
	ID         string        `json:"id"`
	Namespace  string        `json:"namespace"`
	Command    string        `json:"command"`
	Rule       string        `json:"rule,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	ApprovedBy string        `json:"approved_by"`
	ExpiresAt  sql.NullInt64 `json:"-"`
	Expires    *int64        `json:"expires_at,omitempty"`
	CreatedAt  int64         `json:"created_at"`
}

func (s *Store) AddGuardOverride(ctx context.Context, ov GuardOverride) (GuardOverride, error) {
	ov.Command = strings.TrimSpace(ov.Command)
	ov.ApprovedBy = strings.TrimSpace(ov.ApprovedBy)
	if ov.Command == "" {
		return GuardOverride{}, errors.New("override command is required")
	}
	if ov.ApprovedBy == "" {
		return GuardOverride{}, errors.New("override approved_by is required")
	}
	if ov.Namespace == "" {
		ov.Namespace = DefaultNamespace
	}
	if ov.ID == "" {
		id, err := NewID("ovr")
		if err != nil {
			return GuardOverride{}, err
		}
		ov.ID = id
	}
	if ov.CreatedAt == 0 {
		ov.CreatedAt = s.nowUnix()
	}
	if ov.Expires != nil && !ov.ExpiresAt.Valid {
		ov.ExpiresAt = sql.NullInt64{Int64: *ov.Expires, Valid: true}
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO guard_overrides (id, namespace, command, rule, reason, approved_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ov.ID, ov.Namespace, ov.Command, ov.Rule, ov.Reason, ov.ApprovedBy, ov.ExpiresAt, ov.CreatedAt,
	)
	if err != nil {
		return GuardOverride{}, err
	}
	ov.Expires = ptrFromNullInt64(ov.ExpiresAt)
	return ov, nil
}

func (s *Store) FindValidGuardOverride(ctx context.Context, cmd string, now time.Time) (GuardOverride, bool, error) {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return GuardOverride{}, false, nil
	}
	var ov GuardOverride
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, namespace, command, rule, reason, approved_by, expires_at, created_at
		FROM guard_overrides
		WHERE command = ? AND (expires_at IS NULL OR expires_at > ?)
		ORDER BY created_at DESC
		LIMIT 1`, trimmed, now.Unix(),
	).Scan(&ov.ID, &ov.Namespace, &ov.Command, &ov.Rule, &ov.Reason, &ov.ApprovedBy, &ov.ExpiresAt, &ov.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return GuardOverride{}, false, nil
	}
	if err != nil {
		return GuardOverride{}, false, err
	}
	ov.Expires = ptrFromNullInt64(ov.ExpiresAt)
	return ov, true, nil
}

func (s *Store) ListGuardOverrides(ctx context.Context) ([]GuardOverride, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, namespace, command, rule, reason, approved_by, expires_at, created_at
		FROM guard_overrides
		ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GuardOverride
	for rows.Next() {
		var ov GuardOverride
		if err := rows.Scan(&ov.ID, &ov.Namespace, &ov.Command, &ov.Rule, &ov.Reason, &ov.ApprovedBy, &ov.ExpiresAt, &ov.CreatedAt); err != nil {
			return nil, err
		}
		ov.Expires = ptrFromNullInt64(ov.ExpiresAt)
		out = append(out, ov)
	}
	return out, rows.Err()
}

func (s *Store) DeleteGuardOverride(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM guard_overrides WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

type StatsQuery struct {
	Namespace string
	Harness   string
	Tier      string
	SinceUnix int64
	UntilUnix int64
}

type StatsBucket struct {
	Type     string     `json:"type"`
	Key      string     `json:"key"`
	Sessions int        `json:"sessions"`
	Jobs     int        `json:"jobs"`
	Usage    TokenUsage `json:"usage"`
}

type StatsReport struct {
	Type           string         `json:"type"`
	WindowStart    int64          `json:"window_start"`
	WindowEnd      int64          `json:"window_end"`
	Sessions       int            `json:"sessions"`
	Jobs           int            `json:"jobs"`
	Usage          TokenUsage     `json:"usage"`
	Compactions    int            `json:"compactions"`
	GuardBlocks    int            `json:"guard_blocks"`
	GuardOverrides int            `json:"guard_overrides"`
	EventsByKind   map[string]int `json:"events_by_kind"`
	ByTier         []StatsBucket  `json:"-"`
	ByHarness      []StatsBucket  `json:"-"`
	ByNamespace    []StatsBucket  `json:"-"`
}

func ParseWindowSince(spec string, now time.Time) (int64, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return now.Add(-time.Duration(DefaultEventRetentionDays) * 24 * time.Hour).Unix(), nil
	}
	if strings.EqualFold(spec, "all") {
		return 0, nil
	}
	if strings.HasSuffix(spec, "d") {
		daysStr := strings.TrimSuffix(spec, "d")
		days, err := strconv.Atoi(daysStr)
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid window %q", spec)
		}
		return now.Add(-time.Duration(days) * 24 * time.Hour).Unix(), nil
	}
	if d, err := time.ParseDuration(spec); err == nil {
		if d < 0 {
			return 0, fmt.Errorf("invalid window %q", spec)
		}
		return now.Add(-d).Unix(), nil
	}
	if t, err := time.Parse(time.RFC3339, spec); err == nil {
		return t.Unix(), nil
	}
	return 0, fmt.Errorf("invalid window %q (expected duration like 24h, 7d, 30d, RFC3339 timestamp, or all)", spec)
}

type usageColumns struct {
	input, output, cacheRead, cacheWrite, reasoning sql.NullInt64
	cost                                            sql.NullFloat64
}

func (c *usageColumns) scanTargets() []any {
	return []any{&c.input, &c.output, &c.cacheRead, &c.cacheWrite, &c.reasoning, &c.cost}
}

func (c usageColumns) tokenUsage() TokenUsage {
	return TokenUsage{
		InputTokens:      ptrFromNullInt64(c.input),
		OutputTokens:     ptrFromNullInt64(c.output),
		CacheReadTokens:  ptrFromNullInt64(c.cacheRead),
		CacheWriteTokens: ptrFromNullInt64(c.cacheWrite),
		ReasoningTokens:  ptrFromNullInt64(c.reasoning),
		CostUSD:          ptrFromNullFloat64(c.cost),
	}
}

func (s *Store) ComputeStats(ctx context.Context, q StatsQuery) (StatsReport, error) {
	now := s.nowUnix()
	until := q.UntilUnix
	if until == 0 {
		until = now
	}
	rep := StatsReport{
		Type:         "summary",
		WindowStart:  q.SinceUnix,
		WindowEnd:    until,
		EventsByKind: map[string]int{},
	}

	byTier := map[string]*StatsBucket{}
	byHarness := map[string]*StatsBucket{}
	byNS := map[string]*StatsBucket{}
	getBucket := func(m map[string]*StatsBucket, typ, key string) *StatsBucket {
		if key == "" {
			key = "unset"
		}
		b, ok := m[key]
		if !ok {
			b = &StatsBucket{Type: typ, Key: key}
			m[key] = b
		}
		return b
	}

	if q.Harness == "" {
		jobQuery := `SELECT namespace, tier, COUNT(*),
			SUM(input_tokens), SUM(output_tokens), SUM(cache_read_tokens), SUM(cache_write_tokens), SUM(reasoning_tokens), SUM(cost_usd)
			FROM jobs`
		var jobClauses []string
		var jobArgs []any
		if q.Namespace != "" {
			jobClauses = append(jobClauses, "namespace = ?")
			jobArgs = append(jobArgs, q.Namespace)
		}
		if q.Tier != "" {
			jobClauses = append(jobClauses, "tier = ?")
			jobArgs = append(jobArgs, q.Tier)
		}
		if q.SinceUnix > 0 {
			jobClauses = append(jobClauses, "created_at >= ?")
			jobArgs = append(jobArgs, q.SinceUnix)
		}
		if until > 0 {
			jobClauses = append(jobClauses, "created_at <= ?")
			jobArgs = append(jobArgs, until)
		}
		if len(jobClauses) > 0 {
			jobQuery += " WHERE " + strings.Join(jobClauses, " AND ")
		}
		jobQuery += " GROUP BY namespace, tier"
		jRows, err := s.DB.QueryContext(ctx, jobQuery, jobArgs...)
		if err != nil {
			return StatsReport{}, err
		}
		defer jRows.Close()
		for jRows.Next() {
			var ns, tier string
			var jobs int
			var sums usageColumns
			if err := jRows.Scan(append([]any{&ns, &tier, &jobs}, sums.scanTargets()...)...); err != nil {
				return StatsReport{}, err
			}
			u := sums.tokenUsage()
			rep.Jobs += jobs
			rep.Usage.Add(u)
			tb := getBucket(byTier, "tier", tier)
			tb.Jobs += jobs
			tb.Usage.Add(u)
			nb := getBucket(byNS, "namespace", ns)
			nb.Jobs += jobs
			nb.Usage.Add(u)
		}
		if err := jRows.Err(); err != nil {
			return StatsReport{}, err
		}
	}

	var sessClauses []string
	var sessArgs []any
	if q.Namespace != "" {
		sessClauses = append(sessClauses, "s.namespace = ?")
		sessArgs = append(sessArgs, q.Namespace)
	}
	if q.Harness != "" {
		sessClauses = append(sessClauses, "s.harness = ?")
		sessArgs = append(sessArgs, q.Harness)
	}
	if q.SinceUnix > 0 {
		sessClauses = append(sessClauses, "s.created_at >= ?")
		sessArgs = append(sessArgs, q.SinceUnix)
	}
	if until > 0 {
		sessClauses = append(sessClauses, "s.created_at <= ?")
		sessArgs = append(sessArgs, until)
	}
	sessionCompactions := 0
	addSessionRows := func(query string, args []any) (err error) {
		sRows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, sRows.Close()) }()
		for sRows.Next() {
			var ns, harness, tier string
			var sessions, compactions int
			var sums usageColumns
			if err := sRows.Scan(append([]any{&ns, &harness, &tier, &sessions, &compactions}, sums.scanTargets()...)...); err != nil {
				return err
			}
			u := sums.tokenUsage()
			rep.Sessions += sessions
			sessionCompactions += compactions
			rep.Usage.Add(u)
			tb := getBucket(byTier, "tier", tier)
			tb.Sessions += sessions
			tb.Usage.Add(u)
			hb := getBucket(byHarness, "harness", harness)
			hb.Sessions += sessions
			hb.Usage.Add(u)
			nb := getBucket(byNS, "namespace", ns)
			nb.Sessions += sessions
			nb.Usage.Add(u)
		}
		return sRows.Err()
	}

	if q.Tier == "" {
		unlinkedQuery := `
			SELECT s.namespace, s.harness, '', COUNT(*), SUM(s.compaction_count),
			       SUM(s.usage_input_tokens), SUM(s.usage_output_tokens), SUM(s.cache_read_tokens), SUM(s.cache_write_tokens), SUM(s.reasoning_tokens), SUM(s.cost_usd)
			FROM sessions s
			WHERE ` + strings.Join(append([]string{"s.job_id = ''"}, sessClauses...), " AND ") + `
			GROUP BY s.namespace, s.harness`
		if err := addSessionRows(unlinkedQuery, sessArgs); err != nil {
			return StatsReport{}, err
		}
	}

	linkedClauses := append([]string{"s.job_id > ''"}, sessClauses...)
	linkedArgs := sessArgs
	if q.Tier != "" {
		linkedClauses = append(linkedClauses, "COALESCE(j.tier, '') = ?")
		linkedArgs = append(linkedArgs, q.Tier)
	}
	linkedQuery := `
		SELECT s.namespace, s.harness, COALESCE(j.tier, ''), COUNT(*), SUM(s.compaction_count),
		       SUM(s.usage_input_tokens), SUM(s.usage_output_tokens), SUM(s.cache_read_tokens), SUM(s.cache_write_tokens), SUM(s.reasoning_tokens), SUM(s.cost_usd)
		FROM sessions s INDEXED BY idx_sessions_stats
		LEFT JOIN jobs j ON j.id = s.job_id
		WHERE ` + strings.Join(linkedClauses, " AND ") + `
		GROUP BY s.namespace, s.harness, COALESCE(j.tier, '')`
	if err := addSessionRows(linkedQuery, linkedArgs); err != nil {
		return StatsReport{}, err
	}

	evQuery := `SELECT kind, COUNT(*) FROM events`
	var evClauses []string
	var evArgs []any
	if q.Namespace != "" {
		evClauses = append(evClauses, "namespace = ?")
		evArgs = append(evArgs, q.Namespace)
	}
	if q.Harness != "" {
		evClauses = append(evClauses, "harness = ?")
		evArgs = append(evArgs, q.Harness)
	}
	if q.Tier != "" {
		evClauses = append(evClauses, "tier = ?")
		evArgs = append(evArgs, q.Tier)
	}
	if q.SinceUnix > 0 {
		evClauses = append(evClauses, "created_at >= ?")
		evArgs = append(evArgs, q.SinceUnix)
	}
	if until > 0 {
		evClauses = append(evClauses, "created_at <= ?")
		evArgs = append(evArgs, until)
	}
	if len(evClauses) > 0 {
		evQuery += " WHERE " + strings.Join(evClauses, " AND ")
	}
	evQuery += " GROUP BY kind"
	eRows, err := s.DB.QueryContext(ctx, evQuery, evArgs...)
	if err != nil {
		return StatsReport{}, err
	}
	defer eRows.Close()
	eventCompactions := 0
	for eRows.Next() {
		var kind string
		var cnt int
		if err := eRows.Scan(&kind, &cnt); err != nil {
			return StatsReport{}, err
		}
		rep.EventsByKind[kind] = cnt
		switch kind {
		case EventCompaction:
			eventCompactions = cnt
		case EventGuardDenial:
			rep.GuardBlocks = cnt
		case EventGuardOverride:
			rep.GuardOverrides = cnt
		}
	}
	if err := eRows.Err(); err != nil {
		return StatsReport{}, err
	}
	if eventCompactions > sessionCompactions {
		rep.Compactions = eventCompactions
	} else {
		rep.Compactions = sessionCompactions
	}

	rep.ByTier = sortedBuckets(byTier)
	rep.ByHarness = sortedBuckets(byHarness)
	rep.ByNamespace = sortedBuckets(byNS)
	return rep, nil
}

func sortedBuckets(m map[string]*StatsBucket) []StatsBucket {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]StatsBucket, 0, len(keys))
	for _, k := range keys {
		out = append(out, *m[k])
	}
	return out
}
