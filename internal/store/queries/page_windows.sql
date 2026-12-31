-- The windows opened beside the main one.

-- name: ListPageWindows :many
SELECT page_windows.id, pages.dashboard_id, pages.provider_kind, pages.server_host, pages.repo_full_path,
    page_windows.x, page_windows.y, page_windows.width, page_windows.height, page_windows.maximised
FROM page_windows JOIN pages ON pages.id = page_windows.page_id
ORDER BY page_windows.id;

-- name: SavePageWindow :one
-- A NULL id adds a window.
INSERT INTO page_windows (id, page_id, x, y, width, height, maximised)
VALUES (sqlc.narg(id), sqlc.arg(page_id), sqlc.arg(x), sqlc.arg(y), sqlc.arg(width), sqlc.arg(height), sqlc.arg(maximised))
ON CONFLICT (id) DO UPDATE SET page_id = excluded.page_id,
    x = excluded.x, y = excluded.y, width = excluded.width, height = excluded.height, maximised = excluded.maximised
RETURNING id;

-- name: DeletePageWindow :exec
DELETE FROM page_windows WHERE id = ?;

-- name: DeleteUnlistedPageWindows :exec
-- The windows of repos that have left the sidebar (see ListSplitPanes).
DELETE FROM page_windows WHERE page_id IN (
    SELECT pages.id FROM pages
    WHERE pages.dashboard_id IS NULL
        AND NOT EXISTS (
            SELECT 1 FROM sidebar_repos s
            WHERE s.provider_kind = pages.provider_kind AND s.server_host = pages.server_host AND s.repo_full_path = pages.repo_full_path
        )
        AND NOT EXISTS (
            SELECT 1 FROM dashboard_repos d
            WHERE d.provider_kind = pages.provider_kind AND d.server_host = pages.server_host AND d.repo_full_path = pages.repo_full_path
        )
);
