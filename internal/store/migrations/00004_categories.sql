-- File categories: named groups of changed files (such as "Tests"), each with
-- globs, a colour from the app's palette and a "Count in the estimate" switch.
-- They are set at three levels that add up: app-wide, per dashboard and per
-- repo. Names compare case-insensitively, because a dashboard or repo adds
-- globs to an app-wide category by naming it.
--
-- A category's globs are a JSON array of strings in one column: they are
-- always read and written together with their category, never queried on
-- their own. The colour is validated in Go against the palette, which will
-- grow.

-- +goose Up

-- Set once the shipped categories have been written into app_categories,
-- like ignore_defaults_seeded for the ignore globs.
ALTER TABLE app_settings ADD COLUMN category_defaults_seeded INTEGER NOT NULL DEFAULT 0
    CHECK (category_defaults_seeded IN (0, 1));

CREATE TABLE app_categories (
    position          INTEGER PRIMARY KEY CHECK (position >= 0),
    name              TEXT NOT NULL UNIQUE COLLATE NOCASE CHECK (trim(name) <> ''),
    color             TEXT NOT NULL CHECK (color <> ''),
    count_in_estimate INTEGER NOT NULL CHECK (count_in_estimate IN (0, 1)),
    globs             TEXT NOT NULL CHECK (json_valid(globs) AND json_type(globs) = 'array')
);

CREATE TABLE dashboard_categories (
    dashboard_id      INTEGER NOT NULL REFERENCES dashboards (id) ON DELETE CASCADE,
    position          INTEGER NOT NULL CHECK (position >= 0),
    name              TEXT NOT NULL COLLATE NOCASE CHECK (trim(name) <> ''),
    color             TEXT NOT NULL CHECK (color <> ''),
    count_in_estimate INTEGER NOT NULL CHECK (count_in_estimate IN (0, 1)),
    globs             TEXT NOT NULL CHECK (json_valid(globs) AND json_type(globs) = 'array'),
    PRIMARY KEY (dashboard_id, position),
    UNIQUE (dashboard_id, name)
);

CREATE TABLE repo_categories (
    repo_settings_id  INTEGER NOT NULL REFERENCES repo_settings (id) ON DELETE CASCADE,
    position          INTEGER NOT NULL CHECK (position >= 0),
    name              TEXT NOT NULL COLLATE NOCASE CHECK (trim(name) <> ''),
    color             TEXT NOT NULL CHECK (color <> ''),
    count_in_estimate INTEGER NOT NULL CHECK (count_in_estimate IN (0, 1)),
    globs             TEXT NOT NULL CHECK (json_valid(globs) AND json_type(globs) = 'array'),
    PRIMARY KEY (repo_settings_id, position),
    UNIQUE (repo_settings_id, name)
);

-- +goose Down

DROP TABLE repo_categories;
DROP TABLE dashboard_categories;
DROP TABLE app_categories;
ALTER TABLE app_settings DROP COLUMN category_defaults_seeded;
