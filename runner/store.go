package runner

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sqlite "modernc.org/sqlite"
)

const (
	JobStatusQueued      = "queued"
	JobStatusRunning     = "running"
	JobStatusFinished    = "finished"
	JobStatusFailed      = "failed"
	JobStatusUnreachable = "unreachable"

	JobCheckUnchecked = "unchecked"
	JobCheckPass      = "pass"
	JobCheckFail      = "fail"

	PromiseStatusOpen = "open"
	PromiseStatusDone = "done"

	DefaultNamespace = "default"

	maxStoreConnections    = 1
	sqliteBusyCode         = 5
	sqliteLockedCode       = 6
	sqliteBusyInitialDelay = 10 * time.Millisecond
	sqliteBusyMaxDelay     = 200 * time.Millisecond
	sqliteBusyMaxAttempts  = 10

	schemaVersion = 11
)

type CheckResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exit_code"`
}

type Message struct {
	ID              string
	Namespace       string
	SenderSessionID string
	SessionID       string
	JobID           string
	Kind            string
	Body            string
	AttachmentsDir  string
	NeedsOwner      bool
	Wake            bool
	CreatedAt       int64
	DeliveredAt     sql.NullInt64
}

type Promise struct {
	ID        string
	Namespace string
	SessionID string
	JobID     string
	Status    string
	Body      string
	CreatedAt int64
	UpdatedAt int64
}

type Store struct {
	DB   *sql.DB
	Now  func() time.Time
	Path string

	AliasPeers *AliasPeers

	notifyMu sync.Mutex
	notifyCh chan struct{}
}

func (s *Store) JobChanged() <-chan struct{} {
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	if s.notifyCh == nil {
		s.notifyCh = make(chan struct{})
	}
	return s.notifyCh
}

func (s *Store) wakePath() string {
	if s.Path == "" {
		return ""
	}
	return s.Path + ".wake"
}

func (s *Store) readWakeToken() string {
	path := s.wakePath()
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *Store) notifyJobChanged() {
	s.notifyMu.Lock()
	ch := s.notifyCh
	s.notifyCh = nil
	s.notifyMu.Unlock()
	if ch != nil {
		close(ch)
	}
	if path := s.wakePath(); path != "" {
		var token [8]byte
		_, _ = rand.Read(token[:])
		_ = os.WriteFile(path, token[:], 0o644)
	}
}

type Capability struct {
	Host          string
	Name          string
	MaxConcurrent int
	CreatedAt     int64
}

type Job struct {
	ID                string
	Namespace         string
	Capability        string
	Command           []string
	Cwd               string
	Status            string
	ExitCode          sql.NullInt64
	Result            string
	Idempotent        bool
	ParentSessionID   string
	SessionID         string
	Tier              string
	Depth             int
	WarnDepthExceeded bool
	PID               sql.NullInt64
	PGID              sql.NullInt64
	ProcStartTime     string
	LeaseExpiresAt    sql.NullInt64
	WakeSent          bool
	Host              string
	Account           string
	WaitReason        string
	AttachmentsDir    string
	Checks            []string
	CheckStatus       string
	CheckResults      []CheckResult
	Env               map[string]string
	Timeout           time.Duration
	CreatedAt         int64
	StartedAt         sql.NullInt64
	FinishedAt        sql.NullInt64
	UpdatedAt         int64
}

type Session struct {
	ID                          string
	Namespace                   string
	Harness                     string
	Transcript                  string
	JobID                       string
	ParentSessionID             string
	Family                      string
	Model                       string
	Depth                       int
	Host                        string
	StartedAt                   int64
	LastCheckedAt               int64
	LastAction                  string
	LastEntryAt                 int64
	LastEntryCount              int
	State                       string
	StuckClearedAt              int64
	StuckClearedCount           int
	StuckClearedTime            int64
	StuckNotifiedAt             int64
	LastPingAt                  int64
	LastPingEntryCount          int
	LastPingEntryAt             int64
	StartedByRel                bool
	RelajoMCP                   bool
	PID                         sql.NullInt64
	PGID                        sql.NullInt64
	ProcStartTime               string
	Cwd                         string
	FirstPrompt                 string
	ExitedAt                    sql.NullInt64
	LastCompactedAt             int64
	IsBase                      bool
	ForkedFrom                  string
	SupersededBy                string
	PermissionMode              string
	PeerSocket                  string
	Kind                        string
	RuntimeState                string
	WakeupCount                 int
	CompactionCount             int
	UserTurnCount               int
	InputTokens                 int64
	OutputTokens                int64
	ContextTokens               int64
	Provider                    string
	CacheMode                   string
	ModelSwitchedAt             int64
	PlannerExecutorSwitchedAt   int64
	Summary                     string
	Outcome                     string
	Pointers                    []string
	SummaryOffset               int64
	SummaryUpdatedAt            int64
	SummaryNotifiedAt           int64
	SummaryVersion              int
	LastToolAt                  int64
	LastTurnStopAt              int64
	LastActivityAt              int64
	CommitmentOffset            int64
	CommitmentLine              int
	LastInjectedCompactionCount int
	LastInjectedCompactionAt    int64
	CreatedAt                   int64
	UpdatedAt                   int64
}

