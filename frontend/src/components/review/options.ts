import { domain } from "@/lib/api";

const Sort = domain.Sort;
type Sort = domain.Sort;

/**
 * The filters of a "Reviewing" dashboard with their names, shared by the
 * dashboard page's filter and the sheet's default filter.
 */
export const reviewFilters = [
  {
    value: domain.Filter.FilterNeedsMyReview,
    label: "Needs my review",
    description: "Pull requests where your review is requested or that are assigned to you.",
  },
  {
    value: domain.Filter.FilterNotMine,
    label: "Not mine",
    description: "Every open pull request not authored by you.",
  },
  {
    value: domain.Filter.FilterAllOpen,
    label: "All open",
    description: "Every open pull request, your own included.",
  },
] as const;

export function filterInfo(filter: string) {
  return reviewFilters.find((f) => f.value === filter) ?? reviewFilters[0];
}

/** The sorts of each mode, the default first. */
export const sortsByMode: Record<string, readonly { value: Sort; label: string }[]> = {
  [domain.DashboardMode.ModeReviewing]: [
    { value: Sort.SortQuickWins, label: "Quick wins" },
    { value: Sort.SortWaitingLongest, label: "Waiting longest" },
    { value: Sort.SortNewest, label: "Newest" },
  ],
  [domain.DashboardMode.ModeMyPRs]: [
    { value: Sort.SortNeedsMyAction, label: "Needs my action" },
    { value: Sort.SortRecentlyUpdated, label: "Recently updated" },
    { value: Sort.SortNewest, label: "Newest" },
    { value: Sort.SortClosestToMerge, label: "Closest to merge" },
  ],
};

/**
 * The sort a dashboard of a mode opens with: `stored` when it is one of the
 * mode's sorts, otherwise the mode's default (the first), as Go's
 * core.effectiveSort decides.
 */
export function defaultSortOf(mode: string, stored?: string): Sort {
  const sorts = sortsByMode[mode] ?? [];
  return sorts.find((s) => s.value === stored)?.value ?? sorts[0]?.value ?? Sort.SortQuickWins;
}

/**
 * Whether a new dashboard of a mode shows drafts, as Go's
 * store.DefaultShowDraftsFor decides: on for "My PRs", where drafts are your
 * own work in progress, off for "Reviewing".
 */
export function defaultShowDrafts(mode: string): boolean {
  return mode === domain.DashboardMode.ModeMyPRs;
}
