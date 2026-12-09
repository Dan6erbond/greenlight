-- The cache tables. Times are Unix milliseconds.

-- name: GetHTTPCache :one
SELECT cache_key, etag, last_modified, status, response, fetched_at
FROM http_cache
WHERE cache_key = ?;

-- name: UpsertHTTPCache :exec
INSERT INTO http_cache (cache_key, etag, last_modified, status, response, fetched_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (cache_key) DO UPDATE SET
    etag = excluded.etag,
    last_modified = excluded.last_modified,
    status = excluded.status,
    response = excluded.response,
    fetched_at = excluded.fetched_at;

-- name: DeleteHTTPCache :exec
DELETE FROM http_cache WHERE cache_key = ?;

-- name: DeleteHTTPCacheBefore :execrows
DELETE FROM http_cache WHERE fetched_at < ?;

-- name: ListPullRequestSnapshots :many
SELECT number, updated_at, head_sha, data, fetched_at
FROM pull_request_snapshots
WHERE provider_kind = ? AND server_host = ? AND account_login = ? AND repo_full_path = ?
ORDER BY number;

-- name: UpsertPullRequestSnapshot :exec
INSERT INTO pull_request_snapshots
    (provider_kind, server_host, account_login, repo_full_path, number, updated_at, head_sha, data, fetched_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, account_login, repo_full_path, number) DO UPDATE SET
    updated_at = excluded.updated_at,
    head_sha = excluded.head_sha,
    data = excluded.data,
    fetched_at = excluded.fetched_at;

-- name: DeletePullRequestSnapshot :exec
DELETE FROM pull_request_snapshots
WHERE provider_kind = ? AND server_host = ? AND account_login = ? AND repo_full_path = ? AND number = ?;

-- name: GetRepoSync :one
SELECT synced_at
FROM repo_syncs
WHERE provider_kind = ? AND server_host = ? AND account_login = ? AND repo_full_path = ?;

-- name: UpsertRepoSync :exec
INSERT INTO repo_syncs (provider_kind, server_host, account_login, repo_full_path, synced_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, account_login, repo_full_path) DO UPDATE SET
    synced_at = excluded.synced_at;

-- name: GetRepoGitAttributes :one
SELECT head_sha, content, fetched_at
FROM repo_gitattributes
WHERE provider_kind = ? AND server_host = ? AND repo_full_path = ?;

-- name: UpsertRepoGitAttributes :exec
INSERT INTO repo_gitattributes (provider_kind, server_host, repo_full_path, head_sha, content, fetched_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, repo_full_path) DO UPDATE SET
    head_sha = excluded.head_sha,
    content = excluded.content,
    fetched_at = excluded.fetched_at;

-- name: DeleteAllHTTPCache :exec
DELETE FROM http_cache;

-- name: DeleteAllPullRequestSnapshots :exec
DELETE FROM pull_request_snapshots;

-- name: DeleteAllRepoSyncs :exec
DELETE FROM repo_syncs;

-- name: DeleteAllRepoGitAttributes :exec
DELETE FROM repo_gitattributes;

-- name: ListPullRequestVersions :many
SELECT number, updated_at, head_sha
FROM pull_request_snapshots
WHERE provider_kind = ? AND server_host = ? AND account_login = ? AND repo_full_path = ?
ORDER BY number;

-- name: DeleteHTTPCacheWithKeySuffix :execrows
DELETE FROM http_cache
WHERE substr(cache_key, -length(CAST(sqlc.arg(suffix) AS TEXT))) = CAST(sqlc.arg(suffix) AS TEXT);

-- name: DeleteAccountPullRequestSnapshots :exec
DELETE FROM pull_request_snapshots
WHERE provider_kind = ? AND server_host = ? AND account_login = ?;

-- name: DeleteAccountRepoSyncs :exec
DELETE FROM repo_syncs
WHERE provider_kind = ? AND server_host = ? AND account_login = ?;
