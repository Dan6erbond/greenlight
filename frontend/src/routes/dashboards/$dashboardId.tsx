import { createFileRoute } from "@tanstack/react-router";
import { dashboardSearchSchema } from "@/lib/search";

export const Route = createFileRoute("/dashboards/$dashboardId")({
  validateSearch: dashboardSearchSchema,
  component: DashboardView,
});

/** Placeholder for the dashboard view; the real views come in a later batch. */
function DashboardView() {
  const { dashboardId } = Route.useParams();
  const { filter, sort } = Route.useSearch();

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-2">
      <h1 className="text-2xl font-semibold tracking-tight">Dashboard “{dashboardId}”</h1>
      <p className="text-sm text-muted-foreground">
        The dashboard view comes in a later step. Filter: {filter ?? "dashboard default"}, sort:{" "}
        {sort ?? "mode default"}.
      </p>
    </div>
  );
}
