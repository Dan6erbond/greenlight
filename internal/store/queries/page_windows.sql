-- The windows opened beside the main one.

-- name: ListPageWindows :many
SELECT page_windows.id, pages.dashboard_id, pages.provider_kind, pages.server_host, pages.repo_full_path
FROM page_windows JOIN pages ON pages.id = page_windows.page_id
ORDER BY page_windows.id;

-- name: InsertPageWindow :one
INSERT INTO page_windows (page_id) VALUES (?) RETURNING id;

-- name: UpsertPageWindow :exec
INSERT INTO page_windows (id, page_id) VALUES (?, ?)
ON CONFLICT (id) DO UPDATE SET page_id = excluded.page_id;

-- name: DeletePageWindow :exec
DELETE FROM page_windows WHERE id = ?;
