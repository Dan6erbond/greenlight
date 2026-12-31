import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link, useNavigate as useAppNavigate } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { FolderGit2, Settings2, TriangleAlert } from "lucide-react";
import { parseAsBoolean, parseAsStringLiteral, useQueryStates } from "nuqs";
import { useState } from "react";
import { toast } from "sonner";
import { rowDetails } from "@/components/details/row-details";
import { ItemList } from "@/components/review/item-card";
import { defaultSortOf } from "@/components/review/options";
import { RefreshButton, RepoProblems, rateLimitsFor, SyncLine } from "@/components/review/sync-status";
import { TotalsHeader } from "@/components/review/totals-header";
import { EmptyItems, ViewControls } from "@/components/review/view-controls";
import { dashboardModes } from "@/components/shell/dashboard-mode";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { useMarkViewed } from "@/hooks/use-mark-viewed";
import {
  appSettingsQuery,
  domain,
  enumValues,
  errorMessage,
  parseRepoKey,
  type RepoKey,
  type RepoPageChoices,
  type RepoPageData,
  repoKeyOf,
  repoPageChoicesQuery,
  repoPageSyncQuery,
  repoPageViewedQuery,
  repoPageViewQuery,
  repoParamOf,
  type RepoViewOptions,
  refreshRepoPage,
  saveRepoPageChoicesMutation,
  type SidebarRepo,
  sidebarReposQuery,
} from "@/lib/api";
import { setAddRepoOpen } from "@/stores/shell";
import { refreshRateLimits, repoSyncKey, syncStatusStore } from "@/stores/sync-status";

export const Route = createFileRoute("/repos/$repoKey/")({
  component: RepoPage,
});

/**
 * The page's search parameters, read and written through nuqs, as on a
 * dashboard page, plus the mode. Each overrides the repo page's stored
 * choice; unknown values read as absent, so an old link still opens.
 */
const viewParams = {
  mode: parseAsStringLiteral(enumValues(domain.DashboardMode)),
  filter: parseAsStringLiteral(enumValues(domain.Filter)),
  sort: parseAsStringLiteral(enumValues(domain.Sort)),
  drafts: parseAsBoolean,
};

function useViewParams() {
  return useQueryStates(viewParams, { history: "replace" });
}

/** The shipped background refresh interval, until the app settings load. */
const defaultRefreshMinutes = 5;

/**
 * A repo page: one repo's pull requests and stacks, in "Reviewing" or "My
 * PRs" mode, built through the same core as a dashboard and shown with the
 * dashboard components. The repo must be in the sidebar (pinned by a
 * dashboard or added directly), which gives the account that reads it. The
 * mode, filter, sort and drafts toggle live in the URL through nuqs and are
 * saved as the page's stored choices on each change, so the repo reopens
 * the way it was left. The repo key looks like
 * "github:github.com/owner/name"; the router encodes and decodes it.
 */
function RepoPage() {
  const { repoKey } = Route.useParams();
  const key = parseRepoKey(repoKey);
  const sidebar = useQuery(sidebarReposQuery);
  const entry = key ? sidebar.data?.find((r) => repoKeyOf(r.repo) === repoKeyOf(key)) : undefined;

  if (!key) return <p className="text-muted-foreground">This page does not exist.</p>;
  if (sidebar.isPending) return <PageSkeleton />;
  if (sidebar.isError) {
    return (
      <div role="alert" className="flex items-start gap-2 text-sm text-danger">
        <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
        <span>The repositories could not be loaded: {errorMessage(sidebar.error)}</span>
      </div>
    );
  }
  if (!entry) {
    return (
      <Empty className="border">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <FolderGit2 aria-hidden />
          </EmptyMedia>
          <EmptyTitle>{key.repoFullPath} is not in the sidebar</EmptyTitle>
          <EmptyDescription>
            A repo page shows a repo that a dashboard pins or that was added under Repositories. Add it to choose the
            account that reads it.
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <Button className="h-10" onClick={() => setAddRepoOpen(true)}>
            Add repository
          </Button>
        </EmptyContent>
      </Empty>
    );
  }
  return <RepoPageContent key={repoKeyOf(key)} repo={key} entry={entry} />;
}

