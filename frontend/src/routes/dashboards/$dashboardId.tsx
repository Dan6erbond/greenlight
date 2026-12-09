import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { FolderGit2, TriangleAlert } from "lucide-react";
import { modeInfo } from "@/components/shell/dashboard-mode";
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { dashboardQuery, errorMessage, nativeContextMenu } from "@/lib/api";
import { dashboardSearchSchema } from "@/lib/search";

export const Route = createFileRoute("/dashboards/$dashboardId")({
  validateSearch: dashboardSearchSchema,
  component: DashboardView,
});

/**
 * A dashboard: its name and mode, and its pinned repos. The pull request
 * views of both modes (totals, stacks, rows, filter and sort) come with the
 * dashboard views batch and replace the repo list.
 */
function DashboardView() {
  const { dashboardId } = Route.useParams();
  const id = Number(dashboardId);
  const dashboard = useQuery({ ...dashboardQuery(id), enabled: Number.isInteger(id) });

  if (!Number.isInteger(id)) return <p className="text-muted-foreground">This page does not exist.</p>;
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
      <div className="flex min-w-0 flex-col gap-1" style={nativeContextMenu("dashboard", d.id)}>
        <h1 className="truncate text-xl font-semibold tracking-tight sm:text-2xl">{d.name}</h1>
        <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
          <mode.icon className="size-4" aria-hidden />
          {mode.label}
        </p>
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
        </Empty>
      ) : (
        <ul className="flex flex-col divide-y rounded-xl border">
          {d.repos.map((r) => (
            <li key={`${r.providerKind}:${r.serverHost}:${r.repoFullPath}`} className="flex min-h-10 flex-col px-4 py-2">
              <span className="truncate text-sm font-medium">{r.repoFullPath}</span>
              <span className="truncate text-xs text-muted-foreground">
                {r.serverHost}, {r.accountLogin}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
