import { useMutation, useQuery } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { useEffect } from "react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { usePageActions } from "@/hooks/use-pages";
import { dashboardPage, dashboardsQuery, deleteDashboardMutation, errorMessage, onDashboardMenu } from "@/lib/api";
import { openDuplicateDashboard, openEditDashboard, setDeleteDashboardId, shellStore } from "@/stores/shell";

/**
 * Confirms deleting a dashboard; opened from its native context menu. When
 * the deleted dashboard is the one shown, the app goes back to the start
 * before the dashboard's query is removed, so the page does not refetch a
 * dashboard that no longer exists.
 */
export function DeleteDashboardDialog() {
  const id = useSelector(shellStore, (s) => s.deleteDashboardId);
  const dashboards = useQuery(dashboardsQuery);
  const router = useRouter();
  const remove = useMutation({
    ...deleteDashboardMutation,
    onSuccess: async (...args) => {
      const [, deletedId] = args;
      if (router.state.location.pathname === `/dashboards/${deletedId}`) await router.navigate({ to: "/" });
      await deleteDashboardMutation.onSuccess?.(...args);
    },
  });
  const dashboard = dashboards.data?.find((d) => d.id === id);

  return (
    <AlertDialog open={id !== null && dashboard !== undefined} onOpenChange={(open) => !open && setDeleteDashboardId(null)}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete “{dashboard?.name}”?</AlertDialogTitle>
          <AlertDialogDescription>
            The dashboard and its pinned repos are removed. The repos' own settings, such as their ignore globs, stay.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            variant="destructive"
            onClick={() => {
              if (id === null) return;
              remove.mutate(id, {
                onError: (error) =>
                  toast.error("The dashboard could not be deleted", { description: errorMessage(error) }),
              });
              setDeleteDashboardId(null);
            }}
          >
            Delete dashboard
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

/** Acts on the entries picked in a dashboard's native context menu. */
export function useDashboardMenu(): void {
  const { open, openInSplit, openInWindow } = usePageActions();
  useEffect(
    () =>
      onDashboardMenu((event) => {
        if (event.action === "open") {
          open(dashboardPage(event.dashboardId));
        } else if (event.action === "split") {
          void openInSplit(dashboardPage(event.dashboardId));
        } else if (event.action === "window") {
          openInWindow(dashboardPage(event.dashboardId));
        } else if (event.action === "edit") {
          openEditDashboard(event.dashboardId);
        } else if (event.action === "duplicate") {
          openDuplicateDashboard(event.dashboardId);
        } else if (event.action === "delete") {
          setDeleteDashboardId(event.dashboardId);
        }
      }),
    [open, openInSplit, openInWindow],
  );
}