function PageSkeleton() {
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4">
      <Skeleton className="h-8 w-48" />
      <Skeleton className="h-28 rounded-xl" />
      <Skeleton className="h-40 rounded-xl" />
    </div>
  );
}

function RepoPageContent({ repo, entry }: { repo: RepoKey; entry: SidebarRepo }) {
  const [search] = useViewParams();
  const choices = useQuery(repoPageChoicesQuery(repo));
  const app = useQuery(appSettingsQuery);
  // A random offset per page keeps repos from refreshing in lockstep.
  const [offsetMs] = useState(() => Math.floor(Math.random() * 30_000));
  const visible = useDocumentVisible();
  const options: RepoViewOptions = {
    mode: search.mode ?? undefined,
    filter: search.filter ?? undefined,
    sort: search.sort ?? undefined,
    drafts: search.drafts ?? undefined,
  };
  const repoKey = repoKeyOf(repo);
  // The previous view of this repo stays while another mode, filter or sort
  // loads; another repo's view never stands in.
  const view = useQuery({
    ...repoPageViewQuery(repo, options),
    placeholderData: (previous, query) => (query?.queryKey[1] === repoKey ? previous : undefined),
  });
  const sync = useQuery(
    repoPageSyncQuery(repo, app.data?.refreshIntervalMinutes ?? defaultRefreshMinutes, offsetMs, visible),
  );
  // "Viewed" states are refreshed for the stored mode, which Go reads.
  useQuery({ ...repoPageViewedQuery(repo), enabled: choices.data?.mode === domain.DashboardMode.ModeReviewing });
  const client = useQueryClient();
  const syncing = useSelector(syncStatusStore, (s) => s.syncing[repoSyncKey(repoKey)] ?? false);
  const lastError = useSelector(syncStatusStore, (s) => s.lastError[repoSyncKey(repoKey)]);
  const allRateLimits = useSelector(syncStatusStore, (s) => s.rateLimit);

  const refresh = () =>
    void refreshRepoPage(client, repo).catch((e) =>
      toast.error("The repo could not be refreshed", { description: errorMessage(e) }),
    );
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 sm:gap-5">
      <RepoHeader entry={entry} syncing={syncing} onRefresh={refresh} />
      {choices.isPending || view.isPending ? (
        <>
          <Skeleton className="h-10 w-64" />
          <Skeleton className="h-28 rounded-xl" />
          <Skeleton className="h-40 rounded-xl" />
        </>
      ) : choices.isError || view.isError ? (
        <div role="alert" className="flex items-start gap-2 text-sm text-danger">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>The pull requests could not be read: {errorMessage(choices.error ?? view.error)}</span>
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
          <RepoBody repo={repo} stored={choices.data} data={view.data} syncing={syncing} />
        </>
      )}
    </div>
  );
}

/**
 * The repo's path and server, which dashboards pin it, and the page's
 * refresh and settings buttons.
 */
