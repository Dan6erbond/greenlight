-- The settings tables: app settings with the app-wide ignore globs, the
-- providers and their servers, the dashboards with their pinned repos and
-- excluded authors, and the per-repo settings. The cache tables come with the
-- cache and sync layer.
--
-- Mode, filter and sort values are validated in Go. Only the closed sets (the
-- mode and the theme) have a CHECK constraint here; filters and sorts will
-- grow, and widening a CHECK in SQLite means rebuilding the table.
--
-- Host and repo path columns use COLLATE NOCASE, because both forges treat
-- them case-insensitively, so equality, uniqueness and lookups ignore case.

-- +goose Up

-- Exactly one row (id = 1), created here with the shipped defaults. Upper
-- limits are validated in Go.
CREATE TABLE app_settings (
    id                          INTEGER PRIMARY KEY CHECK (id = 1),
    reading_pace_lines_per_hour INTEGER NOT NULL DEFAULT 300 CHECK (reading_pace_lines_per_hour > 0),
    refresh_interval_minutes    INTEGER NOT NULL DEFAULT 5 CHECK (refresh_interval_minutes >= 2),
    -- The app's colour theme: follow the system, or always light or dark.
    theme                       TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('system', 'light', 'dark')),
    -- Set once the shipped ignore globs have been written into
    -- app_ignore_globs. The globs live in Go (internal/defaults), so the store
    -- seeds them on open rather than this migration.
    ignore_defaults_seeded      INTEGER NOT NULL DEFAULT 0 CHECK (ignore_defaults_seeded IN (0, 1))
);

INSERT INTO app_settings (id) VALUES (1);

-- The app-wide ignore globs, in the order the user sees them.
CREATE TABLE app_ignore_globs (
    position INTEGER PRIMARY KEY CHECK (position >= 0),
    glob     TEXT NOT NULL UNIQUE CHECK (glob <> '')
);

-- One row per provider kind. The kind is an open identifier ("github",
-- "gitlab", later "gitea" and others), so there is no list of allowed values.
-- Rows are created on demand; a kind without a row counts as enabled.
CREATE TABLE providers (
    kind    TEXT PRIMARY KEY CHECK (kind <> '' AND kind = lower(kind)),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1))
);

INSERT INTO providers (kind) VALUES ('github'), ('gitlab');

-- The servers of each provider kind (github.com, a GitLab instance). Servers
-- are discovered at runtime, so the store creates a row whenever a pinned
-- repo or repo setting uses a server it does not know yet. A later migration
-- adds a source column (discovered or added by hand) for manually added
-- servers, defaulting to discovered for these rows.
CREATE TABLE servers (
    id            INTEGER PRIMARY KEY,
    provider_kind TEXT NOT NULL REFERENCES providers (kind) ON UPDATE CASCADE,
    host          TEXT NOT NULL COLLATE NOCASE CHECK (host <> ''),
    UNIQUE (provider_kind, host)
);

-- AUTOINCREMENT, so a deleted dashboard's id is never handed out again and a
-- stale link or route never opens another dashboard.
CREATE TABLE dashboards (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    name           TEXT NOT NULL CHECK (trim(name) <> ''),
    mode           TEXT NOT NULL CHECK (mode IN ('reviewing', 'my_prs')),
    default_filter TEXT NOT NULL CHECK (default_filter <> ''),
    default_sort   TEXT NOT NULL CHECK (default_sort <> ''),
    show_drafts    INTEGER NOT NULL CHECK (show_drafts IN (0, 1)),
    -- Order in the sidebar, 0 first. Not unique, so a reorder can rewrite the
    -- positions row by row; ties fall back to the id.
    position       INTEGER NOT NULL CHECK (position >= 0)
);

-- The repos a dashboard pins, in order, each read through one account.
CREATE TABLE dashboard_repos (
    dashboard_id   INTEGER NOT NULL REFERENCES dashboards (id) ON DELETE CASCADE,
    position       INTEGER NOT NULL CHECK (position >= 0),
    provider_kind  TEXT NOT NULL,
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    account_login  TEXT NOT NULL COLLATE NOCASE CHECK (account_login <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    PRIMARY KEY (dashboard_id, position),
    -- A repo is pinned at most once per dashboard, whichever account reads it.
    UNIQUE (dashboard_id, provider_kind, server_host, repo_full_path),
    FOREIGN KEY (provider_kind, server_host) REFERENCES servers (provider_kind, host)
        ON UPDATE CASCADE ON DELETE CASCADE
);

-- Authors whose pull requests a dashboard leaves out (bots such as Dependabot).
CREATE TABLE dashboard_excluded_authors (
    dashboard_id INTEGER NOT NULL REFERENCES dashboards (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position >= 0),
    login        TEXT NOT NULL COLLATE NOCASE CHECK (login <> ''),
    PRIMARY KEY (dashboard_id, position),
    UNIQUE (dashboard_id, login)
);

-- Settings for one repo, applied on every dashboard that pins it. The key is
-- provider kind, server host and repo path, without the account.
CREATE TABLE repo_settings (
    id                 INTEGER PRIMARY KEY,
    provider_kind      TEXT NOT NULL,
    server_host        TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    repo_full_path     TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    -- "Required approvals": NULL means automatic (follow the forge), a number
    -- (zero included) overrides it.
    required_approvals INTEGER CHECK (required_approvals IS NULL OR required_approvals >= 0),
    UNIQUE (provider_kind, server_host, repo_full_path),
    FOREIGN KEY (provider_kind, server_host) REFERENCES servers (provider_kind, host)
        ON UPDATE CASCADE ON DELETE CASCADE
);

-- A repo's own ignore globs, in order.
CREATE TABLE repo_ignore_globs (
    repo_settings_id INTEGER NOT NULL REFERENCES repo_settings (id) ON DELETE CASCADE,
    position         INTEGER NOT NULL CHECK (position >= 0),
    glob             TEXT NOT NULL CHECK (glob <> ''),
    PRIMARY KEY (repo_settings_id, position),
    UNIQUE (repo_settings_id, glob)
);

-- +goose Down

DROP TABLE repo_ignore_globs;
DROP TABLE repo_settings;
DROP TABLE dashboard_excluded_authors;
DROP TABLE dashboard_repos;
DROP TABLE dashboards;
DROP TABLE servers;
DROP TABLE providers;
DROP TABLE app_ignore_globs;
DROP TABLE app_settings;
