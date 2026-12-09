import { useQuery } from "@tanstack/react-query";
import { createFileRoute, Link } from "@tanstack/react-router";
import { LayoutDashboard, Plus, TriangleAlert } from "lucide-react";
import { modeInfo } from "@/components/shell/dashboard-mode";
import { Button } from "@/components/ui/button";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { dashboardsQuery, errorMessage, nativeContextMenu } from "@/lib/api";
import { setNewDashboardOpen } from "@/stores/shell";

export const Route = createFileRoute("/")({
  component: StartPage,
});

/**
 * The start screen: one card per dashboard, or the first-run guide to create
 * one. The cards' headline numbers (remaining lines, pull requests needing
 * you) arrive with the dashboard data.
 */
function StartPage() {
  const dashboards = useQuery(dashboardsQuery);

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
          <Button className="h-10" onClick={() => setNewDashboardOpen(true)}>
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
        <Button variant="outline" className="h-10 w-full sm:w-auto" onClick={() => setNewDashboardOpen(true)}>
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
                </Card>
              </Link>
            </li>
          );
        })}
      </ul>
    </div>
  );
}
