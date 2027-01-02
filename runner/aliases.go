package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

var aliasNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

const jobIDPrefix = "job-"

type SessionAlias struct {
	Name      string
	SessionID string
	UpdatedAt int64
	Cleared   bool
}

type CatalogAlias struct {
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updated_at"`
	Cleared   bool   `json:"cleared,omitempty"`
}

func IsAliasName(name string) bool {
	_, uuidErr := uuid.Parse(name)
	return uuidErr != nil && !strings.HasPrefix(name, jobIDPrefix) && aliasNamePattern.MatchString(name)
}

func ValidateAliasName(name string) error {
	if !IsAliasName(name) {
		return fmt.Errorf("invalid alias %q: use up to 64 lowercase letters, digits, '-' or '_', starting with a letter, not a UUID and not starting with %q", name, jobIDPrefix)
	}
	return nil
}

func MissingSessionMessage(target, otherwise string) string {
	if IsAliasName(target) {
		return fmt.Sprintf("unknown alias %q: no session or job has that name", target)
	}
	return otherwise
}

type sqlExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func lookupAlias(ctx context.Context, db sqlExecutor, name string) (SessionAlias, error) {
	alias := SessionAlias{Name: name}
	err := db.QueryRowContext(ctx, `SELECT session_id, updated_at, cleared FROM session_aliases WHERE name = ?`, name).
		Scan(&alias.SessionID, &alias.UpdatedAt, &alias.Cleared)
	return alias, err
}

func (s *Store) ListAliases(ctx context.Context) (aliases []SessionAlias, err error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, session_id, updated_at, cleared FROM session_aliases ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var alias SessionAlias
		if err := rows.Scan(&alias.Name, &alias.SessionID, &alias.UpdatedAt, &alias.Cleared); err != nil {
			return nil, err
		}
		aliases = append(aliases, alias)
	}
	return aliases, rows.Err()
}

func (s *Store) AliasNames(ctx context.Context) (map[string][]string, error) {
	aliases, err := s.ListAliases(ctx)
	if err != nil {
		return nil, err
	}
	names := map[string][]string{}
	for _, alias := range aliases {
		if !alias.Cleared {
			names[alias.SessionID] = append(names[alias.SessionID], alias.Name)
		}
	}
	return names, nil
}

func (s *Store) SessionAliasNames(ctx context.Context, sessionID string) ([]string, error) {
	names, err := s.AliasNames(ctx)
	return names[sessionID], err
}

func (s *Store) AliasField(ctx context.Context, key, sessionID string) (string, error) {
	names, err := s.SessionAliasNames(ctx, sessionID)
	if err != nil || len(names) == 0 {
		return "", err
	}
	return " " + key + "=" + strings.Join(names, ","), nil
}

func (s *Store) ResolveAlias(ctx context.Context, target string) (string, error) {
	return s.resolveAlias(ctx, target, s.RefreshAliases)
}

func (s *Store) ResolveCachedAlias(ctx context.Context, target string) (string, error) {
	return s.resolveAlias(ctx, target, func(context.Context) error { return nil })
}

