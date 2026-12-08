-- App settings and the app-wide ignore globs.

-- name: GetAppSettings :one
SELECT reading_pace_lines_per_hour, refresh_interval_minutes, ignore_defaults_seeded
FROM app_settings
WHERE id = 1;

-- name: UpdateAppSettings :exec
UPDATE app_settings
SET reading_pace_lines_per_hour = ?, refresh_interval_minutes = ?
WHERE id = 1;

-- name: MarkIgnoreDefaultsSeeded :exec
UPDATE app_settings SET ignore_defaults_seeded = 1 WHERE id = 1;

-- name: ListAppIgnoreGlobs :many
SELECT glob FROM app_ignore_globs ORDER BY position;

-- name: DeleteAppIgnoreGlobs :exec
DELETE FROM app_ignore_globs;

-- name: InsertAppIgnoreGlob :exec
INSERT INTO app_ignore_globs (position, glob) VALUES (?, ?);

-- Providers.

-- name: ListProviders :many
SELECT kind, enabled FROM providers ORDER BY kind;

-- name: GetProvider :one
SELECT kind, enabled FROM providers WHERE kind = ?;

-- name: EnsureProvider :exec
INSERT INTO providers (kind) VALUES (?) ON CONFLICT (kind) DO NOTHING;

-- name: UpsertProvider :exec
INSERT INTO providers (kind, enabled) VALUES (?, ?)
ON CONFLICT (kind) DO UPDATE SET enabled = excluded.enabled;

-- name: DeleteProviders :exec
DELETE FROM providers;
