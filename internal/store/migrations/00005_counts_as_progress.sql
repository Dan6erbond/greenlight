-- The category switch "Count in the estimate" becomes "Counts as progress":
-- on means the category's unviewed files count as progress straight away and
-- stay out of the lines left and the time estimate. It starts on for every
-- existing category, whichever way the old switch was set.

-- +goose Up

ALTER TABLE app_categories RENAME COLUMN count_in_estimate TO counts_as_progress;
ALTER TABLE dashboard_categories RENAME COLUMN count_in_estimate TO counts_as_progress;
ALTER TABLE repo_categories RENAME COLUMN count_in_estimate TO counts_as_progress;
UPDATE app_categories SET counts_as_progress = 1;
UPDATE dashboard_categories SET counts_as_progress = 1;
UPDATE repo_categories SET counts_as_progress = 1;

-- +goose Down

UPDATE app_categories SET counts_as_progress = 1 - counts_as_progress;
UPDATE dashboard_categories SET counts_as_progress = 1 - counts_as_progress;
UPDATE repo_categories SET counts_as_progress = 1 - counts_as_progress;
ALTER TABLE app_categories RENAME COLUMN counts_as_progress TO count_in_estimate;
ALTER TABLE dashboard_categories RENAME COLUMN counts_as_progress TO count_in_estimate;
ALTER TABLE repo_categories RENAME COLUMN counts_as_progress TO count_in_estimate;
