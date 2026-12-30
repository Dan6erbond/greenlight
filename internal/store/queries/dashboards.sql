-- Dashboards, their pinned repos and excluded authors.

-- name: ListDashboards :many
SELECT id, name, mode, default_filter, default_sort, show_drafts, position, other_filter, other_sort, other_show_drafts
FROM dashboards
ORDER BY position, id;

-- name: GetDashboard :one
SELECT id, name, mode, default_filter, default_sort, show_drafts, position, other_filter, other_sort, other_show_drafts
FROM dashboards
WHERE id = ?;

-- name: NextDashboardPosition :one
SELECT CAST(COALESCE(MAX(position) + 1, 0) AS INTEGER) AS next_position FROM dashboards;

-- name: InsertDashboard :one
INSERT INTO dashboards (name, mode, default_filter, default_sort, show_drafts, position, other_filter, other_sort, other_show_drafts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: InsertDashboardWithID :exec
INSERT INTO dashboards (id, name, mode, default_filter, default_sort, show_drafts, position, other_filter, other_sort, other_show_drafts)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateDashboard :execrows
UPDATE dashboards
SET name = ?, mode = ?, default_filter = ?, default_sort = ?, show_drafts = ?,
    other_filter = ?, other_sort = ?, other_show_drafts = ?
WHERE id = ?;

-- name: SetDashboardPosition :execrows
UPDATE dashboards SET position = ? WHERE id = ?;

-- name: DeleteDashboard :execrows
DELETE FROM dashboards WHERE id = ?;

-- name: DeleteAllDashboards :exec
DELETE FROM dashboards;

-- name: ListDashboardIDs :many
SELECT id FROM dashboards ORDER BY position, id;

-- name: ListAllDashboardRepos :many
SELECT dashboard_id, position, provider_kind, server_host, account_login, repo_full_path
FROM dashboard_repos
ORDER BY dashboard_id, position;

-- name: ListDashboardRepos :many
SELECT dashboard_id, position, provider_kind, server_host, account_login, repo_full_path
FROM dashboard_repos
WHERE dashboard_id = ?
ORDER BY position;

-- name: DeleteDashboardRepos :exec
DELETE FROM dashboard_repos WHERE dashboard_id = ?;

-- name: InsertDashboardRepo :exec
INSERT INTO dashboard_repos (dashboard_id, position, provider_kind, server_host, account_login, repo_full_path)
VALUES (?, ?, ?, ?, ?, ?);

-- name: ListAllExcludedAuthors :many
SELECT dashboard_id, position, login
FROM dashboard_excluded_authors
ORDER BY dashboard_id, position;

-- name: ListExcludedAuthors :many
SELECT login FROM dashboard_excluded_authors WHERE dashboard_id = ? ORDER BY position;

-- name: DeleteExcludedAuthors :exec
DELETE FROM dashboard_excluded_authors WHERE dashboard_id = ?;

-- name: InsertExcludedAuthor :exec
INSERT INTO dashboard_excluded_authors (dashboard_id, position, login) VALUES (?, ?, ?);

-- name: GetDashboardRepo :one
SELECT dashboard_id, position, provider_kind, server_host, account_login, repo_full_path
FROM dashboard_repos
WHERE dashboard_id = ? AND position = ?;

-- name: UpdateDashboardRepo :execrows
UPDATE dashboard_repos
SET server_host = sqlc.arg(server_host), account_login = sqlc.arg(account_login), repo_full_path = sqlc.arg(repo_full_path)
WHERE dashboard_id = sqlc.arg(dashboard_id) AND position = sqlc.arg(position);
