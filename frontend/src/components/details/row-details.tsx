import type { RowDetails } from "@/components/review/row-details";
import { type DashboardItem, type DashboardPR, parseRepoKey } from "@/lib/api";
import { FilesSheet, FilesSinceReviewSheet } from "./files-sheet";

/**
 * What the rows of a dashboard (dashboardId) or a repo page (0) open. Each
 * popover and sheet holds its own open state, so several pages can show the
 * same pull request at once.
 */
export function rowDetails(dashboardId: number) {
  return (item: DashboardItem, pr: DashboardPR): RowDetails => {
    const repo = parseRepoKey(item.repo.key);
    if (!repo) throw new Error(`${item.repo.key} is not a repo key`);
    const target = { dashboardId, repo, number: pr.number };
    return {
      files: (trigger) => <FilesSheet target={target} pr={pr} trigger={trigger} />,
      filesSinceReview: (trigger) => <FilesSinceReviewSheet target={target} pr={pr} trigger={trigger} />,
    };
  };
}