function RepoHeader({ entry, syncing, onRefresh }: { entry: SidebarRepo; syncing: boolean; onRefresh: () => void }) {
  const r = entry.repo;
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div className="flex min-w-0 flex-col gap-1">
        <h1 className="truncate text-xl font-semibold tracking-tight sm:text-2xl">{r.repoFullPath}</h1>
        <p className="text-sm text-muted-foreground">
          On {r.serverHost}, read as {r.accountLogin}.{" "}
          {entry.dashboards.length > 0 ? (
            <>
              Pinned in{" "}
              {entry.dashboards.map((d, i) => (
                <span key={d.id}>
                  {i > 0 ? (i === entry.dashboards.length - 1 ? " and " : ", ") : null}
                  <Link
                    to="/dashboards/$dashboardId"
                    params={{ dashboardId: String(d.id) }}
                    className="text-foreground underline-offset-4 hover:underline"
                  >
                    {d.name}
                  </Link>
                </span>
              ))}
              , so it stays in the sidebar while pinned.
            </>
          ) : (
            "Added to the sidebar directly."
          )}
        </p>
      </div>
      <div className="flex shrink-0 gap-2">
        <RefreshButton syncing={syncing} onRefresh={onRefresh} />
        <Button variant="outline" className="h-10" asChild>
          <Link to="/repos/$repoKey/settings" params={{ repoKey: repoParamOf(r) }}>
            <Settings2 aria-hidden />
            Settings
          </Link>
        </Button>
      </div>
    </div>
  );
}

/**
 * The repo's problems, the mode switch, totals, view controls and items. A
 * choice is shown at once through the URL and saved as the page's stored
 * choice; once the save lands the URL drops it again, as on a dashboard
 * page. A new mode also drops the other overrides, because Go keeps a
 * filter, sort and drafts choice per mode.
 */
function RepoBody({
  repo,
  stored,
  data,
  syncing,
}: {
  repo: RepoKey;
  stored: RepoPageChoices;
  data: RepoPageData;
  syncing: boolean;
}) {
  const appNavigate = useAppNavigate();
  const [, setSearch] = useViewParams();
  const save = useMutation(saveRepoPageChoicesMutation);
  const markViewed = useMarkViewed(0);
  const v = data.view;
  const defaults = {
    mode: stored.mode,
    filter: stored.filter,
    sort: defaultSortOf(stored.mode, stored.sort),
    drafts: stored.showDrafts,
  };
  const choose = (param: "mode" | "filter" | "sort" | "drafts", value: string | boolean, saved: RepoViewOptions) => {
    const reset = param === "mode" ? { filter: null, sort: null, drafts: null } : {};
    if (value === defaults[param]) {
      void setSearch({ [param]: null, ...reset });
      return;
    }
    void setSearch({ [param]: value, ...reset });
    save.mutate(
      { key: repo, choices: saved },
      {
        onSuccess: () => void setSearch({ [param]: null }),
        onError: (e) => toast.error("The choice could not be saved", { description: errorMessage(e) }),
      },
    );
  };
  const controls = {
    mode: v.mode,
    filter: v.filter,
    sort: v.sort,
    showDrafts: v.showDrafts,
    onFilterChange: (f: domain.Filter) => choose("filter", f, { filter: f }),
    onSortChange: (s: domain.Sort) => choose("sort", s, { sort: s }),
    onShowDraftsChange: (on: boolean) => choose("drafts", on, { drafts: on }),
  };
  const firstSync = !data.syncedAt && syncing;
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
      <ToggleGroup
        type="single"
        variant="outline"
        spacing={1}
        value={v.mode}
        onValueChange={(m) => {
          if (m) choose("mode", m, { mode: m as domain.DashboardMode });
        }}
        aria-label="Mode"
        className="self-start"
      >
        {dashboardModes.map((m) => (
          <ToggleGroupItem key={m.value} value={m.value} className="h-10 px-3" title={m.description}>
            <m.icon aria-hidden />
            {m.label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <TotalsHeader reviewing={v.reviewing} myPrs={v.myPrs} />
      <ViewControls {...controls} />
      {v.items.length > 0 ? (
        <ItemList items={v.items} mode={v.mode} showRepo={false} details={rowDetails(0)} markViewed={markViewed} />
      ) : firstSync ? (
        <div className="flex flex-col gap-3" aria-label="Fetching pull requests">
          <Skeleton className="h-24 rounded-xl" />
          <Skeleton className="h-24 rounded-xl" />
        </div>
      ) : data.repos.every((r) => r.problem) ? null : (
        <EmptyItems {...controls} scope="this repo" />
      )}
    </>
  );
}
