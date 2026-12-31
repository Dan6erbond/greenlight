import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate as useAppNavigate } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { ChevronDown, Copy, FolderGit2, Pencil, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { rowDetails } from "@/components/details/row-details";
import { ItemList } from "@/components/review/item-card";
import { defaultSortOf, filterInfo } from "@/components/review/options";
import { RefreshButton, RepoProblems, rateLimitsFor, SyncLine } from "@/components/review/sync-status";
import { TotalsHeader } from "@/components/review/totals-header";
import { EmptyItems, ViewControls } from "@/components/review/view-controls";
import { modeInfo } from "@/components/shell/dashboard-mode";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { useMarkViewed } from "@/hooks/use-mark-viewed";
import {
  appSettingsQuery,
  type Dashboard,
  type DashboardData,
  dashboardPage,
  dashboardQuery,
  dashboardSyncQuery,
  dashboardViewedQuery,
  dashboardViewQuery,
  domain,
  errorMessage,
  nativeContextMenu,
  refreshDashboard,
  repoParamOf,
  saveDashboardViewMutation,
  type store,
  type ViewOptions,
} from "@/lib/api";
import { openDuplicateDashboard, openEditDashboard } from "@/stores/shell";
import { refreshRateLimits, syncStatusStore } from "@/stores/sync-status";
import { SplitMenuItem } from "./split-menu-item";
import { dashboardParams, useViewParams } from "./view-params";
import { WindowMenuItem } from "./window-menu-item";

/** The shipped background refresh interval, until the app settings load. */
const defaultRefreshMinutes = 5;

/**
 * A dashboard: the totals of its mode, then its items (single pull requests
 * and stacks), read from the cache at once and synced with the forges behind
 * it. This page owns the data (queries, sync status, the URL's search
 * parameters) and hands plain view-model values to the presentational
 * components in components/review, which a repo page can reuse. The filter,
 * sort and drafts toggle live in the URL through nuqs and are saved as the
 * dashboard's defaults on each change, which the dashboard sheet edits too.
 */
export function DashboardPage({ id }: { id: number }) {
  const [search] = useViewParams(dashboardParams);
  const dashboard = useQuery(dashboardQuery(id));
  const app = useQuery(appSettingsQuery);
  // A random offset per dashboard keeps pinned repos from refreshing in lockstep.
  const [offsetMs] = useState(() => Math.floor(Math.random() * 30_000));
  const visible = useDocumentVisible();
  const options: ViewOptions = {
    filter: search.filter ?? undefined,
    sort: search.sort ?? undefined,
    drafts: search.drafts ?? undefined,
  };
  // The previous view of this dashboard stays while another filter or sort
  // loads, and while a saved choice moves from the URL to the stored default;
  // another dashboard's view never stands in.
  const view = useQuery({
    ...dashboardViewQuery(id, options),
    placeholderData: (previous, query) => (query?.queryKey[1] === id ? previous : undefined),
  });
  const hasRepos = (dashboard.data?.repos.length ?? 0) > 0;
  const sync = useQuery({
    ...dashboardSyncQuery(id, app.data?.refreshIntervalMinutes ?? defaultRefreshMinutes, offsetMs, visible, view.data?.syncedAt),
    enabled: hasRepos && !view.isPending,
  });
  useQuery({
    ...dashboardViewedQuery(id),
    enabled: hasRepos && dashboard.data?.mode === domain.DashboardMode.ModeReviewing,
  });
  // Go only reports a sync's start as it happens, so a window that joins a running one knows it from its query.
  const syncing = useSelector(syncStatusStore, (s) => s.syncing[String(id)] ?? false) || sync.isFetching;
  const lastError = useSelector(syncStatusStore, (s) => s.lastError[String(id)]);
  const allRateLimits = useSelector(syncStatusStore, (s) => s.rateLimit);

  if (dashboard.isPending) {
    return (
      <div className="mx-auto flex max-w-5xl flex-col gap-4">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-28 rounded-xl" />
        <Skeleton className="h-40 rounded-xl" />
      </div>
    );
  }
  if (dashboard.isError) {
    return (
      <div role="alert" className="flex items-start gap-2 text-sm text-danger">
        <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
        <span>The dashboard could not be loaded: {errorMessage(dashboard.error)}</span>
      </div>
    );
  }

  const d = dashboard.data;
  const mode = modeInfo(d.mode);
  const refresh = () =>
    void refreshDashboard(d.id).catch((e) =>
      toast.error("The dashboard could not be refreshed", { description: errorMessage(e) }),
    );
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 @lg:gap-5">
      <div className="flex flex-col gap-3 @lg:flex-row @lg:items-start @lg:justify-between">
        <div className="flex min-w-0 flex-col gap-1" style={nativeContextMenu("dashboard", d.id)}>
          <h1 className="truncate text-xl font-semibold tracking-tight @lg:text-2xl">{d.name}</h1>
          <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
            <mode.icon className="size-4" aria-hidden />
            {mode.label}
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          <RefreshButton syncing={syncing} disabled={d.repos.length === 0} onRefresh={refresh} />
          <DashboardActions id={d.id} />
        </div>
      </div>
      {d.repos.length === 0 ? (
        <Empty className="border">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <FolderGit2 aria-hidden />
            </EmptyMedia>
            <EmptyTitle>No repos pinned</EmptyTitle>
            <EmptyDescription>{mode.description} Pin repos to this dashboard to see them here.</EmptyDescription>
          </EmptyHeader>
          <EmptyContent>
            <Button className="h-10" onClick={() => openEditDashboard(d.id)}>
              Pin repos
            </Button>
          </EmptyContent>
        </Empty>
      ) : view.isPending ? (
        <>
          <Skeleton className="h-28 rounded-xl" />
          <Skeleton className="h-40 rounded-xl" />
        </>
      ) : view.isError ? (
        <div role="alert" className="flex items-start gap-2 text-sm text-danger">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>The pull requests could not be read: {errorMessage(view.error)}</span>
        </div>
      ) : (
        <>
          <SyncLine
            syncing={syncing}
            syncedAt={view.data.syncedAt}
            error={sync.isError ? errorMessage(sync.error) : lastError}
            rateLimits={rateLimitsFor(Object.values(allRateLimits), view.data.repos)}
            onRateLimitsOpen={() => void refreshRateLimits()}
          />
          <DashboardBody dashboard={d} data={view.data} syncing={syncing} />
        </>
      )}
    </div>
  );
}