func (s *Store) resolveAlias(ctx context.Context, target string, refresh func(context.Context) error) (string, error) {
	if !IsAliasName(target) {
		return target, nil
	}
	_, err := s.GetSession(ctx, target)
	if !errors.Is(err, sql.ErrNoRows) {
		return target, err
	}
	alias, err := lookupAlias(ctx, s.DB, target)
	if errors.Is(err, sql.ErrNoRows) || err == nil && alias.Cleared {
		if err := refresh(ctx); err != nil {
			return target, err
		}
		alias, err = lookupAlias(ctx, s.DB, target)
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && alias.Cleared {
		return target, nil
	}
	return alias.SessionID, err
}

func (s *Store) SetAlias(ctx context.Context, name, sessionID string) error {
	if err := ValidateAliasName(name); err != nil {
		return err
	}
	if _, err := s.GetSession(ctx, sessionID); err != nil {
		return fmt.Errorf("alias %q: session %q: %w", name, sessionID, err)
	}
	if err := s.RefreshAliases(ctx); err != nil {
		return err
	}
	previous, err := lookupAlias(ctx, s.DB, name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := s.writeAlias(ctx, s.DB, SessionAlias{Name: name, SessionID: sessionID, UpdatedAt: s.aliasStampAfter(previous)}); err != nil {
		return err
	}
	return s.publishAliases(ctx)
}

func (s *Store) ClearAlias(ctx context.Context, name string) error {
	if err := s.RefreshAliases(ctx); err != nil {
		return err
	}
	alias, err := lookupAlias(ctx, s.DB, name)
	if errors.Is(err, sql.ErrNoRows) || err == nil && alias.Cleared {
		return fmt.Errorf("unknown alias %q", name)
	}
	if err != nil {
		return err
	}
	alias.Cleared = true
	alias.UpdatedAt = s.aliasStampAfter(alias)
	if err := s.writeAlias(ctx, s.DB, alias); err != nil {
		return err
	}
	return s.publishAliases(ctx)
}

func (s *Store) aliasStampAfter(previous SessionAlias) int64 {
	return max(s.nowTime().UnixNano(), previous.UpdatedAt+1)
}

func (s *Store) writeAlias(ctx context.Context, db sqlExecutor, alias SessionAlias) error {
	if _, err := db.ExecContext(ctx, `
		INSERT INTO session_aliases (name, session_id, updated_at, cleared) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET session_id = excluded.session_id, updated_at = excluded.updated_at, cleared = excluded.cleared`,
		alias.Name, alias.SessionID, alias.UpdatedAt, alias.Cleared); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `UPDATE sessions SET updated_at = ? WHERE id = ?`, s.nowUnix(), alias.SessionID)
	return err
}

func (s *Store) importAliases(ctx context.Context, db sqlExecutor, sessionID string, records []CatalogAlias) error {
	for _, record := range records {
		if err := ValidateAliasName(record.Name); err != nil {
			return err
		}
		previous, err := lookupAlias(ctx, db, record.Name)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && previous.UpdatedAt >= record.UpdatedAt {
			continue
		}
		alias := SessionAlias{Name: record.Name, SessionID: sessionID, UpdatedAt: record.UpdatedAt, Cleared: record.Cleared}
		if err := s.writeAlias(ctx, db, alias); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) attachAliasRecords(ctx context.Context, rows []CatalogRow) error {
	aliases, err := s.ListAliases(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		for _, alias := range aliases {
			if alias.SessionID == rows[i].ID {
				rows[i].AliasRecords = append(rows[i].AliasRecords, CatalogAlias{Name: alias.Name, UpdatedAt: alias.UpdatedAt, Cleared: alias.Cleared})
			}
		}
	}
	return nil
}

func AssignAlias(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, name, target string) (Session, error) {
	if err := ValidateAliasName(name); err != nil {
		return Session{}, err
	}
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	found, err := FindSession(ctx, store, cfg, sshRunner, target)
	if err != nil {
		return Session{}, err
	}
	if _, err := store.GetSession(ctx, found.ID); errors.Is(err, sql.ErrNoRows) {
		if err := importRemoteSession(ctx, store, cfg, sshRunner, found); err != nil {
			return Session{}, err
		}
	} else if err != nil {
		return Session{}, err
	}
	return found, store.SetAlias(ctx, name, found.ID)
}

func importRemoteSession(ctx context.Context, store *Store, cfg Config, sshRunner SSHRunner, sess Session) error {
	destination := cfg.Hosts[sess.Host].SSH
	if destination == "" {
		return fmt.Errorf("session %q: host %q is not configured with ssh", sess.ID, sess.Host)
	}
	row, found, err := probeHostForSession(ctx, sshRunner, destination, sess.ID)
	if err != nil {
		return fmt.Errorf("host %q unreachable: %w", sess.Host, err)
	}
	if !found {
		return fmt.Errorf("session %q not found on host %q", sess.ID, sess.Host)
	}
	_, err = store.ImportCatalogRows(ctx, []CatalogRow{row})
	return err
}

func mergeFleetAliases(known []SessionAlias, sessionID, reported string) string {
	var names []string
	for _, name := range strings.Split(reported, ",") {
		if name != "" && !slices.ContainsFunc(known, func(a SessionAlias) bool { return a.Name == name }) {
			names = append(names, name)
		}
	}
	for _, alias := range known {
		if alias.SessionID == sessionID && !alias.Cleared {
			names = append(names, alias.Name)
		}
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}
