-- The repo pages: the repos added to the sidebar's "Repositories" group
-- directly (the group also lists every repo a dashboard pins, which needs no
-- row here), and the mode, filter, sort and drafts choice each repo page
-- opens with. Both are settings: they are exported and imported with the
-- others, and they follow a server through the foreign keys like pinned repos
-- do.

-- +goose Up

-- A repo added to the sidebar directly, read through one account. The
-- sidebar lists the repos by path, so there is no position.
CREATE TABLE sidebar_repos (
    provider_kind  TEXT NOT NULL,
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    account_login  TEXT NOT NULL COLLATE NOCASE CHECK (account_login <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    PRIMARY KEY (provider_kind, server_host, repo_full_path),
    FOREIGN KEY (provider_kind, server_host) REFERENCES servers (provider_kind, host)
        ON UPDATE CASCADE ON DELETE CASCADE
);

-- The choices a repo page opens with, saved as the page changes them. A
-- repo without a row opens in "Reviewing" with that mode's defaults. Mode
-- has a CHECK like the dashboards' mode; filter and sort are validated in Go.
CREATE TABLE repo_views (
    provider_kind  TEXT NOT NULL,
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    mode           TEXT NOT NULL CHECK (mode IN ('reviewing', 'my_prs')),
    filter         TEXT NOT NULL CHECK (filter <> ''),
    sort           TEXT NOT NULL CHECK (sort <> ''),
    show_drafts    INTEGER NOT NULL CHECK (show_drafts IN (0, 1)),
    PRIMARY KEY (provider_kind, server_host, repo_full_path),
    FOREIGN KEY (provider_kind, server_host) REFERENCES servers (provider_kind, host)
        ON UPDATE CASCADE ON DELETE CASCADE
);

-- +goose Down

DROP TABLE repo_views;
DROP TABLE sidebar_repos;
