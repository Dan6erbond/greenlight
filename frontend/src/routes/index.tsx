import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { LayoutDashboard, Plus, TriangleAlert } from "lucide-react";
import { modeInfo } from "@/components/shell/dashboard-mode";
import { Button } from "@/components/ui/button";
import { formatCount, formatMinutes, plural } from "@/components/review/format";
import { useCachedViews } from "@/components/dashboards/headlines";
import { reviewSegments } from "@/components/review/lines-progress";
import { ProgressRing, progressSegments } from "@/components/review/progress";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { type DashboardData, dashboardsQuery, errorMessage, nativeContextMenu } from "@/lib/api";
import { openNewDashboard } from "@/stores/shell";

export const Route = createFileRoute("/")({
  component: StartPage,
});

/**
 * The start screen: one card per dashboard with its headline numbers, or the
 * first-run guide to create one. The numbers come from each dashboard's
 * cached default view; the start screen never syncs.
 */
function StartPage() {
  const dashboards = useQuery(dashboardsQuery);
  const views = useCachedViews(dashboards.data ?? []);

  if (dashboards.isPending) {
    return (
      <div className="mx-auto grid max-w-5xl gap-4 sm:grid-cols-2 lg:grid-cols-3" aria-label="Loading dashboards">
        <Skeleton className="h-24 rounded-xl" />
        <Skeleton className="h-24 rounded-xl" />
      </div>
    );
  }
  if (dashboards.isError) {
    return (
      <div role="alert" className="flex items-start gap-2 text-sm text-danger">
        <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
        <span>The dashboards could not be loaded: {errorMessage(dashboards.error)}</span>
      </div>
    );
  }
  if (dashboards.data.length === 0) {
    return (
      <Empty className="h-full">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <LayoutDashboard aria-hidden />
          </EmptyMedia>
          <EmptyTitle>Create your first dashboard</EmptyTitle>
          <EmptyDescription>
            A dashboard gathers pull requests from the repos you pin: the ones you review, or your own on their
            way to merging.
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <Button className="h-10" onClick={() => openNewDashboard()}>
            <Plus aria-hidden />
            New dashboard
          </Button>
        </EmptyContent>
      </Empty>
    );
  }

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-4 sm:gap-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">Dashboards</h1>
        <Button variant="outline" className="h-10 w-full sm:w-auto" onClick={() => openNewDashboard()}>
          <Plus aria-hidden />
          New dashboard
        </Button>
      </div>
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {dashboards.data.map((d) => {
          const mode = modeInfo(d.mode);
          return (
            <li key={d.id} style={nativeContextMenu("dashboard", d.id)}>
              <Link
                to="/dashboards/$dashboardId"
                params={{ dashboardId: String(d.id) }}
                className="block rounded-xl focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
              >
                <Card className="h-full transition-colors hover:bg-accent/50">
                  <CardHeader>
                    <CardTitle className="flex min-w-0 items-center gap-2">
                      <mode.icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                      <span className="truncate">{d.name}</span>
                    </CardTitle>
                    <CardDescription>
                      {mode.label}, {d.repos.length === 1 ? "1 repo" : `${d.repos.length} repos`}
                    </CardDescription>
                  </CardHeader>
                  {d.repos.length > 0 ? (
                    <CardContent>
                      <Headline data={views.get(d.id)} />
                    </CardContent>
                  ) : null}
                </Card>
              </Link>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/**
 * A dashboard card's headline from its cached view: remaining lines, files
 * and time for "Reviewing", how many pull requests need you and wait on
 * reviewers for "My PRs".
 */
function Headline({ data }: { data: DashboardData | undefined }) {
  if (!data) return <Skeleton className="h-11" />;
  if (!data.syncedAt && data.view.items.length === 0) {
    return <p className="text-sm text-muted-foreground">Not synced yet. Open the dashboard to fetch its pull requests.</p>;
  }
  const r = data.view.reviewing;
  if (r) {
    return (
      <div className="flex items-center gap-3">
        <ProgressRing segments={reviewSegments(r.totals, "lines", "Lines reviewed")} label="Lines reviewed" />
        <p className="text-sm">
          {r.prCount === 0 ? (
            "Nothing to review."
          ) : (
            <>
              <span className="font-medium">{formatCount(r.remainingLines)} lines</span> in{" "}
              {plural(r.remainingFiles, "file")} left, about {formatMinutes(r.estimateMinutes)}
            </>
          )}
        </p>
      </div>
    );
  }
  const m = data.view.myPrs;
  if (m) {
    return (
      <div className="flex items-center gap-3">
        <ProgressRing segments={progressSegments(m.readiness, "Merge readiness")} label="Merge readiness" />
        <p className="text-sm">
          {m.prCount === 0 ? (
            "No open pull requests of yours."
          ) : (
            <>
              <span className={m.needYouCount > 0 ? "font-medium text-danger" : "font-medium"}>
                {formatCount(m.needYouCount)} {m.needYouCount === 1 ? "needs" : "need"} you
              </span>
              , {formatCount(m.waitingOnReviewersCount)} waiting on reviewers
            </>
          )}
        </p>
      </div>
    );
  }
  return null;
}
