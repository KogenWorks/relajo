package runner

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
)

type AliasPeers struct {
	Hosts    map[string]HostConfig
	SSH      SSHRunner
	Warnings io.Writer
}

type peerReply struct {
	host   string
	output []byte
	err    error
}

func (p *AliasPeers) runOnEach(ctx context.Context, args []string, stdin []byte) []peerReply {
	var replies []peerReply
	for _, name := range slices.Sorted(maps.Keys(p.Hosts)) {
		if p.Hosts[name].SSH != "" {
			replies = append(replies, peerReply{host: name})
		}
	}
	var wg sync.WaitGroup
	for i := range replies {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
			defer cancel()
			replies[i].output, replies[i].err = p.SSH.RunSSH(ctx, p.Hosts[replies[i].host].SSH, args, bytes.NewReader(stdin))
		})
	}
	wg.Wait()
	return replies
}

func (p *AliasPeers) warn(host string, err error) {
	fmt.Fprintf(p.Warnings, "rel: session aliases not shared with host %q: %v\n", host, err)
}

func (s *Store) RefreshAliases(ctx context.Context) error {
	if s.AliasPeers == nil {
		return nil
	}
	for _, reply := range s.AliasPeers.runOnEach(ctx, []string{"rel", "sessions", "export", "--aliases"}, nil) {
		if reply.err != nil {
			s.AliasPeers.warn(reply.host, reply.err)
			continue
		}
		var rows []CatalogRow
		if err := json.Unmarshal(reply.output, &rows); err != nil {
			s.AliasPeers.warn(reply.host, fmt.Errorf("parse alias export: %w", err))
			continue
		}
		if _, err := s.MergeAliasRows(ctx, rows); err != nil {
			return fmt.Errorf("merge aliases from host %q: %w", reply.host, err)
		}
	}
	return nil
}

func (s *Store) publishAliases(ctx context.Context) error {
	if s.AliasPeers == nil {
		return nil
	}
	rows, err := s.ExportAliasRows(ctx, 0)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	for _, reply := range s.AliasPeers.runOnEach(ctx, []string{"rel", "sessions", "import", "--aliases"}, payload) {
		if reply.err != nil {
			s.AliasPeers.warn(reply.host, reply.err)
		}
	}
	return nil
}

func (s *Store) ExportAliasRows(ctx context.Context, since int64) ([]CatalogRow, error) {
	rows, err := s.ExportCatalogRows(ctx, "", since)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row CatalogRow) bool { return len(row.AliasRecords) == 0 })
	for i, row := range rows {
		rows[i] = aliasRoutingRow(row)
	}
	return rows, nil
}

func aliasRoutingRow(row CatalogRow) CatalogRow {
	return CatalogRow{
		ID:           row.ID,
		Namespace:    row.Namespace,
		Harness:      row.Harness,
		Kind:         row.Kind,
		Host:         row.Host,
		Cwd:          row.Cwd,
		Model:        row.Model,
		SupersededBy: row.SupersededBy,
		AliasRecords: row.AliasRecords,
	}
}

func (s *Store) MergeAliasRows(ctx context.Context, rows []CatalogRow) (int, error) {
	count := 0
	for _, row := range rows {
		_, err := s.GetSession(ctx, row.ID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			imported, err := s.ImportCatalogRows(ctx, []CatalogRow{row})
			if err != nil {
				return count, err
			}
			count += imported
		case err != nil:
			return count, err
		default:
			if err := s.importAliases(ctx, s.DB, row.ID, row.AliasRecords); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}
