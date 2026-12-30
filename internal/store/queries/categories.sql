-- File categories at the three levels: app-wide, per dashboard and per repo.

-- name: CategoryDefaultsSeeded :one
SELECT category_defaults_seeded FROM app_settings WHERE id = 1;

-- name: MarkCategoryDefaultsSeeded :exec
UPDATE app_settings SET category_defaults_seeded = 1 WHERE id = 1;

-- name: ListAppCategories :many
SELECT position, name, color, counts_as_progress, globs FROM app_categories ORDER BY position;

-- name: DeleteAppCategories :exec
DELETE FROM app_categories;

-- name: InsertAppCategory :exec
INSERT INTO app_categories (position, name, color, counts_as_progress, globs) VALUES (?, ?, ?, ?, ?);

-- name: ListDashboardCategories :many
SELECT dashboard_id, position, name, color, counts_as_progress, globs
FROM dashboard_categories WHERE dashboard_id = ? ORDER BY position;

-- name: ListAllDashboardCategories :many
SELECT dashboard_id, position, name, color, counts_as_progress, globs
FROM dashboard_categories ORDER BY dashboard_id, position;

-- name: DeleteDashboardCategories :exec
DELETE FROM dashboard_categories WHERE dashboard_id = ?;

-- name: InsertDashboardCategory :exec
INSERT INTO dashboard_categories (dashboard_id, position, name, color, counts_as_progress, globs)
VALUES (?, ?, ?, ?, ?, ?);

-- name: ListRepoCategories :many
SELECT repo_settings_id, position, name, color, counts_as_progress, globs
FROM repo_categories WHERE repo_settings_id = ? ORDER BY position;

-- name: ListAllRepoCategories :many
SELECT repo_settings_id, position, name, color, counts_as_progress, globs
FROM repo_categories ORDER BY repo_settings_id, position;

-- name: DeleteRepoCategories :exec
DELETE FROM repo_categories WHERE repo_settings_id = ?;

-- name: InsertRepoCategory :exec
INSERT INTO repo_categories (repo_settings_id, position, name, color, counts_as_progress, globs)
VALUES (?, ?, ?, ?, ?, ?);
