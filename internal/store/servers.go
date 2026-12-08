package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Dan6erbond/greenlight/internal/store/db"
)

// RenameServer changes a server's host, for a self-hosted forge that moved,
// in one transaction. Every pinned repo and repo setting on the server
// follows through the foreign keys' ON UPDATE CASCADE. A change of case only
// is allowed. It refuses, changing nothing, when the provider kind already
// has a server with the new host, because merging the two could pin a repo
// twice or give it two sets of settings; and it returns ErrNotFound when the
// old host is unknown. It returns the server as stored.
func (s *Store) RenameServer(ctx context.Context, providerKind, oldHost, newHost string) (Server, error) {
	var p problems
	from := normalizeServer(&p, Server{ProviderKind: providerKind, Host: oldHost})
	to := normalizeServer(&p, Server{ProviderKind: providerKind, Host: newHost})
	if err := p.err(); err != nil {
		return Server{}, err
	}
	err := s.tx(ctx, func(q *db.Queries) error {
		if !strings.EqualFold(from.Host, to.Host) {
			_, err := q.GetServer(ctx, db.GetServerParams{ProviderKind: to.ProviderKind, Host: to.Host})
			if err == nil {
				return &ValidationError{Problems: []string{fmt.Sprintf(
					"%s already has a server %s, so %s cannot be renamed to it", to.ProviderKind, to.Host, from.Host)}}
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("reading the server %s: %w", to.Host, err)
			}
		}
		n, err := q.RenameServer(ctx, db.RenameServerParams{NewHost: to.Host, ProviderKind: from.ProviderKind, OldHost: from.Host})
		if err != nil {
			return fmt.Errorf("renaming the server %s to %s: %w", from.Host, to.Host, err)
		}
		if n == 0 {
			return fmt.Errorf("the server %s of %s: %w", from.Host, from.ProviderKind, ErrNotFound)
		}
		return nil
	})
	if err != nil {
		return Server{}, err
	}
	return to, nil
}

// UpdatePinnedRepo changes one pinned repo of a dashboard in place, keeping
// its position and provider kind: its server, the account that reads it and
// its full path. It is for fixing a repo that moved or can no longer be
// found. A server not known yet is recorded. It returns the dashboard as
// stored, ErrNotFound when the dashboard has no repo at that position, and a
// ValidationError when the dashboard already pins the new repo elsewhere.
func (s *Store) UpdatePinnedRepo(ctx context.Context, dashboardID int64, position int, serverHost, accountLogin, repoFullPath string) (Dashboard, error) {
	var out Dashboard
	err := s.tx(ctx, func(q *db.Queries) error {
		cur, err := q.GetDashboardRepo(ctx, db.GetDashboardRepoParams{DashboardID: dashboardID, Position: int64(position)})
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("pinned repo %d of dashboard %d: %w", position, dashboardID, ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("reading pinned repo %d of dashboard %d: %w", position, dashboardID, err)
		}
		var p problems
		label := fmt.Sprintf("dashboard %d", dashboardID)
		repos := normalizePinnedRepos(&p, []PinnedRepo{{
			ProviderKind: cur.ProviderKind, ServerHost: serverHost, AccountLogin: accountLogin, RepoFullPath: repoFullPath,
		}}, label)
		if err := p.err(); err != nil {
			return err
		}
		r := repos[0]
		others, err := q.ListDashboardRepos(ctx, dashboardID)
		if err != nil {
			return fmt.Errorf("reading the pinned repos of dashboard %d: %w", dashboardID, err)
		}
		key := repoKeyString(r.ProviderKind, r.ServerHost, r.RepoFullPath)
		for _, o := range others {
			if o.Position != int64(position) && repoKeyString(o.ProviderKind, o.ServerHost, o.RepoFullPath) == key {
				return &ValidationError{Problems: []string{fmt.Sprintf("%s already pins %s on %s", label, r.RepoFullPath, r.ServerHost)}}
			}
		}
		if err := ensureServer(ctx, q, r.ProviderKind, r.ServerHost); err != nil {
			return err
		}
		if _, err := q.UpdateDashboardRepo(ctx, db.UpdateDashboardRepoParams{
			ServerHost: r.ServerHost, AccountLogin: r.AccountLogin, RepoFullPath: r.RepoFullPath,
			DashboardID: dashboardID, Position: int64(position),
		}); err != nil {
			return fmt.Errorf("saving pinned repo %d of dashboard %d: %w", position, dashboardID, err)
		}
		out, err = readDashboard(ctx, q, dashboardID)
		return err
	})
	return out, err
}
