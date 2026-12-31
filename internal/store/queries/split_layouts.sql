-- The pages that split layouts name, and the layouts' panes. Host and path
-- compare case-insensitively through the columns' COLLATE NOCASE.

-- name: EnsureDashboardPage :exec
INSERT INTO pages (dashboard_id) VALUES (?) ON CONFLICT DO NOTHING;

-- name: GetDashboardPageID :one
SELECT id FROM pages WHERE dashboard_id = ?;

-- name: EnsureRepoPage :exec
INSERT INTO pages (provider_kind, server_host, repo_full_path) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: GetRepoPageID :one
SELECT id FROM pages WHERE provider_kind = ? AND server_host = ? AND repo_full_path = ?;

-- name: ListSplitPanes :many
-- listed is 0 for a repo that has left the sidebar: no dashboard pins it and
-- it is not added directly.
SELECT pages.dashboard_id, pages.provider_kind, pages.server_host, pages.repo_full_path, split_panes.size,
    CAST(pages.dashboard_id IS NOT NULL
        OR EXISTS (
            SELECT 1 FROM sidebar_repos s
            WHERE s.provider_kind = pages.provider_kind AND s.server_host = pages.server_host AND s.repo_full_path = pages.repo_full_path
        )
        OR EXISTS (
            SELECT 1 FROM dashboard_repos d
            WHERE d.provider_kind = pages.provider_kind AND d.server_host = pages.server_host AND d.repo_full_path = pages.repo_full_path
        ) AS INTEGER) AS listed
FROM split_panes JOIN pages ON pages.id = split_panes.page_id
WHERE split_panes.main_page_id = ?
ORDER BY split_panes.position;

-- name: ListSplitMainPages :many
SELECT id, dashboard_id, provider_kind, server_host, repo_full_path
FROM pages
WHERE id IN (SELECT main_page_id FROM split_panes);

-- name: DeleteSplitPanes :exec
DELETE FROM split_panes WHERE main_page_id = ?;

-- name: InsertSplitPane :exec
INSERT INTO split_panes (main_page_id, position, page_id, size) VALUES (?, ?, ?, ?);
