package runner

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	RuntimeStarting   = "starting"
	RuntimeBusy       = "busy"
	RuntimeIdle       = "idle"
	RuntimeWaiting    = "waiting"
	RuntimeCompacting = "compacting"
	RuntimeEnded      = "ended"
	RuntimeStuck      = "stuck"
	RuntimeDead       = "dead"
)

const (
	OutcomeAccomplished = "accomplished"
	OutcomeClaimedDone  = "claimed_done"
	OutcomePartial      = "partial"
	OutcomeBlocked      = "blocked"
	OutcomeFailed       = "failed"
	OutcomeAbandoned    = "abandoned"
	OutcomeRunning      = "running"
	OutcomeLoopActive   = "loop_active"
	OutcomeTrivial      = "trivial"
)

const (
	CacheWarm       = "warm"
	CacheLikelyCold = "likely_cold"
	CacheBloated    = "bloated"
)

const (
	KindWorker      = "worker"
	KindInteractive = "interactive"
	KindLoop        = "loop"
	KindReview      = "review"
	KindBase        = "base"
)

const (
	CacheModeImplicit = "implicit"
	CacheModeExplicit = "explicit"
)

const (
	RetryModeResume           = "resume"
	RetryModeFreshWithSummary = "fresh-with-summary"
	DefaultRetryMessage       = "Retry the previous task."
)

const (
	maxChildDigestLines          = 10
	maxChildDigestBytes          = 600
	maxChildDigestPointerReserve = 200
	childDigestPointerPrefix     = "Pointers: "
	childDigestPointerSeparator  = ", "
)

func EffectiveRuntimeState(sess Session) string {
	if sess.State == StateStuck || sess.RuntimeState == RuntimeStuck {
		return RuntimeStuck
	}
	if sess.ExitedAt.Valid && sess.ExitedAt.Int64 > 0 {
		if sess.RuntimeState == RuntimeDead {
			return RuntimeDead
		}
		return RuntimeEnded
	}
	if SessionProcessExited(sess) {
		return RuntimeDead
	}
	if sess.RuntimeState != "" {
		return sess.RuntimeState
	}
	switch sess.State {
	case StateWorking:
		return RuntimeBusy
	case StateEnded:
		return RuntimeEnded
	case StateGaveUp:
		return RuntimeDead
	default:
		return RuntimeIdle
	}
}

func ProviderForSession(sess Session) string {
	if sess.Provider != "" {
		return strings.ToLower(sess.Provider)
	}
	model := strings.ToLower(sess.Model)
	switch {
	case strings.Contains(model, "claude") || strings.Contains(model, "opus") || strings.Contains(model, "sonnet") || strings.Contains(model, "haiku"):
		return "anthropic"
	case strings.Contains(model, "gpt") || strings.Contains(model, "codex") || strings.HasPrefix(model, "o1") || strings.HasPrefix(model, "o3") || strings.HasPrefix(model, "o4"):
		return "openai"
	case strings.Contains(model, "gemini"):
		return "google"
	}
	switch sess.Harness {
	case HarnessClaude:
		return "anthropic"
	case HarnessCodex:
		return "openai"
	case HarnessAgy:
		return "google"
	default:
		return ""
	}
}

func EffectiveCacheTTL(cfg Config, sess Session) time.Duration {
	provider := ProviderForSession(sess)
	mode := strings.ToLower(sess.CacheMode)
	if mode == "" {
		if sess.Harness == HarnessClaude {
			mode = CacheModeExplicit
		} else {
			mode = CacheModeImplicit
		}
	}
	var ttlCfg CacheTTLConfig
	if cfg.CacheTTLs != nil {
		if c, ok := cfg.CacheTTLs[provider]; ok {
			ttlCfg = c
		} else if c, ok := cfg.CacheTTLs[sess.Harness]; ok {
			ttlCfg = c
		}
	}
	if mode == CacheModeExplicit {
		if ttlCfg.ExplicitMinutes > 0 {
			return time.Duration(ttlCfg.ExplicitMinutes) * time.Minute
		}
		if provider == "openai" {
			return 30 * time.Minute
		}
		return time.Duration(DefaultExplicitCacheTTLMinutes) * time.Minute
	}
	if ttlCfg.ImplicitMinutes > 0 {
		return time.Duration(ttlCfg.ImplicitMinutes) * time.Minute
	}
	return time.Duration(DefaultImplicitCacheTTLMinutes) * time.Minute
}

