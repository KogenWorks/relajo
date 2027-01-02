package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func LearnHostName(ctx context.Context, store *Store, sshRunner SSHRunner, host HostConfig) error {
	if sshRunner == nil {
		sshRunner = ExecSSHRunner{}
	}
	ctx, cancel := context.WithTimeout(ctx, remoteInspectTimeout)
	defer cancel()
	hostname, err := sshRunner.RunSSH(ctx, host.SSH, []string{"hostname"}, nil)
	if err != nil {
		return fmt.Errorf("query hostname of host %q: %w", host.Name, err)
	}
	return store.rememberHostName(ctx, host.Name, host.SSH, string(hostname))
}

func (s *Store) rememberHostName(ctx context.Context, alias, destination, hostname string) error {
	hostname = strings.TrimSpace(hostname)
	if len(strings.Fields(hostname)) != 1 {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO remote_host_names (alias, ssh, hostname) VALUES (?, ?, ?)
		ON CONFLICT(alias) DO UPDATE SET ssh = excluded.ssh, hostname = excluded.hostname`,
		alias, destination, hostname)
	if err != nil {
		return fmt.Errorf("remember hostname of host %q: %w", alias, err)
	}
	return nil
}

func (s *Store) knownHostByName(ctx context.Context, cfg Config, hostname string) (host HostConfig, found bool, err error) {
	aliases := slices.Sorted(maps.Keys(cfg.Hosts))
	for _, alias := range aliases {
		destination := cfg.Hosts[alias].SSH
		if destination != "" && destination[strings.LastIndex(destination, "@")+1:] == hostname {
			host = cfg.Hosts[alias]
			host.Name = alias
			return host, true, nil
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT alias, ssh FROM remote_host_names WHERE hostname = ? ORDER BY alias`, hostname)
	if err != nil {
		return HostConfig{}, false, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var alias, destination string
		if err := rows.Scan(&alias, &destination); err != nil {
			return HostConfig{}, false, err
		}
		if host = cfg.Hosts[alias]; destination != "" && host.SSH == destination {
			host.Name = alias
			return host, true, nil
		}
	}
	return HostConfig{}, false, rows.Err()
}