/**
 * The dashboard's problems, totals, view controls and items. A choice in the
 * controls is shown at once through the URL and saved as the dashboard's
 * default, so the dashboard reopens with it and the sheet shows it. A choice
 * equal to the default it replaces does not enter the URL, and once the save
 * lands the URL drops it again, so the default view keeps sharing its cached
 * query with the start screen.
 */
function DashboardBody({ dashboard, data, syncing }: { dashboard: Dashboard; data: DashboardData; syncing: boolean }) {
  const appNavigate = useAppNavigate();
  const [, setSearch] = useViewParams(dashboardParams);
  const save = useMutation(saveDashboardViewMutation);
  const markViewed = useMarkViewed(dashboard.id);
  const v = data.view;
  // What the dashboard opens with, resolved as Go resolves empty values.
  const defaults = {
    filter: filterInfo(dashboard.defaultFilter).value,
    sort: defaultSortOf(dashboard.mode, dashboard.defaultSort),
    drafts: dashboard.showDrafts,
  };
  const choose = (param: "filter" | "sort" | "drafts", value: string | boolean, stored: Partial<store.DashboardView>) => {
    if (value === defaults[param]) {
      void setSearch({ [param]: null });
      return;
    }
    void setSearch({ [param]: value });
    save.mutate(
      { id: dashboard.id, view: stored },
      {
        // The choice is the stored default now; the URL no longer needs it.
        onSuccess: () => void setSearch({ [param]: null }),
        onError: (e) => toast.error("The choice could not be saved as the default", { description: errorMessage(e) }),
      },
    );
  };
  const controls = {
    mode: v.mode,
    filter: v.filter,
    sort: v.sort,
    showDrafts: v.showDrafts,
    onFilterChange: (f: domain.Filter) => choose("filter", f, { defaultFilter: f }),
    onSortChange: (s: domain.Sort) => choose("sort", s, { defaultSort: s }),
    onShowDraftsChange: (on: boolean) => choose("drafts", on, { showDrafts: on }),
  };
  const firstSync = !data.syncedAt && syncing && data.repos.every((r) => !r.syncedAt);
  return (
    <>
      <RepoProblems
        repos={data.repos}
        cachedRepoKeys={new Set(v.items.map((it) => it.repo.key))}
        invalidIgnoreGlobs={v.invalidIgnoreGlobs}
        onOpenRepoSettings={(r) =>
          void appNavigate({
            to: "/repos/$repoKey/settings",
            params: { repoKey: repoParamOf({ providerKind: r.provider, serverHost: r.host, repoFullPath: r.fullPath }) },
          })
        }
      />
      {firstSync && v.items.length === 0 ? (
        <Skeleton className="h-28 rounded-xl" />
      ) : (
        <TotalsHeader reviewing={v.reviewing} myPrs={v.myPrs} />
      )}
      <ViewControls {...controls} />
      {v.items.length > 0 ? (
        <ItemList items={v.items} mode={v.mode} showRepo={data.repos.length > 1} details={rowDetails(dashboard.id)} markViewed={markViewed} />
      ) : firstSync ? (
        // The very first sync: nothing is cached yet.
        <div className="flex flex-col gap-3" aria-label="Fetching pull requests">
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
        </div>
      ) : data.repos.every((r) => r.problem) ? null : (
        // When every repo failed, RepoProblems already says why and what to do.
        <EmptyItems {...controls} />
      )}
    </>
  );
}

/**
 * Edit, with a menu of the dashboard's other actions beside it. The menu is
 * an ordinary dropdown that later actions (such as archiving) can join.
 */
function DashboardActions({ id }: { id: number }) {
  return (
    <ButtonGroup>
      <Button variant="outline" className="h-10" onClick={() => openEditDashboard(id)}>
        <Pencil aria-hidden />
        Edit
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon" className="size-10" aria-label="More dashboard actions">
            <ChevronDown aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-52">
          <DropdownMenuItem onSelect={() => openDuplicateDashboard(id)}>
            <Copy aria-hidden />
            Duplicate…
          </DropdownMenuItem>
          <SplitMenuItem />
          <WindowMenuItem page={dashboardPage(id)} />
        </DropdownMenuContent>
      </DropdownMenu>
    </ButtonGroup>
  );
}
