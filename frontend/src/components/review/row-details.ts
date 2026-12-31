import type { ReactElement } from "react";

/**
 * Makes an element of a row open a popover, sheet or hover card. It returns
 * the element unchanged when there is nothing to open.
 */
export type Opener = (trigger: ReactElement) => ReactElement;

/** What the parts of one pull request's row open. */
export interface RowDetails {
  /** The changed files. */
  files: Opener;
  /** The files changed since your last review. */
  filesSinceReview: Opener;
  /** The reviewers and the approval rules. */
  approvals: Opener;
  /** The runs and jobs behind the check status. */
  checks: Opener;
  /** The review threads. */
  discussions: Opener;
  /** The recent activity, labels and milestone. */
  activity: Opener;
  /** Hover cards on the author, the repo and the two branches. */
  author: Opener;
  repo: Opener;
  headBranch: Opener;
  baseBranch: Opener;
}
