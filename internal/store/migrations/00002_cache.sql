-- The cache tables: the HTTP cache for conditional requests, the snapshots
-- of normalised pull request data, the last successful sync per repo and
-- account, and each repo's .gitattributes with the commit it came from.
--
-- Everything here can be fetched again from the forges, so these tables are
-- separate from the settings: they have no foreign keys into the settings
-- tables, export and import leave them out, and Store.ClearCache empties all
-- of them at once. Any table added here must be added to ClearCache as well.
--
-- Host, repo path and login columns use COLLATE NOCASE like the settings
-- tables, because the forges treat them case-insensitively.

-- +goose Up

-- One row per cached HTTP response. The key is built by the conditional
-- transport (internal/fetch) from the account, the method and the URL, so two
-- accounts never share an entry: the forges' ETags vary with the token. The
-- response column holds the whole stored response (status line, headers and
-- body) as the caching library serialises it; etag, last_modified and status
-- are copied out of it for inspection and pruning.
CREATE TABLE http_cache (
    cache_key     TEXT PRIMARY KEY CHECK (cache_key <> ''),
    etag          TEXT NOT NULL DEFAULT '',
    last_modified TEXT NOT NULL DEFAULT '',
    status        INTEGER NOT NULL CHECK (status BETWEEN 100 AND 599),
    response      BLOB NOT NULL,
    -- Unix milliseconds of the last store or revalidation.
    fetched_at    INTEGER NOT NULL
);

CREATE INDEX http_cache_fetched_at ON http_cache (fetched_at);

-- The normalised data of one open pull request as one account sees it. The
-- account is part of the key because several fields (review requested,
-- authored by me, the account's last review, the files' "Viewed" state) are
-- relative to it.
CREATE TABLE pull_request_snapshots (
    provider_kind  TEXT NOT NULL CHECK (provider_kind <> ''),
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    account_login  TEXT NOT NULL COLLATE NOCASE CHECK (account_login <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    number         INTEGER NOT NULL CHECK (number > 0),
    -- The pull request's updatedAt and head commit, for cheap change
    -- detection without decoding the JSON.
    updated_at     INTEGER NOT NULL,
    head_sha       TEXT NOT NULL DEFAULT '',
    -- The domain.PullRequest as JSON.
    data           BLOB NOT NULL,
    fetched_at     INTEGER NOT NULL,
    PRIMARY KEY (provider_kind, server_host, account_login, repo_full_path, number)
);

-- The last successful sync of a repo through one account.
CREATE TABLE repo_syncs (
    provider_kind  TEXT NOT NULL CHECK (provider_kind <> ''),
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    account_login  TEXT NOT NULL COLLATE NOCASE CHECK (account_login <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    synced_at      INTEGER NOT NULL,
    PRIMARY KEY (provider_kind, server_host, account_login, repo_full_path)
);

-- A repo's root .gitattributes on its default branch, refetched only when
-- the branch's head commit changes. It does not depend on the account.
CREATE TABLE repo_gitattributes (
    provider_kind  TEXT NOT NULL CHECK (provider_kind <> ''),
    server_host    TEXT NOT NULL COLLATE NOCASE CHECK (server_host <> ''),
    repo_full_path TEXT NOT NULL COLLATE NOCASE CHECK (repo_full_path <> ''),
    head_sha       TEXT NOT NULL CHECK (head_sha <> ''),
    content        TEXT NOT NULL,
    fetched_at     INTEGER NOT NULL,
    PRIMARY KEY (provider_kind, server_host, repo_full_path)
);

-- +goose Down

DROP TABLE repo_gitattributes;
DROP TABLE repo_syncs;
DROP TABLE pull_request_snapshots;
DROP INDEX http_cache_fetched_at;
DROP TABLE http_cache;