func OpenStore(path string) (*Store, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_txlock=immediate", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(maxStoreConnections)
	if err := migrateStore(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{
		DB:   db,
		Now:  time.Now,
		Path: path,
	}, nil
}

func IsSQLiteBusyError(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	code := sqliteErr.Code() & 0xff
	return code == sqliteBusyCode || code == sqliteLockedCode
}

func (s *Store) withSQLiteRetry(ctx context.Context, fn func() error) error {
	delay := sqliteBusyInitialDelay
	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil || !IsSQLiteBusyError(err) || attempt >= sqliteBusyMaxAttempts {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay = min(delay*2, sqliteBusyMaxDelay)
	}
}

func (s *Store) Close() error {
	if s == nil || s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

func (s *Store) nowUnix() int64 {
	if s.Now != nil {
		return s.Now().Unix()
	}
	return time.Now().Unix()
}

func migrateStore(db *sql.DB) (err error) {
	var recordedVersion int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&recordedVersion); err != nil {
		return err
	}
	if recordedVersion >= schemaVersion {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if rollbackErr := tx.Rollback(); !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	if err := applySchema(tx); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func applySchema(tx *sql.Tx) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS hosts (
			name TEXT PRIMARY KEY,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS capabilities (
			host TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			max_concurrent INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (host, name)
		)`,
		`CREATE TABLE IF NOT EXISTS host_snapshots (
			host TEXT PRIMARY KEY,
			os TEXT NOT NULL,
			arch TEXT NOT NULL,
			cpu_cores INTEGER NOT NULL,
			total_memory_bytes INTEGER NOT NULL,
			free_memory_bytes INTEGER NOT NULL DEFAULT 0,
			free_disk_bytes INTEGER NOT NULL,
			load_average REAL NOT NULL DEFAULT 0,
			active_workers INTEGER NOT NULL DEFAULT 0,
			rtt_millis INTEGER NOT NULL DEFAULT 0,
			agent_clis_json TEXT NOT NULL DEFAULT '[]',
			runtimes_json TEXT NOT NULL DEFAULT '[]',
			probed_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS dispatch_refusals (
			id TEXT PRIMARY KEY,
			host TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			capability TEXT NOT NULL,
			reason TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS meters (
			id TEXT PRIMARY KEY,
			scope TEXT NOT NULL,
			value INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS usage_readings (
			account TEXT NOT NULL,
			harness TEXT NOT NULL,
			window_name TEXT NOT NULL,
			remaining_fraction REAL NOT NULL,
			reset_at INTEGER NOT NULL DEFAULT 0,
			read_at INTEGER NOT NULL,
			PRIMARY KEY (account, window_name)
		)`,
		`CREATE TABLE IF NOT EXISTS usage_errors (
			account TEXT PRIMARY KEY,
			last_error TEXT NOT NULL,
			failed_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			harness TEXT NOT NULL,
			transcript TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			parent_session_id TEXT NOT NULL DEFAULT '',
			family TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			depth INTEGER NOT NULL DEFAULT 0,
			host TEXT NOT NULL DEFAULT '',
			started_at INTEGER NOT NULL DEFAULT 0,
			last_checked_at INTEGER NOT NULL DEFAULT 0,
			last_action TEXT NOT NULL DEFAULT '',
			last_entry_at INTEGER NOT NULL DEFAULT 0,
			last_entry_count INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL DEFAULT '',
			stuck_cleared_at INTEGER NOT NULL DEFAULT 0,
			stuck_cleared_count INTEGER NOT NULL DEFAULT 0,
			stuck_cleared_entry_at INTEGER NOT NULL DEFAULT 0,
			stuck_notified_at INTEGER NOT NULL DEFAULT 0,
			last_ping_at INTEGER NOT NULL DEFAULT 0,
			last_ping_entry_count INTEGER NOT NULL DEFAULT 0,
			last_ping_entry_at INTEGER NOT NULL DEFAULT 0,
			started_by_rel INTEGER NOT NULL DEFAULT 0,
			pid INTEGER,
			pgid INTEGER,
			proc_start_time TEXT NOT NULL DEFAULT '',
			cwd TEXT NOT NULL DEFAULT '',
			first_prompt TEXT NOT NULL DEFAULT '',
			exited_at INTEGER,
			last_compacted_at INTEGER NOT NULL DEFAULT 0,
			is_base INTEGER NOT NULL DEFAULT 0,
			forked_from TEXT NOT NULL DEFAULT '',
			superseded_by TEXT NOT NULL DEFAULT '',
			permission_mode TEXT NOT NULL DEFAULT '',
			peer_socket TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			runtime_state TEXT NOT NULL DEFAULT '',
			wakeup_count INTEGER NOT NULL DEFAULT 0,
			compaction_count INTEGER NOT NULL DEFAULT 0,
			user_turn_count INTEGER NOT NULL DEFAULT 0,
			input_tokens INTEGER NOT NULL DEFAULT 0,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			context_tokens INTEGER NOT NULL DEFAULT 0,
			provider TEXT NOT NULL DEFAULT '',
			cache_mode TEXT NOT NULL DEFAULT '',
			model_switched_at INTEGER NOT NULL DEFAULT 0,
			planner_executor_switched_at INTEGER NOT NULL DEFAULT 0,
			summary TEXT NOT NULL DEFAULT '',
			outcome TEXT NOT NULL DEFAULT '',
			pointers_json TEXT NOT NULL DEFAULT '[]',
			summary_offset INTEGER NOT NULL DEFAULT 0,
			summary_updated_at INTEGER NOT NULL DEFAULT 0,
			summary_notified_at INTEGER NOT NULL DEFAULT 0,
			summary_version INTEGER NOT NULL DEFAULT 0,
			last_tool_at INTEGER NOT NULL DEFAULT 0,
			last_turn_stop_at INTEGER NOT NULL DEFAULT 0,
			last_activity_at INTEGER NOT NULL DEFAULT 0,
			commitment_offset INTEGER NOT NULL DEFAULT 0,
			commitment_line INTEGER NOT NULL DEFAULT 0,
			last_injected_compaction_count INTEGER NOT NULL DEFAULT 0,
			last_injected_compaction_at INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS sessions_fts USING fts5(
			id,
			harness,
			host,
			cwd,
			kind,
			outcome,
			first_prompt,
			summary,
			pointers,
			family,
			model,
			tokenize="unicode61 tokenchars '._-:/'"
		)`,
		`CREATE TABLE IF NOT EXISTS transcript_scans (
			path TEXT NOT NULL,
			harness TEXT NOT NULL,
			scanned_bytes INTEGER NOT NULL,
			scanned_tail BLOB NOT NULL,
			compactions INTEGER NOT NULL,
			last_compaction_at INTEGER NOT NULL,
			user_turns INTEGER NOT NULL,
			PRIMARY KEY (path, harness)
		)`,
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			capability TEXT NOT NULL,
			command_json TEXT NOT NULL,
			cwd TEXT NOT NULL,
			status TEXT NOT NULL,
			exit_code INTEGER,
			result TEXT NOT NULL DEFAULT '',
			idempotent INTEGER NOT NULL DEFAULT 0,
			parent_session_id TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL DEFAULT '',
			tier TEXT NOT NULL DEFAULT '',
			depth INTEGER NOT NULL DEFAULT 0,
			warn_depth_exceeded INTEGER NOT NULL DEFAULT 0,
			pid INTEGER,
			pgid INTEGER,
			proc_start_time TEXT NOT NULL DEFAULT '',
			lease_expires_at INTEGER,
			wake_sent INTEGER NOT NULL DEFAULT 0,
			host TEXT NOT NULL DEFAULT '',
			account TEXT NOT NULL DEFAULT '',
			wait_reason TEXT NOT NULL DEFAULT '',
			attachments_dir TEXT NOT NULL DEFAULT '',
			checks_json TEXT NOT NULL DEFAULT '[]',
			check_status TEXT NOT NULL DEFAULT 'unchecked',
			check_results_json TEXT NOT NULL DEFAULT '[]',
			env_json TEXT NOT NULL DEFAULT '{}',
			timeout_ms INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			started_at INTEGER,
			finished_at INTEGER,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS session_aliases (
			name TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			cleared INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS alias_launches (
			launch_id TEXT PRIMARY KEY
		)`,
		`CREATE TABLE IF NOT EXISTS session_hosts (
			session_id TEXT PRIMARY KEY,
			host TEXT NOT NULL,
			namespace TEXT NOT NULL,
			harness TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS conversation_roots (
			conversation_id TEXT PRIMARY KEY,
			root_id TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS catalog_sync (
			destination TEXT PRIMARY KEY,
			pushed_until INTEGER NOT NULL DEFAULT 0,
			pulled_until INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			sender_session_id TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			body TEXT NOT NULL,
			attachments_dir TEXT NOT NULL DEFAULT '',
			needs_owner INTEGER NOT NULL DEFAULT 0,
			wake INTEGER NOT NULL DEFAULT 0,
			wake_claim_pid INTEGER NOT NULL DEFAULT 0,
			wake_claim_start TEXT NOT NULL DEFAULT '',
			wake_failures INTEGER NOT NULL DEFAULT 0,
			wake_retry_at_ms INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			delivered_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS handoffs (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			message_id TEXT NOT NULL DEFAULT '',
			from_session_id TEXT NOT NULL DEFAULT '',
			to_session_id TEXT NOT NULL,
			then_notify_session_id TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'open',
			proof TEXT NOT NULL DEFAULT '',
			pointers_json TEXT NOT NULL DEFAULT '[]',
			result_message_id TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			completed_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS remote_host_names (
			alias TEXT PRIMARY KEY,
			ssh TEXT NOT NULL,
			hostname TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS promises (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			session_id TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			body TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS commitments (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			session_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'open',
			verbatim TEXT NOT NULL,
			topic TEXT NOT NULL DEFAULT '',
			locator_path TEXT NOT NULL DEFAULT '',
			locator_line INTEGER NOT NULL DEFAULT 0,
			locator_offset INTEGER NOT NULL DEFAULT 0,
			source_role TEXT NOT NULL DEFAULT 'user',
			superseded_by TEXT NOT NULL DEFAULT '',
			proof_type TEXT NOT NULL DEFAULT '',
			proof_ref TEXT NOT NULL DEFAULT '',
			proof_note TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_commitments_session_status ON commitments(session_id, status)`,
		`CREATE TABLE IF NOT EXISTS events (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			session_id TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			harness TEXT NOT NULL DEFAULT '',
			tier TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			detail_json TEXT NOT NULL DEFAULT '{}',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_events_created_at ON events(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_events_kind_created ON events(kind, created_at)`,
		`CREATE TABLE IF NOT EXISTS guard_overrides (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			command TEXT NOT NULL,
			rule TEXT NOT NULL DEFAULT '',
			reason TEXT NOT NULL DEFAULT '',
			approved_by TEXT NOT NULL,
			expires_at INTEGER,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_guard_overrides_command ON guard_overrides(command)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	if err := ensureCapabilitiesSchema(tx); err != nil {
		return err
	}
	if err := ensureSessionColumns(tx); err != nil {
		return err
	}
	if err := ensureJobColumns(tx); err != nil {
		return err
	}
	if err := ensureMessageColumns(tx); err != nil {
		return err
	}
	if err := ensureHostSnapshotColumns(tx); err != nil {
		return err
	}
	if err := ensureSessionsFTSPointerValues(tx); err != nil {
		return err
	}
	return ensureQueryIndexes(tx)
}

const sessionsFTSPointerValuesVersion = 1

func ensureSessionsFTSPointerValues(tx *sql.Tx) error {
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version >= sessionsFTSPointerValuesVersion {
		return nil
	}
	for _, stmt := range []string{
		`DELETE FROM sessions_fts`,
		insertSessionsFTS,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func ensureQueryIndexes(tx *sql.Tx) error {
	stmts := []string{
		`DROP INDEX IF EXISTS idx_sessions_stats_covering`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_state_host ON sessions(state, host)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_host ON sessions(host)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_job_id ON sessions(job_id)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_stats ON sessions(job_id, namespace, harness, created_at, compaction_count,
			usage_input_tokens, usage_output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, cost_usd)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_parent_session_id ON sessions(parent_session_id)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_created_at ON sessions(created_at ASC)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_updated_at ON sessions(updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_last_seen ON sessions(MAX(last_activity_at, last_entry_at, started_at, created_at) DESC, created_at ASC)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_activity ON sessions(` + sessionActivitySQL + `)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_status_host_lease ON jobs(status, host, lease_expires_at)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_session_id ON jobs(session_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_session_delivered ON messages(session_id, delivered_at)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func ensureJobColumns(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(jobs)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"host", `ALTER TABLE jobs ADD COLUMN host TEXT NOT NULL DEFAULT ''`},
		{"account", `ALTER TABLE jobs ADD COLUMN account TEXT NOT NULL DEFAULT ''`},
		{"wait_reason", `ALTER TABLE jobs ADD COLUMN wait_reason TEXT NOT NULL DEFAULT ''`},
		{"attachments_dir", `ALTER TABLE jobs ADD COLUMN attachments_dir TEXT NOT NULL DEFAULT ''`},
		{"checks_json", `ALTER TABLE jobs ADD COLUMN checks_json TEXT NOT NULL DEFAULT '[]'`},
		{"check_status", `ALTER TABLE jobs ADD COLUMN check_status TEXT NOT NULL DEFAULT 'unchecked'`},
		{"check_results_json", `ALTER TABLE jobs ADD COLUMN check_results_json TEXT NOT NULL DEFAULT '[]'`},
		{"input_tokens", `ALTER TABLE jobs ADD COLUMN input_tokens INTEGER`},
		{"output_tokens", `ALTER TABLE jobs ADD COLUMN output_tokens INTEGER`},
		{"cache_read_tokens", `ALTER TABLE jobs ADD COLUMN cache_read_tokens INTEGER`},
		{"cache_write_tokens", `ALTER TABLE jobs ADD COLUMN cache_write_tokens INTEGER`},
		{"reasoning_tokens", `ALTER TABLE jobs ADD COLUMN reasoning_tokens INTEGER`},
		{"cost_usd", `ALTER TABLE jobs ADD COLUMN cost_usd REAL`},
		{"env_json", `ALTER TABLE jobs ADD COLUMN env_json TEXT NOT NULL DEFAULT '{}'`},
		{"timeout_ms", `ALTER TABLE jobs ADD COLUMN timeout_ms INTEGER NOT NULL DEFAULT 0`},
		{"boot_id", `ALTER TABLE jobs ADD COLUMN boot_id TEXT NOT NULL DEFAULT ''`},
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := tx.Exec(add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureSessionColumns(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(sessions)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"started_by_rel", `ALTER TABLE sessions ADD COLUMN started_by_rel INTEGER NOT NULL DEFAULT 0`},
		{"pid", `ALTER TABLE sessions ADD COLUMN pid INTEGER`},
		{"pgid", `ALTER TABLE sessions ADD COLUMN pgid INTEGER`},
		{"proc_start_time", `ALTER TABLE sessions ADD COLUMN proc_start_time TEXT NOT NULL DEFAULT ''`},
		{"cwd", `ALTER TABLE sessions ADD COLUMN cwd TEXT NOT NULL DEFAULT ''`},
		{"first_prompt", `ALTER TABLE sessions ADD COLUMN first_prompt TEXT NOT NULL DEFAULT ''`},
		{"exited_at", `ALTER TABLE sessions ADD COLUMN exited_at INTEGER`},
		{"last_compacted_at", `ALTER TABLE sessions ADD COLUMN last_compacted_at INTEGER NOT NULL DEFAULT 0`},
		{"is_base", `ALTER TABLE sessions ADD COLUMN is_base INTEGER NOT NULL DEFAULT 0`},
		{"forked_from", `ALTER TABLE sessions ADD COLUMN forked_from TEXT NOT NULL DEFAULT ''`},
		{"superseded_by", `ALTER TABLE sessions ADD COLUMN superseded_by TEXT NOT NULL DEFAULT ''`},
		{"permission_mode", `ALTER TABLE sessions ADD COLUMN permission_mode TEXT NOT NULL DEFAULT ''`},
		{"peer_socket", `ALTER TABLE sessions ADD COLUMN peer_socket TEXT NOT NULL DEFAULT ''`},
		{"stuck_notified_at", `ALTER TABLE sessions ADD COLUMN stuck_notified_at INTEGER NOT NULL DEFAULT 0`},
		{"kind", `ALTER TABLE sessions ADD COLUMN kind TEXT NOT NULL DEFAULT ''`},
		{"runtime_state", `ALTER TABLE sessions ADD COLUMN runtime_state TEXT NOT NULL DEFAULT ''`},
		{"wakeup_count", `ALTER TABLE sessions ADD COLUMN wakeup_count INTEGER NOT NULL DEFAULT 0`},
		{"compaction_count", `ALTER TABLE sessions ADD COLUMN compaction_count INTEGER NOT NULL DEFAULT 0`},
		{"user_turn_count", `ALTER TABLE sessions ADD COLUMN user_turn_count INTEGER NOT NULL DEFAULT 0`},
		{"input_tokens", `ALTER TABLE sessions ADD COLUMN input_tokens INTEGER NOT NULL DEFAULT 0`},
		{"output_tokens", `ALTER TABLE sessions ADD COLUMN output_tokens INTEGER NOT NULL DEFAULT 0`},
		{"context_tokens", `ALTER TABLE sessions ADD COLUMN context_tokens INTEGER NOT NULL DEFAULT 0`},
		{"provider", `ALTER TABLE sessions ADD COLUMN provider TEXT NOT NULL DEFAULT ''`},
		{"cache_mode", `ALTER TABLE sessions ADD COLUMN cache_mode TEXT NOT NULL DEFAULT ''`},
		{"model_switched_at", `ALTER TABLE sessions ADD COLUMN model_switched_at INTEGER NOT NULL DEFAULT 0`},
		{"planner_executor_switched_at", `ALTER TABLE sessions ADD COLUMN planner_executor_switched_at INTEGER NOT NULL DEFAULT 0`},
		{"summary", `ALTER TABLE sessions ADD COLUMN summary TEXT NOT NULL DEFAULT ''`},
		{"outcome", `ALTER TABLE sessions ADD COLUMN outcome TEXT NOT NULL DEFAULT ''`},
		{"pointers_json", `ALTER TABLE sessions ADD COLUMN pointers_json TEXT NOT NULL DEFAULT '[]'`},
		{"summary_offset", `ALTER TABLE sessions ADD COLUMN summary_offset INTEGER NOT NULL DEFAULT 0`},
		{"summary_updated_at", `ALTER TABLE sessions ADD COLUMN summary_updated_at INTEGER NOT NULL DEFAULT 0`},
		{"summary_notified_at", `ALTER TABLE sessions ADD COLUMN summary_notified_at INTEGER NOT NULL DEFAULT 0`},
		{"summary_version", `ALTER TABLE sessions ADD COLUMN summary_version INTEGER NOT NULL DEFAULT 0`},
		{"last_tool_at", `ALTER TABLE sessions ADD COLUMN last_tool_at INTEGER NOT NULL DEFAULT 0`},
		{"last_turn_stop_at", `ALTER TABLE sessions ADD COLUMN last_turn_stop_at INTEGER NOT NULL DEFAULT 0`},
		{"last_activity_at", `ALTER TABLE sessions ADD COLUMN last_activity_at INTEGER NOT NULL DEFAULT 0`},
		{"commitment_offset", `ALTER TABLE sessions ADD COLUMN commitment_offset INTEGER NOT NULL DEFAULT 0`},
		{"commitment_line", `ALTER TABLE sessions ADD COLUMN commitment_line INTEGER NOT NULL DEFAULT 0`},
		{"last_injected_compaction_count", `ALTER TABLE sessions ADD COLUMN last_injected_compaction_count INTEGER NOT NULL DEFAULT 0`},
		{"last_injected_compaction_at", `ALTER TABLE sessions ADD COLUMN last_injected_compaction_at INTEGER NOT NULL DEFAULT 0`},
		{"usage_input_tokens", `ALTER TABLE sessions ADD COLUMN usage_input_tokens INTEGER`},
		{"usage_output_tokens", `ALTER TABLE sessions ADD COLUMN usage_output_tokens INTEGER`},
		{"cache_read_tokens", `ALTER TABLE sessions ADD COLUMN cache_read_tokens INTEGER`},
		{"cache_write_tokens", `ALTER TABLE sessions ADD COLUMN cache_write_tokens INTEGER`},
		{"reasoning_tokens", `ALTER TABLE sessions ADD COLUMN reasoning_tokens INTEGER`},
		{"cost_usd", `ALTER TABLE sessions ADD COLUMN cost_usd REAL`},
		{"relajo_mcp", `ALTER TABLE sessions ADD COLUMN relajo_mcp INTEGER NOT NULL DEFAULT 0`},
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := tx.Exec(add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureMessageColumns(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(messages)`)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		existing[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"sender_session_id", `ALTER TABLE messages ADD COLUMN sender_session_id TEXT NOT NULL DEFAULT ''`},
		{"attachments_dir", `ALTER TABLE messages ADD COLUMN attachments_dir TEXT NOT NULL DEFAULT ''`},
		{"needs_owner", `ALTER TABLE messages ADD COLUMN needs_owner INTEGER NOT NULL DEFAULT 0`},
		{"delivered_at", `ALTER TABLE messages ADD COLUMN delivered_at INTEGER`},
		{"wake", `ALTER TABLE messages ADD COLUMN wake INTEGER NOT NULL DEFAULT 0`},
		{"wake_claim_pid", `ALTER TABLE messages ADD COLUMN wake_claim_pid INTEGER NOT NULL DEFAULT 0`},
		{"wake_claim_start", `ALTER TABLE messages ADD COLUMN wake_claim_start TEXT NOT NULL DEFAULT ''`},
		{"wake_failures", `ALTER TABLE messages ADD COLUMN wake_failures INTEGER NOT NULL DEFAULT 0`},
		{"wake_retry_at_ms", `ALTER TABLE messages ADD COLUMN wake_retry_at_ms INTEGER NOT NULL DEFAULT 0`},
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := tx.Exec(add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureHostSnapshotColumns(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(host_snapshots)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	existing := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return err
		}
		existing[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	additions := []struct {
		name string
		ddl  string
	}{
		{"free_memory_bytes", `ALTER TABLE host_snapshots ADD COLUMN free_memory_bytes INTEGER NOT NULL DEFAULT 0`},
		{"load_average", `ALTER TABLE host_snapshots ADD COLUMN load_average REAL NOT NULL DEFAULT 0`},
		{"active_workers", `ALTER TABLE host_snapshots ADD COLUMN active_workers INTEGER NOT NULL DEFAULT 0`},
		{"rtt_millis", `ALTER TABLE host_snapshots ADD COLUMN rtt_millis INTEGER NOT NULL DEFAULT 0`},
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := tx.Exec(add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func NewID(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	if prefix == "" {
		return hex.EncodeToString(b[:]), nil
	}
	return prefix + "-" + hex.EncodeToString(b[:]), nil
}

func ensureCapabilitiesSchema(tx *sql.Tx) error {
	rows, err := tx.Query(`PRAGMA table_info(capabilities)`)
	if err != nil {
		return err
	}
	hasHost := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		if name == "host" {
			hasHost = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if hasHost {
		return nil
	}
	stmts := []string{
		`CREATE TABLE capabilities_new (
			host TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			max_concurrent INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (host, name)
		)`,
		`INSERT INTO capabilities_new (host, name, max_concurrent, created_at)
			SELECT '', name, max_concurrent, created_at FROM capabilities`,
		`DROP TABLE capabilities`,
		`ALTER TABLE capabilities_new RENAME TO capabilities`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AddCapability(ctx context.Context, name string, maxConcurrent int) error {
	return s.AddHostCapability(ctx, "", name, maxConcurrent)
}

func (s *Store) AddHostCapability(ctx context.Context, host, name string, maxConcurrent int) error {
	if name == "" {
		return errors.New("capability name is required")
	}
	if maxConcurrent < 1 {
		return fmt.Errorf("max must be at least 1, got %d", maxConcurrent)
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO capabilities (host, name, max_concurrent, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(host, name) DO UPDATE SET max_concurrent = excluded.max_concurrent`,
		host, name, maxConcurrent, now,
	)
	return err
}

func (s *Store) GetCapability(ctx context.Context, name string) (Capability, error) {
	return s.GetHostCapability(ctx, "", name)
}

func (s *Store) GetHostCapability(ctx context.Context, host, name string) (Capability, error) {
	var c Capability
	err := s.DB.QueryRowContext(ctx, `
		SELECT host, name, max_concurrent, created_at FROM capabilities WHERE host = ? AND name = ?`,
		host, name,
	).Scan(&c.Host, &c.Name, &c.MaxConcurrent, &c.CreatedAt)
	return c, err
}

func (s *Store) GetLocalCapability(ctx context.Context, name string) (Capability, error) {
	c, err := s.GetCapability(ctx, name)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return c, err
	}
	if h, hErr := os.Hostname(); hErr == nil && h != "" {
		return s.GetHostCapability(ctx, h, name)
	}
	return Capability{}, sql.ErrNoRows
}

func (s *Store) ListHostCapabilities(ctx context.Context, host string) ([]Capability, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT host, name, max_concurrent, created_at FROM capabilities
		WHERE host = ?
		ORDER BY name ASC`,
		host,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Capability
	for rows.Next() {
		var c Capability
		if err := rows.Scan(&c.Host, &c.Name, &c.MaxConcurrent, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveHostSnapshot(ctx context.Context, snap HostSnapshot) error {
	if snap.Host == "" {
		return errors.New("host name is required")
	}
	clis := snap.AgentCLIs
	if clis == nil {
		clis = []string{}
	}
	clisJSON, err := json.Marshal(clis)
	if err != nil {
		return err
	}
	runtimes := snap.Runtimes
	if runtimes == nil {
		runtimes = []string{}
	}
	runtimesJSON, err := json.Marshal(runtimes)
	if err != nil {
		return err
	}
	probedAt := snap.ProbedAt
	if probedAt == 0 {
		probedAt = s.nowUnix()
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO host_snapshots (
			host, os, arch, cpu_cores, total_memory_bytes, free_memory_bytes,
			free_disk_bytes, load_average, active_workers, rtt_millis,
			agent_clis_json, runtimes_json, probed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(host) DO UPDATE SET
			os = excluded.os,
			arch = excluded.arch,
			cpu_cores = excluded.cpu_cores,
			total_memory_bytes = excluded.total_memory_bytes,
			free_memory_bytes = excluded.free_memory_bytes,
			free_disk_bytes = excluded.free_disk_bytes,
			load_average = excluded.load_average,
			active_workers = excluded.active_workers,
			rtt_millis = excluded.rtt_millis,
			agent_clis_json = excluded.agent_clis_json,
			runtimes_json = excluded.runtimes_json,
			probed_at = excluded.probed_at`,
		snap.Host, snap.OS, snap.Arch, snap.CPUCores, snap.TotalMemoryBytes, snap.FreeMemoryBytes,
		snap.FreeDiskBytes, snap.LoadAverage, snap.ActiveWorkers, snap.RTTMillis,
		string(clisJSON), string(runtimesJSON), probedAt,
	)
	return err
}

func scanHostSnapshot(row interface{ Scan(dest ...any) error }) (HostSnapshot, error) {
	var snap HostSnapshot
	var clisJSON, runtimesJSON string
	err := row.Scan(
		&snap.Host, &snap.OS, &snap.Arch, &snap.CPUCores,
		&snap.TotalMemoryBytes, &snap.FreeMemoryBytes, &snap.FreeDiskBytes,
		&snap.LoadAverage, &snap.ActiveWorkers, &snap.RTTMillis,
		&clisJSON, &runtimesJSON, &snap.ProbedAt,
	)
	if err != nil {
		return HostSnapshot{}, err
	}
	if clisJSON != "" {
		if err := json.Unmarshal([]byte(clisJSON), &snap.AgentCLIs); err != nil {
			return HostSnapshot{}, err
		}
	}
	if runtimesJSON != "" {
		if err := json.Unmarshal([]byte(runtimesJSON), &snap.Runtimes); err != nil {
			return HostSnapshot{}, err
		}
	}
	return snap, nil
}

func (s *Store) GetHostSnapshot(ctx context.Context, host string) (HostSnapshot, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT host, os, arch, cpu_cores, total_memory_bytes, free_memory_bytes,
		       free_disk_bytes, load_average, active_workers, rtt_millis,
		       agent_clis_json, runtimes_json, probed_at
		FROM host_snapshots WHERE host = ?`, host)
	return scanHostSnapshot(row)
}

func (s *Store) ListHostSnapshots(ctx context.Context) ([]HostSnapshot, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT host, os, arch, cpu_cores, total_memory_bytes, free_memory_bytes,
		       free_disk_bytes, load_average, active_workers, rtt_millis,
		       agent_clis_json, runtimes_json, probed_at
		FROM host_snapshots ORDER BY host ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HostSnapshot
	for rows.Next() {
		snap, err := scanHostSnapshot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

func (s *Store) RecordDispatchRefusal(ctx context.Context, r DispatchRefusal) error {
	if r.Capability == "" {
		return errors.New("capability is required")
	}
	if r.Reason == "" {
		return errors.New("reason is required")
	}
	id := r.ID
	if id == "" {
		var err error
		id, err = NewID("refusal")
		if err != nil {
			return err
		}
	}
	createdAt := r.CreatedAt
	if createdAt == 0 {
		createdAt = s.nowUnix()
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO dispatch_refusals (id, host, job_id, capability, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, r.Host, r.JobID, r.Capability, r.Reason, createdAt,
	)
	return err
}

func (s *Store) ListDispatchRefusals(ctx context.Context, host string) ([]DispatchRefusal, error) {
	var rows *sql.Rows
	var err error
	if host != "" {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, host, job_id, capability, reason, created_at
			FROM dispatch_refusals WHERE host = ?
			ORDER BY created_at ASC, rowid ASC`, host)
	} else {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT id, host, job_id, capability, reason, created_at
			FROM dispatch_refusals
			ORDER BY created_at ASC, rowid ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DispatchRefusal
	for rows.Next() {
		var r DispatchRefusal
		if err := rows.Scan(&r.ID, &r.Host, &r.JobID, &r.Capability, &r.Reason, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type AddJobParams struct {
	ID                string
	Namespace         string
	Capability        string
	Command           []string
	Cwd               string
	Host              string
	Account           string
	WaitReason        string
	AttachmentsDir    string
	Checks            []string
	Env               map[string]string
	Timeout           time.Duration
	Idempotent        bool
	ParentSessionID   string
	SessionID         string
	Tier              string
	Depth             int
	WarnDepthExceeded bool
}

func (s *Store) AddJob(ctx context.Context, p AddJobParams) (Job, error) {
	if p.Capability == "" {
		return Job{}, errors.New("capability is required")
	}
	if len(p.Command) == 0 {
		return Job{}, errors.New("command is required")
	}
	if p.Host == "" {
		if _, err := s.GetLocalCapability(ctx, p.Capability); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Job{}, fmt.Errorf("unknown capability %q", p.Capability)
			}
			return Job{}, err
		}
	}
	ns := p.Namespace
	if ns == "" {
		ns = DefaultNamespace
	}
	cwd := p.Cwd
	if cwd == "" && p.Host == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return Job{}, err
		}
	}
	id := p.ID
	if id == "" {
		var err error
		id, err = NewID("job")
		if err != nil {
			return Job{}, err
		}
	}
	cmdJSON, err := json.Marshal(p.Command)
	if err != nil {
		return Job{}, err
	}
	checks := p.Checks
	if checks == nil {
		checks = []string{}
	}
	checksJSON, err := json.Marshal(checks)
	if err != nil {
		return Job{}, err
	}
	envMap := p.Env
	if envMap == nil {
		envMap = map[string]string{}
	}
	envJSON, err := json.Marshal(envMap)
	if err != nil {
		return Job{}, err
	}
	timeoutMS := p.Timeout.Milliseconds()
	now := s.nowUnix()
	idemp := 0
	if p.Idempotent {
		idemp = 1
	}
	warn := 0
	if p.WarnDepthExceeded {
		warn = 1
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO jobs (
			id, namespace, capability, command_json, cwd, status,
			idempotent, parent_session_id, session_id, tier, depth, warn_depth_exceeded,
			host, attachments_dir, checks_json, check_status, check_results_json,
			env_json, timeout_ms, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, ns, p.Capability, string(cmdJSON), cwd, JobStatusQueued,
		idemp, p.ParentSessionID, p.SessionID, p.Tier, p.Depth, warn,
		p.Host, p.AttachmentsDir, string(checksJSON), JobCheckUnchecked, "[]",
		string(envJSON), timeoutMS, now, now,
	)
	if err != nil {
		return Job{}, err
	}
	if p.Host == "" {
		signalJobQueued(s.Path)
	}
	return Job{
		ID:                id,
		Namespace:         ns,
		Capability:        p.Capability,
		Command:           p.Command,
		Cwd:               cwd,
		Status:            JobStatusQueued,
		Idempotent:        p.Idempotent,
		ParentSessionID:   p.ParentSessionID,
		SessionID:         p.SessionID,
		Tier:              p.Tier,
		Depth:             p.Depth,
		WarnDepthExceeded: p.WarnDepthExceeded,
		Host:              p.Host,
		AttachmentsDir:    p.AttachmentsDir,
		Checks:            p.Checks,
		CheckStatus:       JobCheckUnchecked,
		Env:               p.Env,
		Timeout:           p.Timeout,
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

func scanJob(row interface{ Scan(dest ...any) error }) (Job, error) {
	var j Job
	var cmdJSON, checksJSON, resultsJSON, envJSON string
	var idemp, warn, wake int
	var timeoutMS int64
	err := row.Scan(
		&j.ID, &j.Namespace, &j.Capability, &cmdJSON, &j.Cwd, &j.Status,
		&j.ExitCode, &j.Result, &idemp, &j.ParentSessionID, &j.SessionID, &j.Tier,
		&j.Depth, &warn, &j.PID, &j.PGID, &j.ProcStartTime, &j.LeaseExpiresAt,
		&wake, &j.Host, &j.Account, &j.WaitReason, &j.AttachmentsDir, &checksJSON, &j.CheckStatus, &resultsJSON,
		&envJSON, &timeoutMS,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.UpdatedAt,
	)
	if err != nil {
		return Job{}, err
	}
	if err := json.Unmarshal([]byte(cmdJSON), &j.Command); err != nil {
		return Job{}, err
	}
	if checksJSON != "" {
		if err := json.Unmarshal([]byte(checksJSON), &j.Checks); err != nil {
			return Job{}, err
		}
	}
	if resultsJSON != "" {
		if err := json.Unmarshal([]byte(resultsJSON), &j.CheckResults); err != nil {
			return Job{}, err
		}
	}
	if envJSON != "" && envJSON != "{}" {
		if err := json.Unmarshal([]byte(envJSON), &j.Env); err != nil {
			return Job{}, err
		}
	}
	if timeoutMS > 0 {
		j.Timeout = time.Duration(timeoutMS) * time.Millisecond
	}
	if j.CheckStatus == "" {
		j.CheckStatus = JobCheckUnchecked
	}
	j.Idempotent = idemp != 0
	j.WarnDepthExceeded = warn != 0
	j.WakeSent = wake != 0
	return j, nil
}

const jobColumns = `id, namespace, capability, command_json, cwd, status,
	exit_code, result, idempotent, parent_session_id, session_id, tier,
	depth, warn_depth_exceeded, pid, pgid, proc_start_time, lease_expires_at,
	wake_sent, host, account, wait_reason, attachments_dir, checks_json, check_status, check_results_json,
	env_json, timeout_ms, created_at, started_at, finished_at, updated_at`

func (s *Store) GetJob(ctx context.Context, id string) (Job, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id)
	return scanJob(row)
}

func (s *Store) ListJobs(ctx context.Context, namespace string) ([]Job, error) {
	var rows *sql.Rows
	var err error
	if namespace != "" {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE namespace = ? ORDER BY created_at ASC, rowid ASC`, namespace)
	} else {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+jobColumns+` FROM jobs ORDER BY created_at ASC, rowid ASC`)
	}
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

func (s *Store) listFleetJobs(ctx context.Context) (jobs []Job, err error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, namespace, capability, status, parent_session_id, tier, host, wait_reason, created_at, finished_at
		FROM jobs ORDER BY created_at ASC, rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var j Job
		if err := rows.Scan(
			&j.ID, &j.Namespace, &j.Capability, &j.Status, &j.ParentSessionID, &j.Tier, &j.Host, &j.WaitReason,
			&j.CreatedAt, &j.FinishedAt,
		); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

const fleetJobDetailsQuery = `
	SELECT id, command_json, tier, COALESCE(NULLIF(session_id, ''), (
		SELECT sessions.id FROM sessions WHERE sessions.job_id = jobs.id
		ORDER BY +sessions.created_at DESC, sessions.rowid DESC LIMIT 1
	), '')
	FROM jobs WHERE id IN (SELECT value FROM json_each(?))`

func (s *Store) fleetJobDetails(ctx context.Context, ids []string) (details map[string]Job, err error) {
	wanted, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, fleetJobDetailsQuery, string(wanted))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	details = make(map[string]Job, len(ids))
	for rows.Next() {
		var j Job
		var commandJSON string
		if err := rows.Scan(&j.ID, &commandJSON, &j.Tier, &j.SessionID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(commandJSON), &j.Command); err != nil {
			return nil, err
		}
		details[j.ID] = j
	}
	return details, rows.Err()
}

func (s *Store) ReapExpiredLeases(ctx context.Context) (int, error) {
	now := s.nowUnix()
	expired, err := s.runningLocalJobs(ctx, `lease_expires_at IS NOT NULL AND lease_expires_at < ?`, now)
	if err != nil {
		return 0, err
	}
	reaped := 0
	for _, j := range expired {
		if j.PID.Valid && j.ProcStartTime != "" {
			pgid := int(j.PID.Int64)
			if j.PGID.Valid {
				pgid = int(j.PGID.Int64)
			}
			_, _ = KillProcessGroup(pgid, int(j.PID.Int64), j.ProcStartTime)
		}
		if err := s.releaseLostJob(ctx, j, "lease expired", now); err != nil {
			return reaped, err
		}
		reaped++
	}
	return reaped, nil
}

func (s *Store) ReapDeadLocalJobs(ctx context.Context) (int, error) {
	now := s.nowUnix()
	started, err := s.runningLocalJobs(ctx, `pid IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	reaped := 0
	for _, j := range started {
		if !processExited(int(j.PID.Int64), j.ProcStartTime) {
			continue
		}
		if err := s.releaseLostJob(ctx, j, "process was no longer running when the runner started", now); err != nil {
			return reaped, err
		}
		reaped++
	}
	return reaped, nil
}

func (s *Store) runningLocalJobs(ctx context.Context, condition string, args ...any) (jobs []Job, err error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE status = ? AND host = '' AND `+condition,
		append([]any{JobStatusRunning}, args...)...,
	)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (s *Store) releaseLostJob(ctx context.Context, j Job, reason string, now int64) error {
	if j.Idempotent {
		err := s.withSQLiteRetry(ctx, func() error {
			_, execErr := s.DB.ExecContext(ctx, `
				UPDATE jobs
				SET status = ?, pid = NULL, pgid = NULL, proc_start_time = '',
				    lease_expires_at = NULL, started_at = NULL, updated_at = ?
				WHERE id = ? AND status = ?`,
				JobStatusQueued, now, j.ID, JobStatusRunning,
			)
			return execErr
		})
		if err == nil {
			s.notifyJobChanged()
		}
		return err
	}
	err := s.withSQLiteRetry(ctx, func() error {
		_, execErr := s.DB.ExecContext(ctx, `
			UPDATE jobs
			SET status = ?, result = ?,
			    lease_expires_at = NULL, finished_at = ?, updated_at = ?
			WHERE id = ? AND status = ?`,
			JobStatusFailed, reason, now, now, j.ID, JobStatusRunning,
		)
		return execErr
	})
	if err == nil {
		s.notifyJobChanged()
	}
	return err
}

func (s *Store) StopJob(ctx context.Context, id string) (Job, error) {
	j, err := s.GetJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	now := s.nowUnix()
	if j.Status == JobStatusQueued {
		_, err = s.DB.ExecContext(ctx, `
			UPDATE jobs SET status = ?, result = 'stopped', finished_at = ?, updated_at = ?
			WHERE id = ?`,
			JobStatusFailed, now, now, id,
		)
		if err != nil {
			return Job{}, err
		}
		s.notifyJobChanged()
		return s.GetJob(ctx, id)
	}
	if j.Status == JobStatusRunning || j.Status == JobStatusUnreachable {
		if j.PID.Valid || j.PGID.Valid {
			pid := int(j.PID.Int64)
			pgid := int(j.PGID.Int64)
			if pgid <= 0 {
				pgid = pid
			}
			if _, err := KillProcessGroup(pgid, pid, j.ProcStartTime); err != nil {
				return Job{}, err
			}
		}
		_, err = s.DB.ExecContext(ctx, `
			UPDATE jobs SET status = ?, result = 'stopped', lease_expires_at = NULL, finished_at = ?, updated_at = ?
			WHERE id = ?`,
			JobStatusFailed, now, now, id,
		)
		if err != nil {
			return Job{}, err
		}
		s.notifyJobChanged()
	}
	return s.GetJob(ctx, id)
}

func (s *Store) ClaimNextJob(ctx context.Context, leaseDuration time.Duration) (*Job, error) {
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
	row := tx.QueryRowContext(ctx, `
		SELECT j.id, j.namespace, j.capability, j.command_json, j.cwd, j.status,
		       j.exit_code, j.result, j.idempotent, j.parent_session_id, j.session_id, j.tier,
		       j.depth, j.warn_depth_exceeded, j.pid, j.pgid, j.proc_start_time, j.lease_expires_at,
		       j.wake_sent, j.host, j.account, j.wait_reason, j.attachments_dir, j.checks_json, j.check_status, j.check_results_json,
		       j.env_json, j.timeout_ms,
		       j.created_at, j.started_at, j.finished_at, j.updated_at
		FROM jobs j
		JOIN capabilities c ON c.name = j.capability AND c.host = j.host
		WHERE j.status = ? AND j.host = ''
		  AND (SELECT COUNT(*) FROM jobs r WHERE r.capability = j.capability AND r.status = ? AND r.host = '') < c.max_concurrent
		ORDER BY j.created_at ASC, j.rowid ASC
		LIMIT 1`,
		JobStatusQueued, JobStatusRunning,
	)
	j, err := scanJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE jobs SET status = ?, boot_id = ?, started_at = ?, lease_expires_at = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		JobStatusRunning, bootID, now, leaseExpires, now, j.ID, JobStatusQueued,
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
	j.StartedAt = sql.NullInt64{Int64: now, Valid: true}
	j.LeaseExpiresAt = sql.NullInt64{Int64: leaseExpires, Valid: true}
	return &j, nil
}

func (s *Store) nowTime() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) RecordJobProcess(ctx context.Context, id string, pid, pgid int, startTime string) error {
	now := s.nowUnix()
	return s.withSQLiteRetry(ctx, func() error {
		_, err := s.DB.ExecContext(ctx, `
			UPDATE jobs SET pid = ?, pgid = ?, proc_start_time = ?, updated_at = ?
			WHERE id = ?`,
			pid, pgid, startTime, now, id,
		)
		return err
	})
}

func (s *Store) RenewJobLease(ctx context.Context, id string, leaseDuration time.Duration) error {
	now := s.nowTime()
	leaseExpires := now.Add(leaseDuration).Unix()
	return s.withSQLiteRetry(ctx, func() error {
		_, err := s.DB.ExecContext(ctx, `
			UPDATE jobs SET lease_expires_at = ?, updated_at = ?
			WHERE id = ? AND status = ?`,
			leaseExpires, now.Unix(), id, JobStatusRunning,
		)
		return err
	})
}

func (s *Store) FinishJob(ctx context.Context, id string, exitCode int, result string) error {
	now := s.nowUnix()
	status := JobStatusFailed
	if exitCode == 0 {
		status = JobStatusFinished
	}
	var updated bool
	err := s.withSQLiteRetry(ctx, func() error {
		res, execErr := s.DB.ExecContext(ctx, `
			UPDATE jobs
			SET status = ?, exit_code = ?, result = ?, lease_expires_at = NULL, finished_at = ?, updated_at = ?
			WHERE id = ? AND status = ?`,
			status, exitCode, result, now, now, id, JobStatusRunning,
		)
		if execErr != nil {
			return execErr
		}
		if rows, _ := res.RowsAffected(); rows > 0 {
			updated = true
		}
		return nil
	})
	if err == nil && updated {
		s.notifyJobChanged()
	}
	return err
}

func (s *Store) ListUnfinishedRemoteJobs(ctx context.Context) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE host != '' AND status IN (?, ?, ?)
		ORDER BY created_at ASC, rowid ASC`,
		JobStatusQueued, JobStatusRunning, JobStatusUnreachable,
	)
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

func (s *Store) UpdateRemoteJob(ctx context.Context, id string, state RemoteJobState) error {
	now := s.nowUnix()
	var exitCode sql.NullInt64
	if state.HasExit {
		exitCode = sql.NullInt64{Int64: int64(state.ExitCode), Valid: true}
	}
	if state.Status == JobStatusFinished || state.Status == JobStatusFailed {
		var updated bool
		err := s.withSQLiteRetry(ctx, func() error {
			res, execErr := s.DB.ExecContext(ctx, `
				UPDATE jobs
				SET status = ?, exit_code = ?, result = ?, session_id = COALESCE(NULLIF(?, ''), session_id), finished_at = COALESCE(finished_at, ?), updated_at = ?
				WHERE id = ? AND status IN (?, ?, ?)`,
				state.Status, exitCode, state.Result, state.SessionID, now, now, id, JobStatusQueued, JobStatusRunning, JobStatusUnreachable,
			)
			if execErr != nil {
				return execErr
			}
			if rows, _ := res.RowsAffected(); rows > 0 {
				updated = true
			}
			return nil
		})
		if err == nil && updated {
			s.notifyJobChanged()
		}
		return err
	}
	return s.withSQLiteRetry(ctx, func() error {
		_, err := s.DB.ExecContext(ctx, `
			UPDATE jobs
			SET status = ?, exit_code = ?, result = ?, session_id = COALESCE(NULLIF(?, ''), session_id), wait_reason = ?, updated_at = ?
			WHERE id = ? AND status IN (?, ?, ?)`,
			state.Status, exitCode, state.Result, state.SessionID, state.WaitReason, now, id, JobStatusQueued, JobStatusRunning, JobStatusUnreachable,
		)
		return err
	})
}

func (s *Store) markRunningJobUnreachable(ctx context.Context, id, reason string) error {
	now := s.nowUnix()
	var updated bool
	err := s.withSQLiteRetry(ctx, func() error {
		res, execErr := s.DB.ExecContext(ctx, `
			UPDATE jobs SET status = ?, wait_reason = ?, updated_at = ?
			WHERE id = ? AND status = ? AND host != ''`,
			JobStatusUnreachable, reason, now, id, JobStatusRunning,
		)
		if execErr != nil {
			return execErr
		}
		rows, rowsErr := res.RowsAffected()
		updated = rows > 0
		return rowsErr
	})
	if err == nil && updated {
		s.notifyJobChanged()
	}
	return err
}

const upsertHostStatement = `
	INSERT INTO hosts (name, updated_at) VALUES (?, ?)
	ON CONFLICT(name) DO UPDATE SET updated_at = excluded.updated_at`

func (s *Store) UpsertHost(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, upsertHostStatement, name, now)
	return err
}

func (s *Store) UpsertSession(ctx context.Context, sess Session) error {
	if sess.ID == "" {
		return errors.New("session id is required")
	}
	if sess.Host != "" {
		if err := s.UpsertHost(ctx, sess.Host); err != nil {
			return err
		}
	}
	values, err := sessionUpsertValues(sess, s.nowUnix())
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, upsertSessionStatement(), values...); err != nil {
		return err
	}
	return s.syncSessionFTS(ctx, sess.ID)
}

func upsertChangedSessionStatement() string {
	assignments := sessionMergeAssignments()
	merged := make([]string, len(assignments))
	stored := make([]string, len(assignments))
	for i, assignment := range assignments {
		merged[i] = assignment.merged
		stored[i] = "sessions." + assignment.column
	}
	return upsertSessionStatement() + ` WHERE (` + strings.Join(merged, ", ") + `) IS NOT (` + strings.Join(stored, ", ") + `)`
}

func upsertSessionStatement() string {
	var set strings.Builder
	for _, assignment := range sessionMergeAssignments() {
		set.WriteString(assignment.column + " = " + assignment.merged + ", ")
	}
	return `
		INSERT INTO sessions (
			id, namespace, harness, transcript, job_id, parent_session_id,
			family, model, depth, host, started_at, last_checked_at,
			last_action, last_entry_at, last_entry_count, state,
			stuck_cleared_at, stuck_cleared_count, stuck_cleared_entry_at, stuck_notified_at,
			last_ping_at, last_ping_entry_count, last_ping_entry_at,
			started_by_rel, pid, pgid, proc_start_time, cwd, first_prompt, exited_at,
			last_compacted_at, is_base, forked_from, superseded_by, permission_mode, peer_socket,
			kind, runtime_state, wakeup_count, compaction_count, user_turn_count,
			input_tokens, output_tokens, context_tokens, provider, cache_mode,
			model_switched_at, planner_executor_switched_at,
			summary, outcome, pointers_json, summary_offset, summary_updated_at,
			summary_notified_at, summary_version, last_tool_at, last_turn_stop_at, last_activity_at,
			commitment_offset, commitment_line, last_injected_compaction_count, last_injected_compaction_at,
			relajo_mcp, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET ` + set.String() + `updated_at = excluded.updated_at`
}

type sessionMergeAssignment struct {
	column string
	merged string
}

func sessionMergeAssignments() []sessionMergeAssignment {
	return []sessionMergeAssignment{
		{"namespace", `excluded.namespace`},
		{"harness", `excluded.harness`},
		{"transcript", `CASE WHEN excluded.transcript != '' THEN excluded.transcript ELSE sessions.transcript END`},
		{"job_id", `CASE WHEN excluded.job_id != '' THEN excluded.job_id ELSE sessions.job_id END`},
		{"parent_session_id", `CASE WHEN excluded.parent_session_id != '' THEN excluded.parent_session_id ELSE sessions.parent_session_id END`},
		{"family", `CASE WHEN excluded.family != '' THEN excluded.family ELSE sessions.family END`},
		{"model", `CASE WHEN excluded.model != '' THEN excluded.model ELSE sessions.model END`},
		{"depth", `CASE WHEN excluded.depth > sessions.depth THEN excluded.depth ELSE sessions.depth END`},
		{"host", `CASE WHEN excluded.host != '' THEN excluded.host ELSE sessions.host END`},
		{"started_at", `CASE WHEN excluded.started_at > 0 THEN excluded.started_at ELSE sessions.started_at END`},
		{"last_action", `CASE WHEN excluded.last_action != '' THEN excluded.last_action ELSE sessions.last_action END`},
		{"last_entry_at", `CASE WHEN excluded.last_entry_at > 0 THEN excluded.last_entry_at ELSE sessions.last_entry_at END`},
		{"last_entry_count", `CASE WHEN excluded.last_entry_count > 0 THEN excluded.last_entry_count ELSE sessions.last_entry_count END`},
		{"state", `CASE WHEN excluded.state != '' THEN excluded.state ELSE sessions.state END`},
		{"started_by_rel", `CASE WHEN excluded.started_by_rel != 0 THEN excluded.started_by_rel ELSE sessions.started_by_rel END`},
		{"pid", `CASE WHEN excluded.pid IS NOT NULL THEN excluded.pid ELSE sessions.pid END`},
		{"pgid", `CASE WHEN excluded.pgid IS NOT NULL THEN excluded.pgid ELSE sessions.pgid END`},
		{"proc_start_time", `CASE WHEN excluded.proc_start_time != '' THEN excluded.proc_start_time ELSE sessions.proc_start_time END`},
		{"cwd", `CASE WHEN excluded.cwd != '' THEN excluded.cwd ELSE sessions.cwd END`},
		{"first_prompt", `CASE WHEN sessions.first_prompt != '' AND sessions.first_prompt NOT LIKE '<task-notification>%' THEN sessions.first_prompt ELSE excluded.first_prompt END`},
		{"exited_at", `CASE WHEN excluded.exited_at IS NOT NULL THEN excluded.exited_at ELSE sessions.exited_at END`},
		{"last_compacted_at", `CASE WHEN excluded.last_compacted_at > 0 THEN excluded.last_compacted_at ELSE sessions.last_compacted_at END`},
		{"is_base", `CASE WHEN excluded.is_base != 0 THEN excluded.is_base ELSE sessions.is_base END`},
		{"forked_from", `CASE WHEN excluded.forked_from != '' THEN excluded.forked_from ELSE sessions.forked_from END`},
		{"superseded_by", `CASE WHEN excluded.superseded_by != '' THEN excluded.superseded_by ELSE sessions.superseded_by END`},
		{"permission_mode", `CASE WHEN excluded.permission_mode != '' THEN excluded.permission_mode ELSE sessions.permission_mode END`},
		{"peer_socket", `CASE WHEN excluded.peer_socket != '' THEN excluded.peer_socket ELSE sessions.peer_socket END`},
		{"kind", `CASE WHEN excluded.kind != '' THEN excluded.kind ELSE sessions.kind END`},
		{"runtime_state", `CASE WHEN excluded.runtime_state != '' THEN excluded.runtime_state ELSE sessions.runtime_state END`},
		{"wakeup_count", `CASE WHEN excluded.wakeup_count > sessions.wakeup_count THEN excluded.wakeup_count ELSE sessions.wakeup_count END`},
		{"compaction_count", `CASE WHEN excluded.compaction_count > sessions.compaction_count THEN excluded.compaction_count ELSE sessions.compaction_count END`},
		{"user_turn_count", `CASE WHEN excluded.user_turn_count > sessions.user_turn_count THEN excluded.user_turn_count ELSE sessions.user_turn_count END`},
		{"input_tokens", `CASE WHEN excluded.input_tokens > sessions.input_tokens THEN excluded.input_tokens ELSE sessions.input_tokens END`},
		{"output_tokens", `CASE WHEN excluded.output_tokens > sessions.output_tokens THEN excluded.output_tokens ELSE sessions.output_tokens END`},
		{"context_tokens", `CASE WHEN excluded.context_tokens > 0 THEN excluded.context_tokens ELSE sessions.context_tokens END`},
		{"provider", `CASE WHEN excluded.provider != '' THEN excluded.provider ELSE sessions.provider END`},
		{"cache_mode", `CASE WHEN excluded.cache_mode != '' THEN excluded.cache_mode ELSE sessions.cache_mode END`},
		{"model_switched_at", `CASE WHEN excluded.model_switched_at > sessions.model_switched_at THEN excluded.model_switched_at ELSE sessions.model_switched_at END`},
		{"planner_executor_switched_at", `CASE WHEN excluded.planner_executor_switched_at > sessions.planner_executor_switched_at THEN excluded.planner_executor_switched_at ELSE sessions.planner_executor_switched_at END`},
		{"summary", `CASE WHEN excluded.summary != '' THEN excluded.summary ELSE sessions.summary END`},
		{"outcome", `CASE WHEN excluded.outcome != '' THEN excluded.outcome ELSE sessions.outcome END`},
		{"pointers_json", `CASE WHEN excluded.pointers_json != '[]' AND excluded.pointers_json != '' THEN excluded.pointers_json ELSE sessions.pointers_json END`},
		{"summary_offset", `CASE WHEN excluded.summary_offset > sessions.summary_offset THEN excluded.summary_offset ELSE sessions.summary_offset END`},
		{"summary_updated_at", `CASE WHEN excluded.summary_updated_at > sessions.summary_updated_at THEN excluded.summary_updated_at ELSE sessions.summary_updated_at END`},
		{"summary_notified_at", `CASE WHEN excluded.summary_notified_at > sessions.summary_notified_at THEN excluded.summary_notified_at ELSE sessions.summary_notified_at END`},
		{"summary_version", `CASE WHEN excluded.summary_version > sessions.summary_version THEN excluded.summary_version ELSE sessions.summary_version END`},
		{"last_tool_at", `CASE WHEN excluded.last_tool_at > sessions.last_tool_at THEN excluded.last_tool_at ELSE sessions.last_tool_at END`},
		{"last_turn_stop_at", `CASE WHEN excluded.last_turn_stop_at > sessions.last_turn_stop_at THEN excluded.last_turn_stop_at ELSE sessions.last_turn_stop_at END`},
		{"last_activity_at", `CASE WHEN excluded.last_activity_at > sessions.last_activity_at THEN excluded.last_activity_at ELSE sessions.last_activity_at END`},
		{"commitment_offset", `CASE WHEN excluded.commitment_offset > sessions.commitment_offset THEN excluded.commitment_offset ELSE sessions.commitment_offset END`},
		{"commitment_line", `CASE WHEN excluded.commitment_line > sessions.commitment_line THEN excluded.commitment_line ELSE sessions.commitment_line END`},
		{"last_injected_compaction_count", `CASE WHEN excluded.last_injected_compaction_count > sessions.last_injected_compaction_count THEN excluded.last_injected_compaction_count ELSE sessions.last_injected_compaction_count END`},
		{"last_injected_compaction_at", `CASE WHEN excluded.last_injected_compaction_at > sessions.last_injected_compaction_at THEN excluded.last_injected_compaction_at ELSE sessions.last_injected_compaction_at END`},
		{"relajo_mcp", `MAX(sessions.relajo_mcp, excluded.relajo_mcp)`},
	}
}

func sessionUpsertValues(sess Session, now int64) ([]any, error) {
	if sess.Namespace == "" {
		sess.Namespace = DefaultNamespace
	}
	if isTaskNotice(sess.FirstPrompt) {
		sess.FirstPrompt = ""
	}
	startedByRel := 0
	if sess.StartedByRel {
		startedByRel = 1
	}
	isBase := 0
	if sess.IsBase {
		isBase = 1
	}
	pointers := sess.Pointers
	if pointers == nil {
		pointers = []string{}
	}
	pointersJSON, err := json.Marshal(pointers)
	if err != nil {
		return nil, err
	}
	return []any{
		sess.ID, sess.Namespace, sess.Harness, sess.Transcript, sess.JobID, sess.ParentSessionID,
		sess.Family, sess.Model, sess.Depth, sess.Host, sess.StartedAt, sess.LastCheckedAt,
		sess.LastAction, sess.LastEntryAt, sess.LastEntryCount, sess.State,
		sess.StuckClearedAt, sess.StuckClearedCount, sess.StuckClearedTime, sess.StuckNotifiedAt,
		sess.LastPingAt, sess.LastPingEntryCount, sess.LastPingEntryAt,
		startedByRel, sess.PID, sess.PGID, sess.ProcStartTime, sess.Cwd, sess.FirstPrompt, sess.ExitedAt,
		sess.LastCompactedAt, isBase, sess.ForkedFrom, sess.SupersededBy, sess.PermissionMode, sess.PeerSocket,
		sess.Kind, sess.RuntimeState, sess.WakeupCount, sess.CompactionCount, sess.UserTurnCount,
		sess.InputTokens, sess.OutputTokens, sess.ContextTokens, sess.Provider, sess.CacheMode,
		sess.ModelSwitchedAt, sess.PlannerExecutorSwitchedAt,
		sess.Summary, sess.Outcome, string(pointersJSON), sess.SummaryOffset, sess.SummaryUpdatedAt,
		sess.SummaryNotifiedAt, sess.SummaryVersion, sess.LastToolAt, sess.LastTurnStopAt, sess.LastActivityAt,
		sess.CommitmentOffset, sess.CommitmentLine, sess.LastInjectedCompactionCount, sess.LastInjectedCompactionAt,
		sess.RelajoMCP, now, now,
	}, nil
}

const sessionColumns = `id, namespace, harness, transcript, job_id, parent_session_id,
	family, model, depth, host, started_at, last_checked_at,
	last_action, last_entry_at, last_entry_count, state,
	stuck_cleared_at, stuck_cleared_count, stuck_cleared_entry_at, stuck_notified_at,
	last_ping_at, last_ping_entry_count, last_ping_entry_at,
	started_by_rel, pid, pgid, proc_start_time, cwd, first_prompt, exited_at,
	last_compacted_at, is_base, forked_from, superseded_by, permission_mode, peer_socket,
	kind, runtime_state, wakeup_count, compaction_count, user_turn_count,
	input_tokens, output_tokens, context_tokens, provider, cache_mode,
	model_switched_at, planner_executor_switched_at,
	summary, outcome, pointers_json, summary_offset, summary_updated_at,
	summary_notified_at, summary_version, last_tool_at, last_turn_stop_at, last_activity_at,
	commitment_offset, commitment_line, last_injected_compaction_count, last_injected_compaction_at,
	relajo_mcp, created_at, updated_at`

func scanSession(row interface{ Scan(dest ...any) error }) (Session, error) {
	var sess Session
	var startedByRel, isBase int
	var pointersJSON string
	err := row.Scan(
		&sess.ID, &sess.Namespace, &sess.Harness, &sess.Transcript, &sess.JobID, &sess.ParentSessionID,
		&sess.Family, &sess.Model, &sess.Depth, &sess.Host, &sess.StartedAt, &sess.LastCheckedAt,
		&sess.LastAction, &sess.LastEntryAt, &sess.LastEntryCount, &sess.State,
		&sess.StuckClearedAt, &sess.StuckClearedCount, &sess.StuckClearedTime, &sess.StuckNotifiedAt,
		&sess.LastPingAt, &sess.LastPingEntryCount, &sess.LastPingEntryAt,
		&startedByRel, &sess.PID, &sess.PGID, &sess.ProcStartTime, &sess.Cwd, &sess.FirstPrompt, &sess.ExitedAt,
		&sess.LastCompactedAt, &isBase, &sess.ForkedFrom, &sess.SupersededBy, &sess.PermissionMode, &sess.PeerSocket,
		&sess.Kind, &sess.RuntimeState, &sess.WakeupCount, &sess.CompactionCount, &sess.UserTurnCount,
		&sess.InputTokens, &sess.OutputTokens, &sess.ContextTokens, &sess.Provider, &sess.CacheMode,
		&sess.ModelSwitchedAt, &sess.PlannerExecutorSwitchedAt,
		&sess.Summary, &sess.Outcome, &pointersJSON, &sess.SummaryOffset, &sess.SummaryUpdatedAt,
		&sess.SummaryNotifiedAt, &sess.SummaryVersion, &sess.LastToolAt, &sess.LastTurnStopAt, &sess.LastActivityAt,
		&sess.CommitmentOffset, &sess.CommitmentLine, &sess.LastInjectedCompactionCount, &sess.LastInjectedCompactionAt,
		&sess.RelajoMCP, &sess.CreatedAt, &sess.UpdatedAt,
	)
	sess.StartedByRel = startedByRel != 0
	sess.IsBase = isBase != 0
	if pointersJSON != "" {
		_ = json.Unmarshal([]byte(pointersJSON), &sess.Pointers)
	}
	return sess, err
}

const selectSessionByID = `SELECT ` + sessionColumns + ` FROM sessions WHERE id = ?`

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	return scanSession(s.DB.QueryRowContext(ctx, selectSessionByID, id))
}

func (s *Store) ListSessions(ctx context.Context, namespace string) ([]Session, error) {
	if namespace != "" {
		return s.querySessions(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE namespace = ? ORDER BY created_at ASC, rowid ASC`, namespace)
	}
	return s.querySessions(ctx, `SELECT `+sessionColumns+` FROM sessions ORDER BY created_at ASC, rowid ASC`)
}

const sessionActivitySQL = `COALESCE(NULLIF(MAX(last_activity_at, last_entry_at, last_turn_stop_at, last_tool_at, started_at), 0), created_at)`

const fleetSessionsQuery = `
	WITH RECURSIVE seeds(id) AS (
		SELECT id FROM sessions WHERE ` + sessionActivitySQL + ` >= ?
		UNION ALL SELECT id FROM sessions WHERE job_id IN (SELECT value FROM json_each(?))
		UNION ALL SELECT value FROM json_each(?)
	), fleet(id) AS (
		SELECT id FROM seeds
		UNION SELECT sessions.parent_session_id FROM fleet CROSS JOIN sessions ON sessions.id = fleet.id
	)
	SELECT ` + fleetSessionColumns + ` FROM sessions
	WHERE id IN (SELECT id FROM fleet)
	ORDER BY +created_at ASC, rowid ASC`

func (s *Store) ListFleetSessions(ctx context.Context, activeSince time.Time, jobIDs, sessionIDs []string) ([]Session, error) {
	jobs, err := json.Marshal(jobIDs)
	if err != nil {
		return nil, err
	}
	sessions, err := json.Marshal(sessionIDs)
	if err != nil {
		return nil, err
	}
	return s.queryFleetSessions(ctx, activeSince.Unix(), string(jobs), string(sessions))
}

const fleetSessionColumns = `id, namespace, harness, transcript, job_id, parent_session_id, model, host,
	started_at, state, last_action, last_entry_at, stuck_cleared_count, started_by_rel, pid, proc_start_time,
	exited_at, kind, runtime_state, last_tool_at, last_turn_stop_at, last_activity_at, created_at`

func (s *Store) queryFleetSessions(ctx context.Context, args ...any) (out []Session, err error) {
	rows, err := s.DB.QueryContext(ctx, fleetSessionsQuery, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var sess Session
		if err := rows.Scan(
			&sess.ID, &sess.Namespace, &sess.Harness, &sess.Transcript, &sess.JobID, &sess.ParentSessionID, &sess.Model, &sess.Host,
			&sess.StartedAt, &sess.State, &sess.LastAction, &sess.LastEntryAt, &sess.StuckClearedCount, &sess.StartedByRel, &sess.PID, &sess.ProcStartTime,
			&sess.ExitedAt, &sess.Kind, &sess.RuntimeState, &sess.LastToolAt, &sess.LastTurnStopAt, &sess.LastActivityAt, &sess.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) ListRecentSessions(ctx context.Context, limit int) ([]Session, error) {
	if limit <= 0 {
		return nil, nil
	}
	return s.querySessions(ctx, `
		SELECT `+sessionColumns+` FROM sessions
		ORDER BY MAX(last_activity_at, last_entry_at, started_at, created_at) DESC, created_at ASC, rowid ASC
		LIMIT ?`, limit)
}

func (s *Store) CountSessions(ctx context.Context) (int, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&count)
	return count, err
}

func (s *Store) ListSessionsAwaitingJobs(ctx context.Context) ([]Session, error) {
	return s.querySessions(ctx, `
		SELECT `+sessionColumns+` FROM sessions
		WHERE id IN (SELECT parent_session_id FROM jobs WHERE status IN (?, ?, ?))
		ORDER BY created_at ASC, rowid ASC`,
		JobStatusQueued, JobStatusRunning, JobStatusUnreachable,
	)
}

func (s *Store) ListActiveChildSessions(ctx context.Context, activeSince time.Time) ([]Session, error) {
	return s.querySessions(ctx, `
		SELECT `+sessionColumns+` FROM sessions
		WHERE parent_session_id != ''
		  AND state != ?
		  AND (
		    MAX(last_activity_at, last_entry_at, started_at, created_at) >= ?
		    OR (started_by_rel != 0 AND (pid IS NOT NULL OR exited_at IS NOT NULL))
		    OR id IN (SELECT session_id FROM jobs WHERE status IN (?, ?, ?))
		    OR job_id IN (SELECT id FROM jobs WHERE status IN (?, ?, ?))
		  )
		ORDER BY created_at ASC, rowid ASC`,
		StateEnded, activeSince.Unix(),
		JobStatusQueued, JobStatusRunning, JobStatusUnreachable, JobStatusQueued, JobStatusRunning, JobStatusUnreachable,
	)
}

func (s *Store) listUnreportedChildSessions(ctx context.Context, jobID string) ([]Session, error) {
	return s.querySessions(ctx, `
		SELECT `+sessionColumns+` FROM sessions
		WHERE job_id = ? AND parent_session_id != '' AND summary_notified_at = 0
		ORDER BY created_at ASC, rowid ASC`, jobID)
}

func (s *Store) querySessions(ctx context.Context, query string, args ...any) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) UpdateSessionCheck(ctx context.Context, id, lastAction, state string, lastEntryAt int64, lastEntryCount int) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET last_checked_at = ?, last_action = ?, state = ?, last_entry_at = ?, last_entry_count = ?, updated_at = ?
		WHERE id = ?`,
		now, lastAction, state, lastEntryAt, lastEntryCount, now, id,
	)
	return err
}

func (s *Store) ClearSessionStuck(ctx context.Context, id string, clearedCount int, clearedEntryAt int64) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET state = 'idle', stuck_cleared_at = ?, stuck_cleared_count = ?, stuck_cleared_entry_at = ?, stuck_notified_at = 0, last_checked_at = ?, updated_at = ?
		WHERE id = ?`,
		now, clearedCount, clearedEntryAt, now, now, id,
	)
	return err
}

func (s *Store) MarkSessionPinged(ctx context.Context, id string, entryCount int, entryAt int64) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET last_ping_at = ?, last_ping_entry_count = ?, last_ping_entry_at = ?, updated_at = ?
		WHERE id = ?`,
		now, entryCount, entryAt, now, id,
	)
	return err
}

func (s *Store) JobsNeedingWake(ctx context.Context) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE status IN (?, ?) AND parent_session_id != '' AND wake_sent = 0
		ORDER BY finished_at ASC, rowid ASC`,
		JobStatusFinished, JobStatusFailed,
	)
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

func (s *Store) MarkJobWakeSent(ctx context.Context, id string) (bool, error) {
	now := s.nowUnix()
	var marked bool
	err := s.withSQLiteRetry(ctx, func() error {
		res, execErr := s.DB.ExecContext(ctx, `
			UPDATE jobs SET wake_sent = 1, updated_at = ?
			WHERE id = ? AND wake_sent = 0`,
			now, id,
		)
		if execErr != nil {
			return execErr
		}
		aff, affErr := res.RowsAffected()
		if affErr != nil {
			return affErr
		}
		marked = aff > 0
		return nil
	})
	return marked, err
}

func (s *Store) RecordSessionProcess(ctx context.Context, id string, pid, pgid int, startTime string) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET pid = ?, pgid = ?, proc_start_time = ?, updated_at = ?
		WHERE id = ?`,
		pid, pgid, startTime, now, id,
	)
	return err
}

func (s *Store) MarkSessionExited(ctx context.Context, id string) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET exited_at = ?, updated_at = ?
		WHERE id = ?`,
		now, now, id,
	)
	return err
}

func (s *Store) UpdateSessionTranscript(ctx context.Context, id, transcript string) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions
		SET transcript = ?, updated_at = ?
		WHERE id = ?`,
		transcript, now, id,
	)
	return err
}

func (s *Store) MarkSessionStuckNotified(ctx context.Context, id string) (bool, error) {
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET stuck_notified_at = ?, updated_at = ?
		WHERE id = ? AND stuck_notified_at = 0`,
		now, now, id,
	)
	if err != nil {
		return false, err
	}
	aff, err := res.RowsAffected()
	return aff > 0, err
}

func (s *Store) RecordMessage(ctx context.Context, namespace, sessionID, jobID, kind, body string) error {
	id, err := NewID("msg")
	if err != nil {
		return err
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	now := s.nowUnix()
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO messages (id, namespace, sender_session_id, session_id, job_id, kind, body, created_at, delivered_at)
		VALUES (?, ?, '', ?, ?, ?, ?, ?, ?)`,
		id, namespace, sessionID, jobID, kind, body, now, now,
	)
	return err
}

func (s *Store) SendMessage(ctx context.Context, namespace, senderSessionID, sessionID, jobID, kind, body string) (Message, error) {
	return s.InsertMessage(ctx, Message{
		Namespace:       namespace,
		SenderSessionID: senderSessionID,
		SessionID:       sessionID,
		JobID:           jobID,
		Kind:            kind,
		Body:            body,
	})
}

const messageColumns = `id, namespace, sender_session_id, session_id, job_id, kind, body, attachments_dir, needs_owner, wake, created_at, delivered_at`

func scanMessage(row interface{ Scan(dest ...any) error }) (Message, error) {
	var m Message
	var needsOwner, wake int
	err := row.Scan(
		&m.ID, &m.Namespace, &m.SenderSessionID, &m.SessionID, &m.JobID,
		&m.Kind, &m.Body, &m.AttachmentsDir, &needsOwner, &wake, &m.CreatedAt, &m.DeliveredAt,
	)
	m.NeedsOwner = needsOwner != 0
	m.Wake = wake != 0
	return m, err
}

func (s *Store) InsertMessage(ctx context.Context, m Message) (Message, error) {
	return s.insertMessage(ctx, m, wakeClaim{})
}

func (s *Store) insertMessage(ctx context.Context, m Message, claim wakeClaim) (Message, error) {
	if m.SessionID == "" {
		return Message{}, errors.New("receiver session id is required")
	}
	if m.Body == "" {
		return Message{}, errors.New("message text is required")
	}
	if m.ID == "" {
		id, err := NewID("msg")
		if err != nil {
			return Message{}, err
		}
		m.ID = id
	}
	if m.Namespace == "" {
		m.Namespace = DefaultNamespace
	}
	if m.Kind == "" {
		m.Kind = messageKindPeer
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = s.nowUnix()
	}
	needsOwner := 0
	if m.NeedsOwner {
		needsOwner = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO messages (id, namespace, sender_session_id, session_id, job_id, kind, body, attachments_dir, needs_owner, wake, wake_claim_pid, wake_claim_start, created_at, delivered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.Namespace, m.SenderSessionID, m.SessionID, m.JobID, m.Kind, m.Body, m.AttachmentsDir, needsOwner, m.Wake, claim.pid, claim.startTime, m.CreatedAt, m.DeliveredAt,
	)
	if err != nil {
		return Message{}, err
	}
	return m, nil
}

func (s *Store) ListMessages(ctx context.Context, sessionID string) ([]Message, error) {
	var rows *sql.Rows
	var err error
	if sessionID != "" {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT `+messageColumns+`
			FROM messages WHERE session_id = ? ORDER BY created_at ASC, rowid ASC`, sessionID)
	} else {
		rows, err = s.DB.QueryContext(ctx, `
			SELECT `+messageColumns+`
			FROM messages ORDER BY created_at ASC, rowid ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MarkMessageDelivered(ctx context.Context, id string) error {
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE messages SET delivered_at = ?
		WHERE id = ? AND delivered_at IS NULL`,
		now, id,
	)
	return err
}

const pendingMessagesQuery = `
	SELECT ` + messageColumns + `
	FROM messages
	WHERE session_id = ? AND delivered_at IS NULL AND needs_owner = 0
	ORDER BY created_at ASC, rowid ASC`

func (s *Store) TakeUndeliveredMessages(ctx context.Context, sessionID string) ([]Message, error) {
	if sessionID == "" {
		return nil, nil
	}
	now := s.nowUnix()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, pendingMessagesQuery, sessionID)
	if err != nil {
		return nil, err
	}
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	for i := range out {
		out[i].Body, err = InjectedMessageBody(s.Path, out[i])
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE messages SET delivered_at = ?
			WHERE id = ? AND delivered_at IS NULL`, now, out[i].ID); err != nil {
			return nil, err
		}
		out[i].DeliveredAt = sql.NullInt64{Int64: now, Valid: true}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

type targetNotFoundError struct {
	target string
}

func (e targetNotFoundError) Error() string {
	return MissingSessionMessage(e.target, fmt.Sprintf("session or job %q not found", e.target))
}

func (e targetNotFoundError) Is(target error) bool {
	return target == sql.ErrNoRows
}

func (s *Store) ResolveSessionTarget(ctx context.Context, target string) (Session, string, error) {
	if target == "" {
		return Session{}, "", errors.New("session or job id is required")
	}
	sess, err := s.GetSession(ctx, target)
	if err == nil {
		active, rErr := s.ResolveContinuation(ctx, sess.ID)
		if rErr != nil {
			return Session{}, "", rErr
		}
		jobID := active.JobID
		if jobID == "" {
			jobID = sess.JobID
		}
		return active, jobID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Session{}, "", err
	}
	job, err := s.GetJob(ctx, target)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Session{}, "", targetNotFoundError{target: target}
		}
		return Session{}, "", err
	}
	if job.SessionID != "" {
		sess, err := s.GetSession(ctx, job.SessionID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return Session{}, "", fmt.Errorf("session %q for job %q not found", job.SessionID, target)
			}
			return Session{}, "", err
		}
		active, rErr := s.ResolveContinuation(ctx, sess.ID)
		if rErr != nil {
			return Session{}, "", rErr
		}
		return active, job.ID, nil
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE job_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, job.ID)
	sess, err = scanSession(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Session{}, "", fmt.Errorf("job %q has no session", target)
		}
		return Session{}, "", err
	}
	active, rErr := s.ResolveContinuation(ctx, sess.ID)
	if rErr != nil {
		return Session{}, "", rErr
	}
	return active, job.ID, nil
}

func (s *Store) RecordJobChecks(ctx context.Context, jobID, status string, results []CheckResult) error {
	if results == nil {
		results = []CheckResult{}
	}
	resultsJSON, err := json.Marshal(results)
	if err != nil {
		return err
	}
	now := s.nowUnix()
	_, err = s.DB.ExecContext(ctx, `
		UPDATE jobs SET check_status = ?, check_results_json = ?, updated_at = ?
		WHERE id = ?`,
		status, string(resultsJSON), now, jobID,
	)
	return err
}

func (s *Store) RecordSessionCompaction(ctx context.Context, id string, at int64) error {
	if id == "" {
		return nil
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET last_compacted_at = ?, updated_at = ?
		WHERE id = ?`,
		at, now, id,
	)
	return err
}

func (s *Store) MarkSessionBase(ctx context.Context, id string) error {
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE sessions SET is_base = 1, updated_at = ?
		WHERE id = ?`,
		now, id,
	)
	if err != nil {
		return err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if aff == 0 {
		return sql.ErrNoRows
	}
	return nil
}

const jobForSessionQuery = `SELECT id FROM jobs WHERE session_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`

func (s *Store) FindJobForSession(ctx context.Context, sessionID string) (string, error) {
	if sessionID == "" {
		return "", nil
	}
	var jobID string
	err := s.DB.QueryRowContext(ctx, `SELECT job_id FROM sessions WHERE id = ?`, sessionID).Scan(&jobID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if jobID != "" {
		return jobID, nil
	}
	err = s.DB.QueryRowContext(ctx, jobForSessionQuery, sessionID).Scan(&jobID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return jobID, nil
}

func (s *Store) AddPromise(ctx context.Context, namespace, jobID, body string) (Promise, error) {
	if jobID == "" {
		return Promise{}, errors.New("job id is required")
	}
	if body == "" {
		return Promise{}, errors.New("promise text is required")
	}
	if _, err := s.GetJob(ctx, jobID); err != nil {
		return Promise{}, err
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	id, err := NewID("promise")
	if err != nil {
		return Promise{}, err
	}
	now := s.nowUnix()
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO promises (id, namespace, session_id, job_id, status, body, created_at, updated_at)
		VALUES (?, ?, '', ?, ?, ?, ?, ?)`,
		id, namespace, jobID, PromiseStatusOpen, body, now, now,
	)
	if err != nil {
		return Promise{}, err
	}
	return Promise{
		ID:        id,
		Namespace: namespace,
		JobID:     jobID,
		Status:    PromiseStatusOpen,
		Body:      body,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

func (s *Store) DonePromise(ctx context.Context, id string) (Promise, error) {
	now := s.nowUnix()
	res, err := s.DB.ExecContext(ctx, `
		UPDATE promises SET status = ?, updated_at = ?
		WHERE id = ?`,
		PromiseStatusDone, now, id,
	)
	if err != nil {
		return Promise{}, err
	}
	aff, err := res.RowsAffected()
	if err != nil {
		return Promise{}, err
	}
	if aff == 0 {
		return Promise{}, sql.ErrNoRows
	}
	var p Promise
	err = s.DB.QueryRowContext(ctx, `
		SELECT id, namespace, session_id, job_id, status, body, created_at, updated_at
		FROM promises WHERE id = ?`, id,
	).Scan(&p.ID, &p.Namespace, &p.SessionID, &p.JobID, &p.Status, &p.Body, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func (s *Store) ListOpenPromises(ctx context.Context, jobID string) ([]Promise, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, namespace, session_id, job_id, status, body, created_at, updated_at
		FROM promises
		WHERE job_id = ? AND status = ?
		ORDER BY created_at ASC, rowid ASC`,
		jobID, PromiseStatusOpen,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Promise
	for rows.Next() {
		var p Promise
		if err := rows.Scan(&p.ID, &p.Namespace, &p.SessionID, &p.JobID, &p.Status, &p.Body, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ListPromises(ctx context.Context, jobID string) ([]Promise, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, namespace, session_id, job_id, status, body, created_at, updated_at
		FROM promises
		WHERE job_id = ?
		ORDER BY created_at ASC, rowid ASC`,
		jobID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Promise
	for rows.Next() {
		var p Promise
		if err := rows.Scan(&p.ID, &p.Namespace, &p.SessionID, &p.JobID, &p.Status, &p.Body, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ListJobSessions(ctx context.Context, jobID string) ([]Session, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+sessionColumns+`
		FROM sessions
		WHERE job_id = ?
		   OR id = (SELECT session_id FROM jobs WHERE id = ? AND session_id != '')
		ORDER BY created_at ASC, rowid ASC`,
		jobID, jobID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

func (s *Store) SetJobSessionID(ctx context.Context, jobID, sessionID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET session_id = ?, updated_at = ? WHERE id = ?`, sessionID, s.nowUnix(), jobID)
	return err
}

func (s *Store) JobSessionID(ctx context.Context, job Job) (string, error) {
	if job.SessionID != "" {
		return job.SessionID, nil
	}
	var id string
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM sessions WHERE job_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, job.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Store) remoteJobForSession(ctx context.Context, sessionID string) (Session, string, error) {
	sess := Session{ID: sessionID}
	err := s.DB.QueryRowContext(ctx, `SELECT id, host, namespace FROM jobs WHERE session_id = ? AND host != '' ORDER BY created_at DESC, rowid DESC LIMIT 1`, sessionID).
		Scan(&sess.JobID, &sess.Host, &sess.Namespace)
	return sess, sess.JobID, err
}

func (s *Store) cachedSessionHost(ctx context.Context, sessionID string) (Session, error) {
	sess := Session{ID: sessionID}
	err := s.DB.QueryRowContext(ctx, `SELECT host, namespace, harness FROM session_hosts WHERE session_id = ?`, sessionID).
		Scan(&sess.Host, &sess.Namespace, &sess.Harness)
	return sess, err
}

func (s *Store) cacheSessionHost(ctx context.Context, sess Session) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO session_hosts (session_id, host, namespace, harness) VALUES (?, ?, ?, ?)
		ON CONFLICT(session_id) DO UPDATE SET host = excluded.host, namespace = excluded.namespace, harness = excluded.harness`,
		sess.ID, sess.Host, sess.Namespace, sess.Harness,
	)
	return err
}

func (s *Store) catalogSyncMarks(ctx context.Context, destination string) (pushedUntil, pulledUntil int64, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT pushed_until, pulled_until FROM catalog_sync WHERE destination = ?`, destination).
		Scan(&pushedUntil, &pulledUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return pushedUntil, pulledUntil, err
}

func (s *Store) saveCatalogSyncMarks(ctx context.Context, destination string, pushedUntil, pulledUntil int64) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO catalog_sync (destination, pushed_until, pulled_until) VALUES (?, ?, ?)
		ON CONFLICT(destination) DO UPDATE SET pushed_until = excluded.pushed_until, pulled_until = excluded.pulled_until`,
		destination, pushedUntil, pulledUntil,
	)
	return err
}
