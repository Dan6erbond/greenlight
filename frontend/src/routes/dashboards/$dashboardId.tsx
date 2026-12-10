import { useQuery, useQueryClient } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { FolderGit2, Pencil, RefreshCw, Settings2, TriangleAlert } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { modeInfo } from "@/components/shell/dashboard-mode";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import {
  appSettingsQuery,
  type DashboardData,
  type DashboardItem,
  type DashboardPR,
  dashboardQuery,
  dashboardSyncQuery,
  dashboardViewedQuery,
  dashboardViewQuery,
  domain,
  errorMessage,
  nativeContextMenu,
  openInBrowser,
  refreshDashboard,
  repoParamOf,
  type RepoStatus,
} from "@/lib/api";
import { dashboardSearchSchema } from "@/lib/search";
import { openEditDashboard } from "@/stores/shell";
import { syncStatusStore } from "@/stores/sync-status";

export const Route = createFileRoute("/dashboards/$dashboardId")({
  validateSearch: dashboardSearchSchema,
  component: DashboardPage,
});

/** The shipped background refresh interval, until the app settings load. */
const defaultRefreshMinutes = 5;

/**
 * A dashboard: its pinned repos with their pull requests, read from the cache
 * at once and synced with the forges behind it. This is the plain list the
 * dashboard views (header totals, stack cards, pull request rows) replace.
 */
function DashboardPage() {
  const { dashboardId } = Route.useParams();
  const search = Route.useSearch();
  const id = Number(dashboardId);
  const valid = Number.isInteger(id);
  const dashboard = useQuery({ ...dashboardQuery(id), enabled: valid });
  const app = useQuery(appSettingsQuery);
  // A random offset per dashboard keeps pinned repos from refreshing in lockstep.
  const [offsetMs] = useState(() => Math.floor(Math.random() * 30_000));
  const visible = useDocumentVisible();
  const view = useQuery({ ...dashboardViewQuery(id, search), enabled: valid });
  const hasRepos = (dashboard.data?.repos.length ?? 0) > 0;
  const sync = useQuery({
    ...dashboardSyncQuery(id, app.data?.refreshIntervalMinutes ?? defaultRefreshMinutes, offsetMs, visible),
    enabled: valid && hasRepos,
  });
  useQuery({
    ...dashboardViewedQuery(id),
    enabled: valid && hasRepos && dashboard.data?.mode === domain.DashboardMode.ModeReviewing,
  });

  if (!valid) return <p className="text-muted-foreground">This page does not exist.</p>;
  if (dashboard.isPending) {
    return (
      <div className="mx-auto flex max-w-5xl flex-col gap-4">
        <Skeleton className="h-8 w-48" />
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
  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 sm:gap-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="flex min-w-0 flex-col gap-1" style={nativeContextMenu("dashboard", d.id)}>
          <h1 className="truncate text-xl font-semibold tracking-tight sm:text-2xl">{d.name}</h1>
          <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
            <mode.icon className="size-4" aria-hidden />
            {mode.label}
          </p>
        </div>
        <div className="flex shrink-0 gap-2">
          <RefreshButton id={d.id} disabled={d.repos.length === 0} />
          <Button variant="outline" className="h-10" onClick={() => openEditDashboard(d.id)}>
            <Pencil aria-hidden />
            Edit
          </Button>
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
        <Skeleton className="h-40 rounded-xl" />
      ) : view.isError ? (
        <div role="alert" className="flex items-start gap-2 text-sm text-danger">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>The pull requests could not be read: {errorMessage(view.error)}</span>
        </div>
      ) : (
        <>
          <SyncLine id={d.id} data={view.data} syncError={sync.isError ? errorMessage(sync.error) : null} />
          <div className="flex flex-col gap-4">
            {view.data.repos.map((r) => (
              <RepoSection key={r.key} status={r} items={view.data.view.items.filter((it) => it.repo.key === r.key)} />
            ))}
          </div>
        </>
      )}
    </div>
  );
}

/** Syncs the dashboard now, revalidating what the forges marked fresh. */
function RefreshButton({ id, disabled }: { id: number; disabled: boolean }) {
  const client = useQueryClient();
  const syncing = useSelector(syncStatusStore, (s) => s.syncing[String(id)] ?? false);
  return (
    <Button
      variant="outline"
      className="h-10"
      disabled={disabled || syncing}
      onClick={() =>
        refreshDashboard(client, id).catch((e) =>
          toast.error("The dashboard could not be refreshed", { description: errorMessage(e) }),
        )
      }
    >
      <RefreshCw className={syncing ? "motion-safe:animate-spin" : undefined} aria-hidden />
      Refresh
    </Button>
  );
}

/** When the dashboard last synced, whether it is syncing, and why the last sync failed. */
function SyncLine({ id, data, syncError }: { id: number; data: DashboardData; syncError: string | null }) {
  const syncing = useSelector(syncStatusStore, (s) => s.syncing[String(id)] ?? false);
  const lastError = useSelector(syncStatusStore, (s) => s.lastError[String(id)]);
  const error = syncError ?? lastError;
  return (
    <div className="flex flex-col gap-1 text-sm" aria-live="polite">
      <p className="text-muted-foreground">
        {syncing
          ? "Syncing with the forges…"
          : data.syncedAt
            ? `Synced ${formatAgo(data.syncedAt)}.`
            : "Not synced yet; showing what the cache holds."}
      </p>
      {error && !syncing ? <p className="text-danger">{error}</p> : null}
    </div>
  );
}

