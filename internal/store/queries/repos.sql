-- Per-repo settings. Host and path compare case-insensitively through the
-- columns' COLLATE NOCASE.

-- name: GetRepoSettings :one
SELECT id, provider_kind, server_host, repo_full_path, required_approvals
FROM repo_settings
WHERE provider_kind = ? AND server_host = ? AND repo_full_path = ?;

-- name: ListRepoSettings :many
SELECT id, provider_kind, server_host, repo_full_path, required_approvals
FROM repo_settings
ORDER BY provider_kind, server_host, repo_full_path;

-- name: UpsertRepoSettings :one
INSERT INTO repo_settings (provider_kind, server_host, repo_full_path, required_approvals)
VALUES (?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, repo_full_path)
DO UPDATE SET required_approvals = excluded.required_approvals
RETURNING id;

-- name: DeleteRepoSettings :exec
DELETE FROM repo_settings WHERE id = ?;

-- name: DeleteAllRepoSettings :exec
DELETE FROM repo_settings;

-- name: ListRepoIgnoreGlobs :many
SELECT glob FROM repo_ignore_globs WHERE repo_settings_id = ? ORDER BY position;

-- name: ListAllRepoIgnoreGlobs :many
SELECT repo_settings_id, glob FROM repo_ignore_globs ORDER BY repo_settings_id, position;

-- name: DeleteRepoIgnoreGlobs :exec
DELETE FROM repo_ignore_globs WHERE repo_settings_id = ?;

-- name: InsertRepoIgnoreGlob :exec
INSERT INTO repo_ignore_globs (repo_settings_id, position, glob) VALUES (?, ?, ?);
