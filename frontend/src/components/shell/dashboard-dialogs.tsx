import { useForm } from "@tanstack/react-form";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useRouter } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { useEffect } from "react";
import { toast } from "sonner";
import { z } from "zod";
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
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import {
  createDashboardMutation,
  dashboardsQuery,
  deleteDashboardMutation,
  domain,
  errorMessage,
  onDashboardMenu,
} from "@/lib/api";
import { setDeleteDashboardId, setNewDashboardOpen, shellStore } from "@/stores/shell";
import { dashboardModes, modeInfo } from "./dashboard-mode";

const newDashboardSchema = z.object({
  name: z.string().trim().min(1, "Give the dashboard a name."),
  mode: z.enum([domain.DashboardMode.ModeReviewing, domain.DashboardMode.ModeMyPRs]),
});

/**
 * Creates a dashboard from a name and a mode. Pinning repos, the default
 * filter and excluded authors belong to the dashboard editor, which replaces
 * this dialog in the dashboards batch; a dashboard starts without repos.
 */
export function NewDashboardDialog() {
  const open = useSelector(shellStore, (s) => s.newDashboardOpen);
  const navigate = useNavigate();
  const create = useMutation(createDashboardMutation);
  const form = useForm({
    defaultValues: { name: "", mode: domain.DashboardMode.ModeReviewing as domain.DashboardMode },
    validators: { onSubmit: newDashboardSchema },
    onSubmit: async ({ value }) => {
      try {
        const d = await create.mutateAsync({
          name: value.name.trim(),
          mode: value.mode,
          defaultFilter: domain.Filter.$zero,
          defaultSort: domain.Sort.$zero,
          showDrafts: null,
          repos: [],
          excludedAuthors: [],
        });
        setNewDashboardOpen(false);
        void navigate({ to: "/dashboards/$dashboardId", params: { dashboardId: String(d.id) } });
      } catch (error) {
        toast.error("The dashboard could not be created", { description: errorMessage(error) });
      }
    },
  });

  // However the dialog closes (Cancel, Escape, a click outside, after
  // creating), it opens empty the next time.
  useEffect(() => {
    if (!open) form.reset();
  }, [open, form]);

  return (
    <Dialog open={open} onOpenChange={setNewDashboardOpen}>
      <DialogContent className="sm:max-w-md">
        <form
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void form.handleSubmit();
          }}
        >
          <DialogHeader>
            <DialogTitle>New dashboard</DialogTitle>
            <DialogDescription>You can rename it and change its mode later.</DialogDescription>
          </DialogHeader>
          <form.Field name="name">
            {(field) => (
              <div className="flex flex-col gap-2">
                <Label htmlFor={field.name}>Name</Label>
                <Input
                  id={field.name}
                  autoFocus
                  autoComplete="off"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  aria-invalid={field.state.meta.errors.length > 0}
                  aria-describedby={field.state.meta.errors.length > 0 ? `${field.name}-error` : undefined}
                />
                {field.state.meta.errors.length > 0 ? (
                  <p id={`${field.name}-error`} className="text-sm text-danger">
                    {field.state.meta.errors.map((e) => e?.message).join(" ")}
                  </p>
                ) : null}
              </div>
            )}
          </form.Field>
          <form.Field name="mode">
            {(field) => (
              <div className="flex flex-col gap-2">
                <Label id="new-dashboard-mode">Mode</Label>
                <ToggleGroup
                  type="single"
                  variant="outline"
                  spacing={0}
                  value={field.state.value}
                  onValueChange={(v) => {
                    if (v) field.handleChange(v as domain.DashboardMode);
                  }}
                  aria-labelledby="new-dashboard-mode"
                  className="w-full"
                >
                  {dashboardModes.map(({ value, label, icon: Icon }) => (
                    <ToggleGroupItem key={value} value={value} className="h-10 flex-1">
                      <Icon aria-hidden />
                      {label}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
                <p className="text-sm text-muted-foreground">{modeInfo(field.state.value).description}</p>
              </div>
            )}
          </form.Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setNewDashboardOpen(false)}>
              Cancel
            </Button>
            <form.Subscribe selector={(s) => s.isSubmitting}>
              {(submitting) => (
                <Button type="submit" disabled={submitting}>
                  Create dashboard
                </Button>
              )}
            </form.Subscribe>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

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
  const navigate = useNavigate();
  useEffect(
    () =>
      onDashboardMenu((event) => {
        if (event.action === "open") {
          void navigate({ to: "/dashboards/$dashboardId", params: { dashboardId: String(event.dashboardId) } });
        } else if (event.action === "delete") {
          setDeleteDashboardId(event.dashboardId);
        }
      }),
    [navigate],
  );
}
