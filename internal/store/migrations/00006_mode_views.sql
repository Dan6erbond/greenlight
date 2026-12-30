-- Dashboards and repo pages each remember a filter, sort and drafts choice
-- per mode. The existing columns hold the current mode's; these hold the
-- other mode's (there are two), and the two sets trade places when the mode
-- changes.

-- +goose Up

-- The defaults are those of "My PRs", the other mode of a "Reviewing" row;
-- the updates give the "My PRs" rows the defaults of "Reviewing". Their
-- filter moves over: only "Reviewing" has one, so it was chosen there.
ALTER TABLE dashboards ADD COLUMN other_filter TEXT NOT NULL DEFAULT 'needs_my_review' CHECK (other_filter <> '');
ALTER TABLE dashboards ADD COLUMN other_sort TEXT NOT NULL DEFAULT 'needs_my_action' CHECK (other_sort <> '');
ALTER TABLE dashboards ADD COLUMN other_show_drafts INTEGER NOT NULL DEFAULT 1 CHECK (other_show_drafts IN (0, 1));
UPDATE dashboards SET other_filter = default_filter, other_sort = 'quick_wins', other_show_drafts = 0 WHERE mode = 'my_prs';

ALTER TABLE repo_views ADD COLUMN other_filter TEXT NOT NULL DEFAULT 'needs_my_review' CHECK (other_filter <> '');
ALTER TABLE repo_views ADD COLUMN other_sort TEXT NOT NULL DEFAULT 'needs_my_action' CHECK (other_sort <> '');
ALTER TABLE repo_views ADD COLUMN other_show_drafts INTEGER NOT NULL DEFAULT 1 CHECK (other_show_drafts IN (0, 1));
UPDATE repo_views SET other_filter = filter, other_sort = 'quick_wins', other_show_drafts = 0 WHERE mode = 'my_prs';

-- +goose Down

ALTER TABLE repo_views DROP COLUMN other_show_drafts;
ALTER TABLE repo_views DROP COLUMN other_sort;
ALTER TABLE repo_views DROP COLUMN other_filter;
ALTER TABLE dashboards DROP COLUMN other_show_drafts;
ALTER TABLE dashboards DROP COLUMN other_sort;
ALTER TABLE dashboards DROP COLUMN other_filter;
