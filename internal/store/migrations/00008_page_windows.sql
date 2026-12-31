-- The windows opened beside the main one, so they come back after a restart.
-- Like the split view, they describe this machine's screens and are not part
-- of the settings export.

-- +goose Up

CREATE TABLE page_windows (
    -- Never reused: a window whose page was deleted has no row until it goes
    -- to another page.
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    -- The page the window shows, or showed last.
    page_id   INTEGER NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    -- Where the window is when it is not maximised, in the display-independent
    -- pixels Wails uses. All are 0 until the window reported its place.
    x         INTEGER NOT NULL,
    y         INTEGER NOT NULL,
    width     INTEGER NOT NULL,
    height    INTEGER NOT NULL,
    maximised INTEGER NOT NULL
);

-- +goose Down

DROP TABLE page_windows;
