import { useQueries } from "@tanstack/react-query";
import { useEffect } from "react";
import { type Dashboard, type DashboardData, dashboardViewQuery, domain, setBadgeCount } from "@/lib/api";

/**
 * The default views of the given dashboards, read from the cache only (no
 * sync), by dashboard id. They share their query with each dashboard page's
 * default view, so a sync on the page updates them too.
 */
export function useCachedViews(dashboards: Dashboard[]): Map<number, DashboardData> {
  return useQueries({
    queries: dashboards.map((d) => dashboardViewQuery(d.id, {})),
    combine: (results) => {
      const out = new Map<number, DashboardData>();
      for (const r of results) if (r.data) out.set(r.data.dashboardId, r.data);
      return out;
    },
  });
}

/**
 * Keeps the taskbar (or dock) badge at the number of your pull requests that
 * need you, across every "My PRs" dashboard, counting a pull request pinned
 * on two dashboards once.
 */
export function useNeedsYouBadge(dashboards: Dashboard[]): void {
  const mine = dashboards.filter((d) => d.mode === domain.DashboardMode.ModeMyPRs);
  const views = useCachedViews(mine);
  const ids = new Set<string>();
  for (const data of views.values()) {
    for (const item of data.view.items) {
      for (const pr of item.prs) {
        if (!pr.dimmed && pr.mine?.needsMyAction) ids.add(`${item.repo.key}#${pr.number}`);
      }
    }
  }
  const count = ids.size;
  useEffect(() => {
    // Outside the app (a plain browser) there is no badge to set.
    setBadgeCount(count).catch(() => {});
  }, [count]);
}