func DeriveCacheState(sess Session, cfg Config, now time.Time) string {
	maxTokens := cfg.CacheMaxTokens
	if maxTokens <= 0 {
		maxTokens = DefaultCacheMaxTokens
	}
	if sess.ContextTokens > maxTokens {
		return CacheBloated
	}
	lastAt := sess.LastTurnStopAt
	if sess.LastActivityAt > lastAt {
		lastAt = sess.LastActivityAt
	}
	if sess.LastEntryAt > lastAt {
		lastAt = sess.LastEntryAt
	}
	if lastAt == 0 && sess.UpdatedAt > 0 {
		lastAt = sess.UpdatedAt
	}
	if sess.ModelSwitchedAt > 0 && lastAt > 0 && sess.ModelSwitchedAt >= lastAt {
		return CacheLikelyCold
	}
	if sess.PlannerExecutorSwitchedAt > 0 && lastAt > 0 && sess.PlannerExecutorSwitchedAt >= lastAt {
		return CacheLikelyCold
	}
	if lastAt == 0 {
		return CacheLikelyCold
	}
	ttl := EffectiveCacheTTL(cfg, sess)
	if now.Sub(time.Unix(lastAt, 0)) >= ttl {
		return CacheLikelyCold
	}
	return CacheWarm
}

func HasCommitPointer(pointers []string) bool {
	for _, p := range pointers {
		lp := strings.ToLower(strings.TrimSpace(p))
		if strings.HasPrefix(lp, "commit:") {
			return true
		}
	}
	return false
}

func reportedUnfinishedOutcome(finalOutput string) string {
	for _, line := range strings.Split(finalOutput, "\n") {
		value, isStatusLine := strings.CutPrefix(strings.TrimSpace(line), "status:")
		if !isStatusLine {
			continue
		}
		switch value = strings.TrimSpace(value); value {
		case OutcomeBlocked, OutcomePartial:
			return value
		}
	}
	return ""
}

func EvaluateOutcome(proposed, reported string, userTurnCount int, kind string, running, checksPassed, checksFailed, hasArtifacts bool, pointers []string) string {
	if userTurnCount < 2 && reported == "" {
		return OutcomeTrivial
	}
	if running {
		if kind == KindLoop {
			return OutcomeLoopActive
		}
		return OutcomeRunning
	}
	if reported != "" {
		return reported
	}
	if checksFailed {
		if proposed == OutcomeBlocked {
			return OutcomeBlocked
		}
		return OutcomeFailed
	}
	hasProof := checksPassed || hasArtifacts || HasCommitPointer(pointers)
	switch strings.ToLower(strings.TrimSpace(proposed)) {
	case OutcomeAccomplished:
		if hasProof {
			return OutcomeAccomplished
		}
		return OutcomeClaimedDone
	case OutcomeClaimedDone:
		if hasProof {
			return OutcomeAccomplished
		}
		return OutcomeClaimedDone
	case OutcomePartial, OutcomeBlocked, OutcomeFailed, OutcomeAbandoned, OutcomeTrivial:
		return strings.ToLower(strings.TrimSpace(proposed))
	case OutcomeRunning:
		if kind == KindLoop {
			return OutcomeLoopActive
		}
		return OutcomeRunning
	case OutcomeLoopActive:
		return OutcomeLoopActive
	default:
		if hasProof {
			return OutcomeAccomplished
		}
		return OutcomeClaimedDone
	}
}

func (s *Store) syncSessionFTS(ctx context.Context, id string) (err error) {
	if id == "" {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	ownRows, ownRowsArgs := sessionFTSRowsFilter(id)
	var rows, currentRows int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE (`+sessionsFTSColumns+`) IS (`+selectSessionsFTSValues+` WHERE id = ?))
		FROM sessions_fts WHERE `+ownRows, append([]any{id}, ownRowsArgs...)...).Scan(&rows, &currentRows); err != nil {
		return err
	}
	if rows == 1 && currentRows == 1 {
		return tx.Commit()
	}
	if rows > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions_fts WHERE `+ownRows, ownRowsArgs...); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, insertSessionsFTS+` WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func sessionIDIsSearchable(id string) bool {
	return strings.ContainsFunc(id, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

func sessionFTSRowsFilter(id string) (string, []any) {
	if !sessionIDIsSearchable(id) {
		return `id = ?`, []any{id}
	}
	return `sessions_fts MATCH ? AND id = ?`, []any{`id : "` + strings.ReplaceAll(id, `"`, `""`) + `"`, id}
}

const sessionsFTSColumns = `id, harness, host, cwd, kind, outcome, first_prompt, summary, pointers, family, model`

const selectSessionsFTSValues = `
	SELECT id, harness, host, cwd, kind, outcome, first_prompt, summary,
		(SELECT COALESCE(group_concat(value || ' ' || substr(value, instr(value, ':') + 1), ' '), '')
			FROM json_each(sessions.pointers_json)),
		family, model
	FROM sessions`

const insertSessionsFTS = `INSERT INTO sessions_fts (` + sessionsFTSColumns + `)` + selectSessionsFTSValues

func SanitizeFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(fields))
	for _, f := range fields {
		escaped := strings.ReplaceAll(f, `"`, `""`)
		quoted = append(quoted, `"`+escaped+`"`)
	}
	return strings.Join(quoted, " ")
}

func (s *Store) SearchSessionsFTS(ctx context.Context, query string) ([]Session, error) {
	sessions, _, err := s.SearchSessionsFTSBounded(ctx, query, 0, true)
	return sessions, err
}

func (s *Store) SearchSessionsFTSBounded(ctx context.Context, query string, limit int, full bool) ([]Session, int, error) {
	q := SanitizeFTSQuery(query)
	if q == "" {
		return nil, 0, nil
	}
	const where = ` FROM sessions WHERE id IN (SELECT id FROM sessions_fts WHERE sessions_fts MATCH ?)`
	bounded := !full && limit > 0
	statement := `SELECT ` + sessionColumns + where + ` ORDER BY updated_at DESC, rowid DESC`
	args := []any{q}
	if bounded {
		statement += ` LIMIT ?`
		args = append(args, limit+1)
	}
	rows, err := s.DB.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	total := len(out)
	if bounded && total > limit {
		out = out[:limit]
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*)`+where, q).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

type SessionFilter struct {
	Namespace    string
	Harness      string
	Host         string
	Kind         string
	Outcome      string
	RuntimeState string
	CacheState   string
	Cwd          string
	ParentID     string
}

func sessionFilterWhere(f SessionFilter) (string, []any) {
	var clauses []string
	var args []any
	if f.Namespace != "" {
		clauses = append(clauses, "namespace = ?")
		args = append(args, f.Namespace)
	}
	if f.Harness != "" {
		clauses = append(clauses, "harness = ?")
		args = append(args, f.Harness)
	}
	if f.Host != "" {
		clauses = append(clauses, "host = ?")
		args = append(args, f.Host)
	}
	if f.Kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Outcome != "" {
		clauses = append(clauses, "outcome = ?")
		args = append(args, f.Outcome)
	}
	if f.Cwd != "" {
		clauses = append(clauses, "cwd = ?")
		args = append(args, f.Cwd)
	}
	if f.ParentID != "" {
		clauses = append(clauses, "parent_session_id = ?")
		args = append(args, f.ParentID)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (s *Store) ListSessionsFiltered(ctx context.Context, f SessionFilter, cfg Config, now time.Time) ([]Session, error) {
	sessions, _, err := s.ListSessionsFilteredBounded(ctx, f, cfg, now, 0, true)
	return sessions, err
}

func (s *Store) ListSessionsFilteredBounded(ctx context.Context, f SessionFilter, cfg Config, now time.Time, limit int, full bool) ([]Session, int, error) {
	where, args := sessionFilterWhere(f)
	derivedFilter := f.RuntimeState != "" || f.CacheState != ""
	bounded := !full && limit > 0
	query := `SELECT ` + sessionColumns + ` FROM sessions` + where + " ORDER BY created_at ASC, rowid ASC"
	queryArgs := args
	if bounded && !derivedFilter {
		query += " LIMIT ?"
		queryArgs = append(slices.Clone(args), limit+1)
	}
	rows, err := s.DB.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Session
	total := 0
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, 0, err
		}
		if f.RuntimeState != "" && EffectiveRuntimeState(sess) != f.RuntimeState {
			continue
		}
		if f.CacheState != "" && DeriveCacheState(sess, cfg, now) != f.CacheState {
			continue
		}
		total++
		if !bounded || len(out) < limit {
			out = append(out, sess)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if bounded && !derivedFilter && total > limit {
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`+where, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
	}
	return out, total, nil
}

func (s *Store) setMissingSessionKind(ctx context.Context, id, kind string) error {
	if kind == "" {
		return nil
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE sessions SET kind = ?, updated_at = ? WHERE id = ? AND kind = ''`, kind, s.nowUnix(), id); err != nil {
		return err
	}
	return s.syncSessionFTS(ctx, id)
}

func (s *Store) IncrementSessionWakeup(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET wakeup_count = wakeup_count + 1, last_activity_at = ?, updated_at = ?
		WHERE id = ?`, now, now, id)
	return err
}

func (s *Store) IncrementSessionCompaction(ctx context.Context, id string, at int64) (bool, error) {
	if id == "" {
		return false, nil
	}
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET compaction_count = compaction_count + 1,
		    last_compacted_at = ?,
		    runtime_state = ?,
		    last_activity_at = ?,
		    updated_at = ?
		WHERE id = ? AND runtime_state != ?`, at, RuntimeCompacting, at, now, id, RuntimeCompacting)
	if err != nil {
		return false, err
	}
	counted, err := res.RowsAffected()
	return counted > 0, err
}

func (s *Store) EndSessionCompaction(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET runtime_state = '', updated_at = ?
		WHERE id = ? AND runtime_state = ?`, s.nowUnix(), id, RuntimeCompacting)
	return err
}

