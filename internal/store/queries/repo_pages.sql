-- The repos added to the sidebar directly, and the repo pages' stored
-- choices. Host and path compare case-insensitively through the columns'
-- COLLATE NOCASE.

-- name: ListSidebarRepos :many
SELECT provider_kind, server_host, account_login, repo_full_path
FROM sidebar_repos
ORDER BY repo_full_path, server_host, provider_kind;

-- name: CountSidebarRepos :one
SELECT COUNT(*) FROM sidebar_repos;

-- name: UpsertSidebarRepo :exec
INSERT INTO sidebar_repos (provider_kind, server_host, account_login, repo_full_path)
VALUES (?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, repo_full_path)
DO UPDATE SET account_login = excluded.account_login;

-- name: DeleteSidebarRepo :execrows
DELETE FROM sidebar_repos
WHERE provider_kind = ? AND server_host = ? AND repo_full_path = ?;

-- name: DeleteAllSidebarRepos :exec
DELETE FROM sidebar_repos;

-- name: GetRepoView :one
SELECT provider_kind, server_host, repo_full_path, mode, filter, sort, show_drafts, other_filter, other_sort, other_show_drafts
FROM repo_views
WHERE provider_kind = ? AND server_host = ? AND repo_full_path = ?;

-- name: ListRepoViews :many
SELECT provider_kind, server_host, repo_full_path, mode, filter, sort, show_drafts, other_filter, other_sort, other_show_drafts
FROM repo_views
ORDER BY provider_kind, server_host, repo_full_path;

-- name: UpsertRepoView :exec
INSERT INTO repo_views (provider_kind, server_host, repo_full_path, mode, filter, sort, show_drafts, other_filter, other_sort, other_show_drafts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (provider_kind, server_host, repo_full_path)
DO UPDATE SET mode = excluded.mode, filter = excluded.filter, sort = excluded.sort, show_drafts = excluded.show_drafts,
    other_filter = excluded.other_filter, other_sort = excluded.other_sort, other_show_drafts = excluded.other_show_drafts;

-- name: DeleteAllRepoViews :exec
DELETE FROM repo_views;
