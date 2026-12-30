-- The windows opened beside the main one, so they come back after a restart.

-- +goose Up

CREATE TABLE page_windows (
    id      INTEGER PRIMARY KEY,
    -- The page the window shows.
    page_id INTEGER NOT NULL REFERENCES pages (id) ON DELETE CASCADE
);

-- +goose Down

DROP TABLE page_windows;