func (s *Store) UpdateSessionSummary(ctx context.Context, id, summary, outcome string, pointers []string, offset int64, userTurns int, updatedAt int64) error {
	if pointers == nil {
		pointers = []string{}
	}
	pointersJSON, err := json.Marshal(pointers)
	if err != nil {
		return err
	}
	now := s.nowUnix()
	_, err = s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET summary = ?,
		    outcome = ?,
		    pointers_json = ?,
		    summary_offset = ?,
		    user_turn_count = CASE WHEN ? > user_turn_count THEN ? ELSE user_turn_count END,
		    summary_updated_at = ?,
		    summary_version = summary_version + 1,
		    updated_at = ?
		WHERE id = ?`,
		summary, outcome, string(pointersJSON), offset, userTurns, userTurns, updatedAt, now, id,
	)
	if err != nil {
		return err
	}
	return s.syncSessionFTS(ctx, id)
}

func (s *Store) ClaimSessionSummaryNotice(ctx context.Context, id string, at int64) (bool, error) {
	now := s.nowUnix()
	var claimed bool
	err := s.withSQLiteRetry(ctx, func() error {
		res, err := s.DB.ExecContext(ctx, `
			UPDATE sessions SET summary_notified_at = ?, updated_at = ?
			WHERE id = ? AND summary_notified_at = 0`, at, now, id)
		if err != nil {
			return err
		}
		rows, err := res.RowsAffected()
		claimed = rows > 0
		return err
	})
	return claimed, err
}

func (s *Store) releaseSessionSummaryNotice(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET summary_notified_at = 0, updated_at = ?
		WHERE id = ?`, s.nowUnix(), id)
	return err
}

func (s *Store) RecordSessionHookEvent(ctx context.Context, sess Session, incUserTurn, isTool, isTurnStop, isExit bool) error {
	if sess.ID == "" {
		return nil
	}
	now := s.nowUnix()
	if sess.Harness == "" {
		sess.Harness = HarnessClaude
	}
	if sess.Namespace == "" {
		sess.Namespace = DefaultNamespace
	}
	if sess.Host == "" {
		sess.Host, _ = os.Hostname()
	}
	if sess.LastActivityAt == 0 {
		sess.LastActivityAt = now
	}
	if err := s.UpsertSession(ctx, sess); err != nil {
		return err
	}
	var sets []string
	var args []any
	if sess.RuntimeState != "" {
		sets = append(sets, "runtime_state = ?")
		args = append(args, sess.RuntimeState)
	}
	if incUserTurn {
		sets = append(sets, "user_turn_count = user_turn_count + 1")
	}
	if isTool {
		sets = append(sets, "last_tool_at = ?")
		args = append(args, now)
	}
	if isTurnStop {
		sets = append(sets, "last_turn_stop_at = ?")
		args = append(args, now)
	}
	if isExit {
		sets = append(sets, "exited_at = ?")
		args = append(args, now)
	}
	sets = append(sets, "last_activity_at = ?", "updated_at = ?")
	args = append(args, now, now, sess.ID)
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil {
		return err
	}
	return s.syncSessionFTS(ctx, sess.ID)
}

func FormatChildSummaryDigest(sess Session) string {
	outcome := sess.Outcome
	if outcome == "" {
		outcome = OutcomeClaimedDone
	}
	header := fmt.Sprintf("Child %s summary (outcome=%s, harness=%s)", sess.ID, outcome, sess.Harness)
	status := lastAssistantMessage(sess.Harness, sess.Transcript)
	if status == "" {
		status = summaryWithoutSupersededTurns(sess.Summary)
	}
	maxStatusLines := maxChildDigestLines - 1
	pointerReserve := 0
	if len(sess.Pointers) > 0 {
		maxStatusLines--
		wholePointerLine := "\n" + childDigestPointerPrefix + strings.Join(sess.Pointers, childDigestPointerSeparator)
		pointerReserve = min(len(wholePointerLine), maxChildDigestPointerReserve)
	}
	digest := header
	status = firstNonBlankLines(strings.ToValidUTF8(status, ""), maxStatusLines)
	status = strings.TrimSpace(cutAtRuneBoundary(status, maxChildDigestBytes-len(header)-len("\n")-pointerReserve))
	if status != "" {
		digest += "\n" + status
	}
	if pointerLine := wholePointersWithin(sess.Pointers, maxChildDigestBytes-len(digest)-len("\n")); pointerLine != "" {
		digest += "\n" + pointerLine
	}
	return digest
}

