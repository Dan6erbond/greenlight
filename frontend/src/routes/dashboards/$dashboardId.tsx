import { createFileRoute } from "@tanstack/react-router";
import { SplitView } from "@/components/pages/split-view";
import { dashboardPage } from "@/lib/api";

/**
 * A dashboard as the main page, with the pages split beside it. Its search
 * parameters are described in components/pages/view-params.
 */
export const Route = createFileRoute("/dashboards/$dashboardId")({
  component: DashboardRoute,
});

function DashboardRoute() {
  const { dashboardId } = Route.useParams();
  const id = Number(dashboardId);
  if (!Number.isInteger(id)) return <p className="text-muted-foreground">This page does not exist.</p>;
  return <SplitView main={dashboardPage(id)} />;
}
