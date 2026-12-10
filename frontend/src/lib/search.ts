import { z } from "zod";
import { domain, enumValues, Sort } from "@/lib/api";

/**
 * Search parameters of the dashboard view. Both are optional: without them
 * the view uses the dashboard's stored default filter and the mode's default
 * sort. Unknown values are dropped instead of failing the route, so an old
 * link still opens.
 *
 * Filters ("Reviewing" mode): needs_my_review, not_mine, all_open.
 * Sorts: quick_wins and waiting_longest ("Reviewing"), needs_my_action ("My PRs").
 * Drafts: true or false overrides the dashboard's drafts setting.
 */
export const dashboardSearchSchema = z.object({
  filter: z.enum(enumValues(domain.Filter)).optional().catch(undefined),
  sort: z.enum(Sort).optional().catch(undefined),
  drafts: z.boolean().optional().catch(undefined),
});

export type DashboardSearch = z.infer<typeof dashboardSearchSchema>;