func lastAssistantMessage(harness, transcript string) string {
	data, _, err := ReadTranscriptFromOffset(transcript, 0)
	if err != nil {
		return ""
	}
	last := ""
	for _, line := range strings.Split(data, "\n") {
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		_, assistant := spokenText(raw, extractEvent(harness, raw))
		if assistant = strings.TrimSpace(assistant); assistant != "" {
			last = assistant
		}
	}
	return last
}

func summaryWithoutSupersededTurns(summary string) string {
	var kept []string
	lastAssistant := -1
	for _, line := range strings.Split(summary, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, summaryUserPrefix) {
			continue
		}
		if strings.HasPrefix(line, summaryAssistantPrefix) {
			if lastAssistant >= 0 {
				kept[lastAssistant] = ""
			}
			lastAssistant = len(kept)
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func firstNonBlankLines(text string, limit int) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" && len(kept) < limit {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func cutAtRuneBoundary(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	end := max(maxBytes, 0)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

func wholePointersWithin(pointers []string, maxBytes int) string {
	line := ""
	for _, pointer := range pointers {
		next := line + childDigestPointerSeparator + pointer
		if line == "" {
			next = childDigestPointerPrefix + pointer
		}
		if len(next) <= maxBytes {
			line = next
		}
	}
	return line
}

func EnqueueAndDeliverChildDigest(ctx context.Context, store *Store, cfg Config, wr ResumeRunner, child Session, now time.Time) (Message, bool, error) {
	if child.ParentSessionID == "" {
		return Message{}, false, nil
	}
	claimed, err := store.ClaimSessionSummaryNotice(ctx, child.ID, now.Unix())
	if err != nil || !claimed {
		return Message{}, false, err
	}
	digest := FormatChildSummaryDigest(child)
	msg, err := store.SendMessage(ctx, child.Namespace, child.ID, child.ParentSessionID, child.JobID, "child_summary", digest)
	if err != nil {
		return Message{}, false, errors.Join(err, store.releaseSessionSummaryNotice(ctx, child.ID))
	}
	parent, err := store.GetSession(ctx, child.ParentSessionID)
	if err != nil {
		return msg, false, nil
	}
	parentState := EffectiveRuntimeState(parent)
	if parentState != RuntimeIdle {
		return msg, false, nil
	}
	if parent.Harness == HarnessCodex || wr == nil {
		return msg, false, nil
	}
	if err := WakeSessionForMessage(ctx, store, cfg, wr, parent, msg, now); err != nil {
		return msg, false, nil
	}
	return msg, true, nil
}

type RetryDecision struct {
	Mode       string
	CacheState string
	Reason     string
	SeedPrompt string
	Command    HarnessCommand
}

func DecideRetry(sess Session, cfg Config, message, effort string, now time.Time) (RetryDecision, error) {
	sessionID, err := harnessSessionID(sess.Harness, sess.ID)
	if err != nil {
		return RetryDecision{}, err
	}
	model, level, err := SelectModel(cfg, sess.Harness, sess.Model, effort)
	if err != nil {
		return RetryDecision{}, err
	}
	cacheState := DeriveCacheState(sess, cfg, now)
	runtimeState := EffectiveRuntimeState(sess)
	dec := RetryDecision{
		CacheState: cacheState,
	}
	switch {
	case runtimeState == RuntimeStuck:
		dec.Mode = RetryModeFreshWithSummary
		dec.Reason = "session is stuck"
	case cacheState == CacheBloated:
		dec.Mode = RetryModeFreshWithSummary
		dec.Reason = "session context is bloated past token limit"
	case cacheState == CacheLikelyCold:
		dec.Mode = RetryModeFreshWithSummary
		dec.Reason = "session cache is likely_cold"
	default:
		dec.Mode = RetryModeResume
		dec.Reason = "session cache is warm and within token bounds"
	}
	if dec.Mode == RetryModeResume {
		if message == "" {
			message = DefaultRetryMessage
		}
		hc, err := buildHeadlessResumeCommand(sess, sessionID, message, modelSelectionArgs(sess.Harness, model, level))
		if err != nil {
			return RetryDecision{}, err
		}
		dec.Command = hc
		return dec, nil
	}
	if sess.Model == "" {
		if _, err := ConfiguredModel(cfg, sess.Harness, TierCheap); err != nil {
			return RetryDecision{}, err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Continuing in a fresh session from %s (%s).\n", sessionID, dec.Reason)
	if sess.Outcome != "" {
		fmt.Fprintf(&b, "Previous outcome: %s\n", sess.Outcome)
	}
	if sess.Summary != "" {
		fmt.Fprintf(&b, "Summary:\n%s\n", strings.TrimSpace(sess.Summary))
	}
	if len(sess.Pointers) > 0 {
		fmt.Fprintf(&b, "Pointers: %s\n", strings.Join(sess.Pointers, ", "))
	}
	if message != "" {
		fmt.Fprintf(&b, "\nFollow-up:\n%s", message)
	}
	dec.SeedPrompt = b.String()
	hc, err := BuildStartCommand(sess.Harness, model, level, dec.SeedPrompt, "", cfg)
	if err != nil {
		return RetryDecision{}, err
	}
	dec.Command = hc
	return dec, nil
}

type ScannedSession struct {
	ID         string
	Harness    string
	Transcript string
}

func ScanTranscriptsInHome(home string) []ScannedSession {
	if home == "" {
		return nil
	}
	type scanRoot struct {
		harness string
		dir     string
	}
	roots := []scanRoot{
		{HarnessClaude, filepath.Join(home, ".claude", "projects")},
		{HarnessCodex, filepath.Join(home, ".codex", "sessions")},
		{HarnessAgy, filepath.Join(home, ".gemini", "antigravity-cli", "brain")},
		{HarnessAgy, filepath.Join(home, ".gemini", "antigravity")},
		{HarnessAgy, filepath.Join(home, ".agy")},
	}
	seen := map[string]bool{}
	var out []ScannedSession
	for _, root := range roots {
		info, err := os.Stat(root.dir)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if filepath.Ext(path) != ".jsonl" {
				return nil
			}
			id := scannedSessionID(root.harness, path)
			if id == "" || seen[id] {
				return nil
			}
			seen[id] = true
			out = append(out, ScannedSession{
				ID:         id,
				Harness:    root.harness,
				Transcript: path,
			})
			return nil
		})
	}
	return out
}

func scannedSessionID(harness, path string) string {
	name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if harness != HarnessAgy {
		return name
	}
	conversationDir, generated, found := strings.Cut(path, string(filepath.Separator)+".system_generated"+string(filepath.Separator))
	if !found {
		return name
	}
	id := filepath.Base(conversationDir)
	if generated == filepath.Join("logs", "transcript.jsonl") || generated == filepath.Join("logs", id+".jsonl") {
		return id
	}
	return ""
}

func ScanAndIndexSessions(ctx context.Context, store *Store, home, namespace, host string, now time.Time) (int, error) {
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return 0, err
		}
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	if host == "" {
		host, _ = os.Hostname()
	}
	found := ScanTranscriptsInHome(home)
	indexed := 0
	for _, item := range found {
		if existing, err := store.GetSession(ctx, item.ID); err == nil {
			if existing.Kind == "" {
				origin, err := readTranscriptOrigin(item.Transcript)
				if err != nil {
					return indexed, err
				}
				if err := store.setMissingSessionKind(ctx, item.ID, origin.sessionKind()); err != nil {
					return indexed, err
				}
			}
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return indexed, err
		}
		data, err := os.ReadFile(item.Transcript)
		if err != nil {
			continue
		}
		userTurns := CountUserTurnsInSlice(item.Harness, string(data))
		origin, err := readTranscriptOrigin(item.Transcript)
		if err != nil {
			return indexed, err
		}
		sess := Session{
			Kind:          origin.sessionKind(),
			ID:            item.ID,
			Namespace:     namespace,
			Harness:       item.Harness,
			Transcript:    item.Transcript,
			Host:          host,
			UserTurnCount: userTurns,
			Pointers:      ExtractPointers(string(data)),
		}
		if sum, parseErr := ParseTranscript(item.Harness, item.Transcript, now, 0, false); parseErr == nil {
			if !sum.StartedAt.IsZero() {
				sess.StartedAt = sum.StartedAt.Unix()
			}
			if !sum.LastEntryAt.IsZero() {
				sess.LastEntryAt = sum.LastEntryAt.Unix()
				sess.LastActivityAt = sum.LastEntryAt.Unix()
			}
			sess.LastAction = sum.LastAction
			sess.LastEntryCount = sum.EntryCount
			sess.State = sum.State
			sess.FirstPrompt = sum.FirstPrompt
		}
		if userTurns < 2 {
			sess.Outcome = OutcomeTrivial
		}
		sess, err = withAgyTranscriptCounts(sess)
		if err != nil {
			return indexed, err
		}
		if err := store.UpsertSession(ctx, sess); err != nil {
			return indexed, err
		}
		indexed++
	}
	return indexed, nil
}

type CatalogRow struct {
	ID              string   `json:"id"`
	Namespace       string   `json:"namespace,omitempty"`
	Harness         string   `json:"harness"`
	Kind            string   `json:"kind,omitempty"`
	Host            string   `json:"host,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	ParentSessionID string   `json:"parent_session_id,omitempty"`
	ForkedFrom      string   `json:"forked_from,omitempty"`
	SupersededBy    string   `json:"superseded_by,omitempty"`
	PermissionMode  string   `json:"permission_mode,omitempty"`
	PeerSocket      string   `json:"peer_socket,omitempty"`
	Family          string   `json:"family,omitempty"`
	Model           string   `json:"model,omitempty"`
	Provider        string   `json:"provider,omitempty"`
	CacheMode       string   `json:"cache_mode,omitempty"`
	RuntimeState    string   `json:"runtime_state,omitempty"`
	State           string   `json:"state,omitempty"`
	Outcome         string   `json:"outcome,omitempty"`
	Summary         string   `json:"summary,omitempty"`
	Pointers        []string `json:"pointers,omitempty"`
	FirstPrompt     string   `json:"first_prompt,omitempty"`
	WakeupCount     int      `json:"wakeup_count,omitempty"`
	CompactionCount int      `json:"compaction_count,omitempty"`
	UserTurnCount   int      `json:"user_turn_count,omitempty"`
	InputTokens     int64    `json:"input_tokens,omitempty"`
	OutputTokens    int64    `json:"output_tokens,omitempty"`
	ContextTokens   int64    `json:"context_tokens,omitempty"`
	StartedAt       int64    `json:"started_at,omitempty"`
	LastActivityAt  int64    `json:"last_activity_at,omitempty"`
	LastTurnStopAt  int64    `json:"last_turn_stop_at,omitempty"`
	ExitedAt        int64    `json:"exited_at,omitempty"`
	IsBase          bool     `json:"is_base,omitempty"`
	UpdatedAt       int64    `json:"updated_at,omitempty"`

	AliasRecords []CatalogAlias `json:"alias_records,omitempty"`
}

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{12,}`),
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{12,}`),
	regexp.MustCompile(`(?i)(api[_-]?key|secret|password|token)\s*[:=]\s*["']?[A-Za-z0-9._\-/+]{8,}["']?`),
}

func RedactSecrets(s string) string {
	out := s
	for _, re := range secretPatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}

func SessionToCatalogRow(sess Session) CatalogRow {
	var pointers []string
	if len(sess.Pointers) > 0 {
		pointers = make([]string, len(sess.Pointers))
		for i, p := range sess.Pointers {
			pointers[i] = RedactSecrets(p)
		}
	}
	var exitedAt int64
	if sess.ExitedAt.Valid {
		exitedAt = sess.ExitedAt.Int64
	}
	return CatalogRow{
		ID:              sess.ID,
		Namespace:       sess.Namespace,
		Harness:         sess.Harness,
		Kind:            sess.Kind,
		Host:            sess.Host,
		Cwd:             sess.Cwd,
		ParentSessionID: sess.ParentSessionID,
		ForkedFrom:      sess.ForkedFrom,
		SupersededBy:    sess.SupersededBy,
		PermissionMode:  sess.PermissionMode,
		PeerSocket:      sess.PeerSocket,
		Family:          sess.Family,
		Model:           sess.Model,
		Provider:        sess.Provider,
		CacheMode:       sess.CacheMode,
		RuntimeState:    sess.RuntimeState,
		State:           sess.State,
		Outcome:         sess.Outcome,
		Summary:         RedactSecrets(sess.Summary),
		Pointers:        pointers,
		FirstPrompt:     RedactSecrets(sess.FirstPrompt),
		WakeupCount:     sess.WakeupCount,
		CompactionCount: sess.CompactionCount,
		UserTurnCount:   sess.UserTurnCount,
		InputTokens:     sess.InputTokens,
		OutputTokens:    sess.OutputTokens,
		ContextTokens:   sess.ContextTokens,
		StartedAt:       sess.StartedAt,
		LastActivityAt:  sess.LastActivityAt,
		LastTurnStopAt:  sess.LastTurnStopAt,
		ExitedAt:        exitedAt,
		IsBase:          sess.IsBase,
		UpdatedAt:       sess.UpdatedAt,
	}
}

func (s *Store) ExportCatalogRows(ctx context.Context, namespace string) ([]CatalogRow, error) {
	sessions, err := s.ListSessions(ctx, namespace)
	if err != nil {
		return nil, err
	}
	rows := make([]CatalogRow, 0, len(sessions))
	for _, sess := range sessions {
		rows = append(rows, SessionToCatalogRow(sess))
	}
	if err := s.attachAliasRecords(ctx, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Store) ImportCatalogRows(ctx context.Context, rows []CatalogRow) (int, error) {
	count := 0
	for _, r := range rows {
		if r.ID == "" || !ValidHarness(r.Harness) {
			continue
		}
		var exited sql.NullInt64
		if r.ExitedAt > 0 {
			exited = sql.NullInt64{Int64: r.ExitedAt, Valid: true}
		}
		pointers := make([]string, len(r.Pointers))
		for i, p := range r.Pointers {
			pointers[i] = RedactSecrets(p)
		}
		sess := Session{
			ID:              r.ID,
			Namespace:       r.Namespace,
			Harness:         r.Harness,
			Kind:            r.Kind,
			Host:            r.Host,
			Cwd:             r.Cwd,
			ParentSessionID: r.ParentSessionID,
			ForkedFrom:      r.ForkedFrom,
			SupersededBy:    r.SupersededBy,
			PermissionMode:  r.PermissionMode,
			PeerSocket:      r.PeerSocket,
			Family:          r.Family,
			Model:           r.Model,
			Provider:        r.Provider,
			CacheMode:       r.CacheMode,
			RuntimeState:    r.RuntimeState,
			State:           r.State,
			Outcome:         r.Outcome,
			Summary:         RedactSecrets(r.Summary),
			Pointers:        pointers,
			FirstPrompt:     RedactSecrets(r.FirstPrompt),
			WakeupCount:     r.WakeupCount,
			CompactionCount: r.CompactionCount,
			UserTurnCount:   r.UserTurnCount,
			InputTokens:     r.InputTokens,
			OutputTokens:    r.OutputTokens,
			ContextTokens:   r.ContextTokens,
			StartedAt:       r.StartedAt,
			LastActivityAt:  r.LastActivityAt,
			LastTurnStopAt:  r.LastTurnStopAt,
			ExitedAt:        exited,
			IsBase:          r.IsBase,
		}
		if err := s.importSession(ctx, sess); err != nil {
			return count, err
		}
		if err := s.importAliases(ctx, r.ID, r.AliasRecords); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (s *Store) importSession(ctx context.Context, incoming Session) error {
	before, beforeErr := s.GetSession(ctx, incoming.ID)
	if beforeErr != nil && !errors.Is(beforeErr, sql.ErrNoRows) {
		return beforeErr
	}
	if err := s.UpsertSession(ctx, incoming); err != nil {
		return err
	}
	if beforeErr != nil {
		return nil
	}
	after, err := s.GetSession(ctx, incoming.ID)
	if err != nil {
		return err
	}
	unchanged := SessionToCatalogRow(after)
	unchanged.UpdatedAt = before.UpdatedAt
	if !reflect.DeepEqual(SessionToCatalogRow(before), unchanged) {
		return nil
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE sessions SET updated_at = ? WHERE id = ?`, before.UpdatedAt, incoming.ID)
	return err
}

func CatalogRowsSince(rows []CatalogRow, since int64) []CatalogRow {
	return slices.DeleteFunc(rows, func(row CatalogRow) bool { return row.UpdatedAt < since })
}

func newestUpdate(rows []CatalogRow, floor int64) int64 {
	for _, row := range rows {
		floor = max(floor, row.UpdatedAt)
	}
	return floor
}

func SyncCatalogWithHost(ctx context.Context, store *Store, sshRunner SSHRunner, host HostConfig, push, pull bool) (int, int, error) {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	if host.SSH == "" {
		return 0, 0, fmt.Errorf("host %q has no ssh destination", host.Name)
	}
	pushed := 0
	pulled := 0
	pushedUntil, pulledUntil, err := store.catalogSyncMarks(ctx, host.SSH)
	if err != nil {
		return 0, 0, err
	}
	if push {
		rows, err := store.ExportCatalogRows(ctx, "")
		if err != nil {
			return 0, 0, err
		}
		rows = CatalogRowsSince(rows, pushedUntil)
		if len(rows) > 0 {
			payload, err := json.Marshal(rows)
			if err != nil {
				return 0, 0, err
			}
			if _, err := sshRunner.RunSSH(ctx, host.SSH, []string{"rel", "sessions", "import"}, bytes.NewReader(payload)); err != nil {
				return 0, 0, err
			}
			pushed = len(rows)
			pushedUntil = newestUpdate(rows, pushedUntil)
			if err := store.saveCatalogSyncMarks(ctx, host.SSH, pushedUntil, pulledUntil); err != nil {
				return pushed, 0, err
			}
		}
	}
	if pull {
		export := []string{"rel", "sessions", "export"}
		if pulledUntil > 0 {
			export = append(export, "--since", strconv.FormatInt(pulledUntil, 10))
		}
		data, err := sshRunner.RunSSH(ctx, host.SSH, export, nil)
		if err != nil {
			return pushed, 0, err
		}
		var rows []CatalogRow
		if err := json.Unmarshal(bytes.TrimSpace(data), &rows); err != nil {
			return pushed, 0, fmt.Errorf("parse remote catalog export: %w", err)
		}
		n, err := store.ImportCatalogRows(ctx, rows)
		if err != nil {
			return pushed, 0, err
		}
		pulled = n
		if err := store.saveCatalogSyncMarks(ctx, host.SSH, pushedUntil, newestUpdate(rows, pulledUntil)); err != nil {
			return pushed, pulled, err
		}
	}
	return pushed, pulled, nil
}
