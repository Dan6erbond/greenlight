import type { RowDetails } from "@/components/review/row-details";
import { type DashboardItem, type DashboardPR, parseRepoKey } from "@/lib/api";
import { ActivityPopover } from "./activity-popover";
import { ApprovalsPopover } from "./approvals-popover";
import { ChecksPopover } from "./checks-popover";
import { DiscussionsSheet } from "./discussions-sheet";
import { FilesSheet, FilesSinceReviewSheet } from "./files-sheet";
import { AuthorHoverCard, BranchHoverCard, RepoHoverCard } from "./hover-cards";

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
    const approval = (pr.review ?? pr.mine)?.approval;
    return {
      files: (trigger) => <FilesSheet target={target} pr={pr} trigger={trigger} />,
      filesSinceReview: (trigger) => <FilesSinceReviewSheet target={target} pr={pr} trigger={trigger} />,
      approvals: (trigger) => (approval ? <ApprovalsPopover target={target} pr={pr} approval={approval} trigger={trigger} /> : trigger),
      checks: (trigger) => <ChecksPopover target={target} trigger={trigger} />,
      discussions: (trigger) => <DiscussionsSheet target={target} pr={pr} trigger={trigger} />,
      activity: (trigger) => <ActivityPopover target={target} trigger={trigger} />,
      author: (trigger) => <AuthorHoverCard target={target} pr={pr} trigger={trigger} />,
      repo: (trigger) => <RepoHoverCard target={target} trigger={trigger} />,
      headBranch: (trigger) => <BranchHoverCard target={target} pr={pr} side="head" trigger={trigger} />,
      baseBranch: (trigger) => <BranchHoverCard target={target} pr={pr} side="base" trigger={trigger} />,
    };
  };
}