function RepoSection({ status, items }: { status: RepoStatus; items: DashboardItem[] }) {
  const r = status.repo;
  return (
    <section className="flex flex-col rounded-xl border" aria-label={r.fullPath}>
      <header className="flex min-h-12 items-center gap-2 border-b px-4 py-2">
        <div className="flex min-w-0 flex-1 flex-col">
          <h2 className="truncate text-sm font-medium">{r.fullPath}</h2>
          <span className="truncate text-xs text-muted-foreground">
            {r.host}, through {r.account}
            {status.syncedAt ? `, synced ${formatAgo(status.syncedAt)}` : ", never synced"}
          </span>
        </div>
        <Button asChild variant="ghost" size="icon" className="size-10 shrink-0" aria-label={`Settings of ${r.fullPath}`}>
          <Link
            to="/repos/$repoKey/settings"
            params={{ repoKey: repoParamOf({ providerKind: r.provider, serverHost: r.host, repoFullPath: r.fullPath }) }}
          >
            <Settings2 aria-hidden />
          </Link>
        </Button>
      </header>
      {status.problem ? (
        <p role="alert" className="flex items-start gap-2 border-b px-4 py-2 text-sm text-danger">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>
            {status.problem.message}
            {items.length > 0 ? " The pull requests below are from the cache." : ""}
          </span>
        </p>
      ) : null}
      {items.length === 0 ? (
        <p className="px-4 py-3 text-sm text-muted-foreground">No open pull requests match this dashboard.</p>
      ) : (
        <ul className="flex flex-col divide-y">
          {items.map((it) => (
            <li key={it.key} className="flex flex-col py-1">
              {it.stack ? (
                <span className="px-4 pt-1 text-xs text-muted-foreground">
                  {it.stack.native ? `Stack #${it.stack.number}` : "Stack"} onto {it.stack.baseBranch}
                </span>
              ) : null}
              <ul className={it.stack ? "flex flex-col border-l-2 border-border ml-4" : "flex flex-col"}>
                {it.prs.map((p) => (
                  <PRLine key={p.number} pr={p} />
                ))}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

const checkLabels: Partial<Record<domain.CheckState, string>> = {
  [domain.CheckState.ChecksPassing]: "Checks pass",
  [domain.CheckState.ChecksFailing]: "Checks fail",
  [domain.CheckState.ChecksPending]: "Checks running",
};

function PRLine({ pr }: { pr: DashboardPR }) {
  return (
    <li className={pr.dimmed ? "opacity-60" : undefined}>
      <div className="flex min-h-10 flex-wrap items-center gap-x-2 gap-y-1 px-4 py-1.5">
        <button
          type="button"
          className="min-w-0 flex-1 truncate text-left text-sm hover:underline focus-visible:underline focus-visible:outline-none"
          onClick={() => void openInBrowser(pr.url)}
          title="Open in the browser"
        >
          <span className="text-muted-foreground">#{pr.number}</span> {pr.title}
        </button>
        <span className="text-xs text-muted-foreground">{pr.author}</span>
        {pr.draft ? <Badge variant="outline">Draft</Badge> : null}
        {pr.dimmed ? <Badge variant="outline">Outside the filter</Badge> : null}
        {checkLabels[pr.checkStatus.state] ? (
          <Badge variant={pr.checkStatus.state === domain.CheckState.ChecksFailing ? "destructive" : "secondary"}>
            {checkLabels[pr.checkStatus.state]}
          </Badge>
        ) : null}
        <PRState pr={pr} />
      </div>
    </li>
  );
}

/** The mode's one figure: lines left to review, or where your own pull request stands. */
function PRState({ pr }: { pr: DashboardPR }) {
  if (pr.review) {
    const t = pr.review.totals;
    return (
      <span className="text-xs text-muted-foreground">
        {t.remainingLines === 0 ? "Nothing left to review" : `${t.remainingLines} of ${t.lines} lines left`}
      </span>
    );
  }
  if (pr.mine) {
    const m = pr.mine;
    const label = m.readyToMerge
      ? "Ready to merge"
      : m.needsMyAction
        ? "Needs you"
        : m.waitingOnReviewers
          ? "Waiting on reviewers"
          : m.blockedByBelow
            ? "Waiting for the pull request below"
            : null;
    return label ? <Badge variant={m.needsMyAction ? "default" : "secondary"}>{label}</Badge> : null;
  }
  return null;
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });

/** "5 minutes ago", "yesterday" and so on, for an ISO timestamp. */
function formatAgo(iso: string): string {
  const seconds = (new Date(iso).getTime() - Date.now()) / 1000;
  const abs = Math.abs(seconds);
  if (abs < 60) return relative.format(Math.round(seconds), "second");
  if (abs < 3600) return relative.format(Math.round(seconds / 60), "minute");
  if (abs < 86_400) return relative.format(Math.round(seconds / 3600), "hour");
  return relative.format(Math.round(seconds / 86_400), "day");
}
