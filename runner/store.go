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
	"time"

	_ "modernc.org/sqlite"
)

const (
	JobStatusQueued   = "queued"
	JobStatusRunning  = "running"
	JobStatusFinished = "finished"
	JobStatusFailed   = "failed"

	DefaultNamespace = "default"
)

type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

type Capability struct {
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
	AttachmentsDir    string
	CreatedAt         int64
	StartedAt         sql.NullInt64
	FinishedAt        sql.NullInt64
	UpdatedAt         int64
}

type Session struct {
	ID                 string
	Namespace          string
	Harness            string
	Transcript         string
	JobID              string
	ParentSessionID    string
	Family             string
	Model              string
	Depth              int
	Host               string
	StartedAt          int64
	LastCheckedAt      int64
	LastAction         string
	LastEntryAt        int64
	LastEntryCount     int
	State              string
	StuckClearedAt     int64
	StuckClearedCount  int
	StuckClearedTime   int64
	LastPingAt         int64
	LastPingEntryCount int
	LastPingEntryAt    int64
	StartedByRel       bool
	PID                sql.NullInt64
	PGID               sql.NullInt64
	ProcStartTime      string
	Cwd                string
	FirstPrompt        string
	ExitedAt           sql.NullInt64
	CreatedAt          int64
	UpdatedAt          int64
}

