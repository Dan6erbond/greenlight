-- The split view: which pages a main page shows side by side, in which order
-- and how wide. It describes this machine's screen, so it is not part of the
-- settings export.

-- +goose Up

-- A page that a split layout names: a dashboard or a repo page. The row goes
-- with its dashboard. A repo's row stays when the repo leaves the sidebar, so
-- its panes are back once it is listed again; layouts are read without it.
CREATE TABLE pages (
    id             INTEGER PRIMARY KEY,
    dashboard_id   INTEGER UNIQUE REFERENCES dashboards (id) ON DELETE CASCADE,
    provider_kind  TEXT,
    server_host    TEXT COLLATE NOCASE,
    repo_full_path TEXT COLLATE NOCASE,
    UNIQUE (provider_kind, server_host, repo_full_path),
    FOREIGN KEY (provider_kind, server_host) REFERENCES servers (provider_kind, host)
        ON UPDATE CASCADE ON DELETE CASCADE,
    CHECK (
        (dashboard_id IS NOT NULL AND provider_kind IS NULL AND server_host IS NULL AND repo_full_path IS NULL)
        OR (dashboard_id IS NULL AND provider_kind IS NOT NULL AND server_host IS NOT NULL AND repo_full_path IS NOT NULL)
    )
);

-- The panes of a main page's split, the main page's own pane included.
CREATE TABLE split_panes (
    main_page_id INTEGER NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL CHECK (position >= 0),
    page_id      INTEGER NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    -- The pane's width relative to the others.
    size         REAL NOT NULL CHECK (size > 0),
    PRIMARY KEY (main_page_id, position),
    UNIQUE (main_page_id, page_id)
);

-- +goose Down

DROP TABLE split_panes;
DROP TABLE pages;