func OpenStore(path string) (*Store, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrateStore(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{
		DB:  db,
		Now: time.Now,
	}, nil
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

func migrateStore(db *sql.DB) error {
	stmts := []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA busy_timeout=5000`,
		`CREATE TABLE IF NOT EXISTS hosts (
			name TEXT PRIMARY KEY,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS capabilities (
			name TEXT PRIMARY KEY,
			max_concurrent INTEGER NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS meters (
			id TEXT PRIMARY KEY,
			scope TEXT NOT NULL,
			value INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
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
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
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
			attachments_dir TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			started_at INTEGER,
			finished_at INTEGER,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL DEFAULT 'default',
			session_id TEXT NOT NULL DEFAULT '',
			job_id TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			body TEXT NOT NULL,
			created_at INTEGER NOT NULL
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
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	if err := ensureSessionColumns(db); err != nil {
		return err
	}
	return ensureJobColumns(db)
}

func ensureJobColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(jobs)`)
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
		{"attachments_dir", `ALTER TABLE jobs ADD COLUMN attachments_dir TEXT NOT NULL DEFAULT ''`},
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := db.Exec(add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureSessionColumns(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(sessions)`)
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
	}
	for _, add := range additions {
		if !existing[add.name] {
			if _, err := db.Exec(add.ddl); err != nil {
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

func (s *Store) AddCapability(ctx context.Context, name string, maxConcurrent int) error {
	if name == "" {
		return errors.New("capability name is required")
	}
	if maxConcurrent < 1 {
		return fmt.Errorf("max must be at least 1, got %d", maxConcurrent)
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO capabilities (name, max_concurrent, created_at)
		VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET max_concurrent = excluded.max_concurrent`,
		name, maxConcurrent, now,
	)
	return err
}

func (s *Store) GetCapability(ctx context.Context, name string) (Capability, error) {
	var c Capability
	err := s.DB.QueryRowContext(ctx, `
		SELECT name, max_concurrent, created_at FROM capabilities WHERE name = ?`,
		name,
	).Scan(&c.Name, &c.MaxConcurrent, &c.CreatedAt)
	return c, err
}

type AddJobParams struct {
	ID                string
	Namespace         string
	Capability        string
	Command           []string
	Cwd               string
	Host              string
	AttachmentsDir    string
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
		if _, err := s.GetCapability(ctx, p.Capability); err != nil {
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
			host, attachments_dir, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, ns, p.Capability, string(cmdJSON), cwd, JobStatusQueued,
		idemp, p.ParentSessionID, p.SessionID, p.Tier, p.Depth, warn,
		p.Host, p.AttachmentsDir, now, now,
	)
	if err != nil {
		return Job{}, err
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
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

func scanJob(row interface{ Scan(dest ...any) error }) (Job, error) {
	var j Job
	var cmdJSON string
	var idemp, warn, wake int
	err := row.Scan(
		&j.ID, &j.Namespace, &j.Capability, &cmdJSON, &j.Cwd, &j.Status,
		&j.ExitCode, &j.Result, &idemp, &j.ParentSessionID, &j.SessionID, &j.Tier,
		&j.Depth, &warn, &j.PID, &j.PGID, &j.ProcStartTime, &j.LeaseExpiresAt,
		&wake, &j.Host, &j.AttachmentsDir, &j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.UpdatedAt,
	)
	if err != nil {
		return Job{}, err
	}
	if err := json.Unmarshal([]byte(cmdJSON), &j.Command); err != nil {
		return Job{}, err
	}
	j.Idempotent = idemp != 0
	j.WarnDepthExceeded = warn != 0
	j.WakeSent = wake != 0
	return j, nil
}

const jobColumns = `id, namespace, capability, command_json, cwd, status,
	exit_code, result, idempotent, parent_session_id, session_id, tier,
	depth, warn_depth_exceeded, pid, pgid, proc_start_time, lease_expires_at,
	wake_sent, host, attachments_dir, created_at, started_at, finished_at, updated_at`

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

func (s *Store) ReapExpiredLeases(ctx context.Context) (int, error) {
	now := s.nowUnix()
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE status = ? AND host = '' AND lease_expires_at IS NOT NULL AND lease_expires_at < ?`,
		JobStatusRunning, now,
	)
	if err != nil {
		return 0, err
	}
	var expired []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			_ = rows.Close()
			return 0, err
		}
		expired = append(expired, j)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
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
		if j.Idempotent {
			_, err = s.DB.ExecContext(ctx, `
				UPDATE jobs
				SET status = ?, pid = NULL, pgid = NULL, proc_start_time = '',
				    lease_expires_at = NULL, started_at = NULL, updated_at = ?
				WHERE id = ? AND status = ?`,
				JobStatusQueued, now, j.ID, JobStatusRunning,
			)
		} else {
			_, err = s.DB.ExecContext(ctx, `
				UPDATE jobs
				SET status = ?, result = 'lease expired',
				    lease_expires_at = NULL, finished_at = ?, updated_at = ?
				WHERE id = ? AND status = ?`,
				JobStatusFailed, now, now, j.ID, JobStatusRunning,
			)
		}
		if err != nil {
			return reaped, err
		}
		reaped++
	}
	return reaped, nil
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
		return s.GetJob(ctx, id)
	}
	if j.Status == JobStatusRunning {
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
	}
	return s.GetJob(ctx, id)
}

func (s *Store) ClaimNextJob(ctx context.Context, leaseDuration time.Duration) (*Job, error) {
	now := s.nowUnix()
	leaseExpires := s.nowTime().Add(leaseDuration).Unix()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRowContext(ctx, `
		SELECT j.id, j.namespace, j.capability, j.command_json, j.cwd, j.status,
		       j.exit_code, j.result, j.idempotent, j.parent_session_id, j.session_id, j.tier,
		       j.depth, j.warn_depth_exceeded, j.pid, j.pgid, j.proc_start_time, j.lease_expires_at,
		       j.wake_sent, j.host, j.attachments_dir, j.created_at, j.started_at, j.finished_at, j.updated_at
		FROM jobs j
		JOIN capabilities c ON c.name = j.capability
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
		UPDATE jobs SET status = ?, started_at = ?, lease_expires_at = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		JobStatusRunning, now, leaseExpires, now, j.ID, JobStatusQueued,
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
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs SET pid = ?, pgid = ?, proc_start_time = ?, updated_at = ?
		WHERE id = ?`,
		pid, pgid, startTime, now, id,
	)
	return err
}

func (s *Store) RenewJobLease(ctx context.Context, id string, leaseDuration time.Duration) error {
	now := s.nowTime()
	leaseExpires := now.Add(leaseDuration).Unix()
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs SET lease_expires_at = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		leaseExpires, now.Unix(), id, JobStatusRunning,
	)
	return err
}

func (s *Store) FinishJob(ctx context.Context, id string, exitCode int, result string) error {
	now := s.nowUnix()
	status := JobStatusFailed
	if exitCode == 0 {
		status = JobStatusFinished
	}
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs
		SET status = ?, exit_code = ?, result = ?, lease_expires_at = NULL, finished_at = ?, updated_at = ?
		WHERE id = ? AND status = ?`,
		status, exitCode, result, now, now, id, JobStatusRunning,
	)
	return err
}

func (s *Store) ListUnfinishedRemoteJobs(ctx context.Context) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+jobColumns+` FROM jobs
		WHERE host != '' AND status IN (?, ?)
		ORDER BY created_at ASC, rowid ASC`,
		JobStatusQueued, JobStatusRunning,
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
		_, err := s.DB.ExecContext(ctx, `
			UPDATE jobs
			SET status = ?, exit_code = ?, result = ?, finished_at = COALESCE(finished_at, ?), updated_at = ?
			WHERE id = ? AND status IN (?, ?)`,
			state.Status, exitCode, state.Result, now, now, id, JobStatusQueued, JobStatusRunning,
		)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `
		UPDATE jobs
		SET status = ?, exit_code = ?, result = ?, updated_at = ?
		WHERE id = ? AND status IN (?, ?)`,
		state.Status, exitCode, state.Result, now, id, JobStatusQueued, JobStatusRunning,
	)
	return err
}

func (s *Store) UpsertHost(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	now := s.nowUnix()
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO hosts (name, updated_at) VALUES (?, ?)
		ON CONFLICT(name) DO UPDATE SET updated_at = excluded.updated_at`,
		name, now,
	)
	return err
}

func (s *Store) UpsertSession(ctx context.Context, sess Session) error {
	if sess.ID == "" {
		return errors.New("session id is required")
	}
	if sess.Namespace == "" {
		sess.Namespace = DefaultNamespace
	}
	now := s.nowUnix()
	if sess.Host != "" {
		if err := s.UpsertHost(ctx, sess.Host); err != nil {
			return err
		}
	}
	startedByRel := 0
	if sess.StartedByRel {
		startedByRel = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO sessions (
			id, namespace, harness, transcript, job_id, parent_session_id,
			family, model, depth, host, started_at, last_checked_at,
			last_action, last_entry_at, last_entry_count, state,
			stuck_cleared_at, stuck_cleared_count, stuck_cleared_entry_at,
			last_ping_at, last_ping_entry_count, last_ping_entry_at,
			started_by_rel, pid, pgid, proc_start_time, cwd, first_prompt, exited_at,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			namespace = excluded.namespace,
			harness = excluded.harness,
			transcript = CASE WHEN excluded.transcript != '' THEN excluded.transcript ELSE sessions.transcript END,
			job_id = CASE WHEN excluded.job_id != '' THEN excluded.job_id ELSE sessions.job_id END,
			parent_session_id = CASE WHEN excluded.parent_session_id != '' THEN excluded.parent_session_id ELSE sessions.parent_session_id END,
			family = CASE WHEN excluded.family != '' THEN excluded.family ELSE sessions.family END,
			model = CASE WHEN excluded.model != '' THEN excluded.model ELSE sessions.model END,
			depth = CASE WHEN excluded.depth > sessions.depth THEN excluded.depth ELSE sessions.depth END,
			host = CASE WHEN excluded.host != '' THEN excluded.host ELSE sessions.host END,
			started_at = CASE WHEN excluded.started_at > 0 THEN excluded.started_at ELSE sessions.started_at END,
			last_action = CASE WHEN excluded.last_action != '' THEN excluded.last_action ELSE sessions.last_action END,
			last_entry_at = CASE WHEN excluded.last_entry_at > 0 THEN excluded.last_entry_at ELSE sessions.last_entry_at END,
			last_entry_count = CASE WHEN excluded.last_entry_count > 0 THEN excluded.last_entry_count ELSE sessions.last_entry_count END,
			state = CASE WHEN excluded.state != '' THEN excluded.state ELSE sessions.state END,
			started_by_rel = CASE WHEN excluded.started_by_rel != 0 THEN excluded.started_by_rel ELSE sessions.started_by_rel END,
			pid = CASE WHEN excluded.pid IS NOT NULL THEN excluded.pid ELSE sessions.pid END,
			pgid = CASE WHEN excluded.pgid IS NOT NULL THEN excluded.pgid ELSE sessions.pgid END,
			proc_start_time = CASE WHEN excluded.proc_start_time != '' THEN excluded.proc_start_time ELSE sessions.proc_start_time END,
			cwd = CASE WHEN excluded.cwd != '' THEN excluded.cwd ELSE sessions.cwd END,
			first_prompt = CASE WHEN excluded.first_prompt != '' THEN excluded.first_prompt ELSE sessions.first_prompt END,
			exited_at = CASE WHEN excluded.exited_at IS NOT NULL THEN excluded.exited_at ELSE sessions.exited_at END,
			updated_at = excluded.updated_at`,
		sess.ID, sess.Namespace, sess.Harness, sess.Transcript, sess.JobID, sess.ParentSessionID,
		sess.Family, sess.Model, sess.Depth, sess.Host, sess.StartedAt, sess.LastCheckedAt,
		sess.LastAction, sess.LastEntryAt, sess.LastEntryCount, sess.State,
		sess.StuckClearedAt, sess.StuckClearedCount, sess.StuckClearedTime,
		sess.LastPingAt, sess.LastPingEntryCount, sess.LastPingEntryAt,
		startedByRel, sess.PID, sess.PGID, sess.ProcStartTime, sess.Cwd, sess.FirstPrompt, sess.ExitedAt,
		now, now,
	)
	return err
}

const sessionColumns = `id, namespace, harness, transcript, job_id, parent_session_id,
	family, model, depth, host, started_at, last_checked_at,
	last_action, last_entry_at, last_entry_count, state,
	stuck_cleared_at, stuck_cleared_count, stuck_cleared_entry_at,
	last_ping_at, last_ping_entry_count, last_ping_entry_at,
	started_by_rel, pid, pgid, proc_start_time, cwd, first_prompt, exited_at,
	created_at, updated_at`

func scanSession(row interface{ Scan(dest ...any) error }) (Session, error) {
	var sess Session
	var startedByRel int
	err := row.Scan(
		&sess.ID, &sess.Namespace, &sess.Harness, &sess.Transcript, &sess.JobID, &sess.ParentSessionID,
		&sess.Family, &sess.Model, &sess.Depth, &sess.Host, &sess.StartedAt, &sess.LastCheckedAt,
		&sess.LastAction, &sess.LastEntryAt, &sess.LastEntryCount, &sess.State,
		&sess.StuckClearedAt, &sess.StuckClearedCount, &sess.StuckClearedTime,
		&sess.LastPingAt, &sess.LastPingEntryCount, &sess.LastPingEntryAt,
		&startedByRel, &sess.PID, &sess.PGID, &sess.ProcStartTime, &sess.Cwd, &sess.FirstPrompt, &sess.ExitedAt,
		&sess.CreatedAt, &sess.UpdatedAt,
	)
	sess.StartedByRel = startedByRel != 0
	return sess, err
}

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE id = ?`, id)
	return scanSession(row)
}

func (s *Store) ListSessions(ctx context.Context, namespace string) ([]Session, error) {
	var rows *sql.Rows
	var err error
	if namespace != "" {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE namespace = ? ORDER BY created_at ASC, rowid ASC`, namespace)
	} else {
		rows, err = s.DB.QueryContext(ctx, `SELECT `+sessionColumns+` FROM sessions ORDER BY created_at ASC, rowid ASC`)
	}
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
		SET state = 'idle', stuck_cleared_at = ?, stuck_cleared_count = ?, stuck_cleared_entry_at = ?, last_checked_at = ?, updated_at = ?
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
	res, err := s.DB.ExecContext(ctx, `
		UPDATE jobs SET wake_sent = 1, updated_at = ?
		WHERE id = ? AND wake_sent = 0`,
		now, id,
	)
	if err != nil {
		return false, err
	}
	aff, err := res.RowsAffected()
	return aff > 0, err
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

func (s *Store) SessionHasUnfinishedJob(ctx context.Context, sessionID string) (bool, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM jobs
		WHERE status IN (?, ?) AND parent_session_id = ?`,
		JobStatusQueued, JobStatusRunning, sessionID,
	).Scan(&count)
	return count > 0, err
}

func (s *Store) RecordMessage(ctx context.Context, namespace, sessionID, jobID, kind, body string) error {
	id, err := NewID("msg")
	if err != nil {
		return err
	}
	if namespace == "" {
		namespace = DefaultNamespace
	}
	_, err = s.DB.ExecContext(ctx, `
		INSERT INTO messages (id, namespace, session_id, job_id, kind, body, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, namespace, sessionID, jobID, kind, body, s.nowUnix(),
	)
	return err
}
