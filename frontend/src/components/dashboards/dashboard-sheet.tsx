import { useForm } from "@tanstack/react-form";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { GripVertical, Settings2, TriangleAlert, X } from "lucide-react";
import { type Ref, useImperativeHandle, useRef, useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
import {
  CategoryEditor,
  categoriesFromDrafts,
  categoryDrafts,
  categoryDraftsSchema,
} from "@/components/settings/category-editor";
import { dashboardModes, modeInfo } from "@/components/shell/dashboard-mode";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Sortable, SortableContent, SortableItem, SortableItemHandle } from "@/components/ui/sortable";
import { Switch } from "@/components/ui/switch";
import { TagsInput, TagsInputInput, TagsInputItem, TagsInputList } from "@/components/ui/tags-input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import {
  appSettingsQuery,
  createDashboardMutation,
  type Dashboard,
  dashboardQuery,
  domain,
  enumValues,
  errorMessage,
  type PinnedRepo,
  repoKeyOf,
  repoParamOf,
  updateDashboardMutation,
} from "@/lib/api";
import { closeDashboardSheet, shellStore } from "@/stores/shell";
import { escapeClearsSearch, fieldBody, fieldLabel, fieldRow, pinnedRepoOf, RepoPicker } from "@/components/repos/repo-picker";
import { defaultShowDrafts, defaultSortOf, filterInfo, reviewFilters, sortsByMode } from "@/components/review/options";

const filterSchema = z.enum([domain.Filter.FilterNeedsMyReview, domain.Filter.FilterNotMine, domain.Filter.FilterAllOpen]);
const sortSchema = z.enum(enumValues(domain.Sort));

const sheetSchema = z.object({
  name: z.string().trim().min(1, "Give the dashboard a name."),
  mode: z.enum([domain.DashboardMode.ModeReviewing, domain.DashboardMode.ModeMyPRs]),
  defaultFilter: filterSchema,
  defaultSort: sortSchema,
  showDrafts: z.boolean(),
  /** The filter, sort and drafts choice kept for the mode not chosen. */
  otherMode: z.object({ filter: filterSchema, sort: sortSchema, showDrafts: z.boolean() }),
  excludedAuthors: z.array(z.string()),
  categories: categoryDraftsSchema,
  repos: z.array(
    z.object({
      providerKind: z.string(),
      serverHost: z.string(),
      accountLogin: z.string(),
      repoFullPath: z.string(),
    }),
  ),
});

type SheetValues = z.infer<typeof sheetSchema>;

/**
 * Segmented choices whose options keep their full text: they share the row
 * while they fit and wrap onto a second row when they do not.
 */
const wrappingGroup = "w-full flex-wrap";
const wrappingItem = "h-10 flex-1 basis-auto";

/**
 * The logins trimmed, with later duplicates dropped. Logins compare as Go's
 * core.normalizeLogin compares them: ignoring case and a trailing "[bot]".
 */
function uniqueAuthors(logins: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of logins) {
    const login = raw.trim();
    const key = login.toLowerCase().replace(/\[bot\]$/, "");
    if (login === "" || seen.has(key)) continue;
    seen.add(key);
    out.push(login);
  }
  return out;
}

/** What the sheet asks of its form before closing. */
type FormHandle = { isDirty: () => boolean };

/**
 * The dashboard sheet, for creating a dashboard, for editing one and for
 * creating a copy of one: its name, its mode, the default filter, drafts and
 * excluded authors, and the repos it pins, found through a search by account
 * and ordered by drag or keyboard. Opened through the shell store
 * (openNewDashboard, openEditDashboard, openDuplicateDashboard). Escape, a
 * click outside and the close button ask before they discard changes.
 */
export function DashboardSheet() {
  const sheet = useSelector(shellStore, (s) => s.dashboardSheet);
  const editId = typeof sheet === "number" ? sheet : null;
  const duplicateOf = typeof sheet === "object" && sheet !== null ? sheet.duplicateOf : null;
  const sourceId = editId ?? duplicateOf;
  const existing = useQuery({ ...dashboardQuery(sourceId ?? 0), enabled: sourceId !== null });
  const formRef = useRef<FormHandle>(null);
  const [confirmDiscard, setConfirmDiscard] = useState(false);

  return (
    <Sheet
      open={sheet !== null}
      onOpenChange={(open) => {
        if (open) return;
        if (formRef.current?.isDirty()) setConfirmDiscard(true);
        else closeDashboardSheet();
      }}
    >
      <SheetContent
        className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-xl"
        onEscapeKeyDown={(e) => {
          // Escape in the repo search clears the search first (RepoPicker
          // does that); only an empty search lets it close the sheet.
          if (escapeClearsSearch(e)) e.preventDefault();
        }}
      >
        <SheetHeader className="border-b">
          <SheetTitle>
            {editId !== null ? "Edit dashboard" : duplicateOf !== null ? "Duplicate dashboard" : "New dashboard"}
          </SheetTitle>
          <SheetDescription>
            {duplicateOf !== null
              ? "A new dashboard with the same repos and settings. The original stays as it is."
              : "Pin the repos whose pull requests the dashboard gathers. You can change everything here later."}
          </SheetDescription>
        </SheetHeader>
        {sourceId === null ? (
          // A new key per opening, so the form always starts empty.
          <DashboardForm key="new" ref={formRef} />
        ) : existing.isPending ? (
          <div className="flex flex-col gap-4 p-4">
            <Skeleton className="h-9" />
            <Skeleton className="h-10" />
            <Skeleton className="h-40" />
          </div>
        ) : existing.isError ? (
          <p role="alert" className="flex items-start gap-2 p-4 text-sm text-danger">
            <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
            The dashboard could not be loaded: {errorMessage(existing.error)}
          </p>
        ) : (
          <DashboardForm
            key={editId !== null ? `edit-${editId}` : `duplicate-${duplicateOf}`}
            source={existing.data}
            duplicate={duplicateOf !== null}
            ref={formRef}
          />
        )}
      </SheetContent>
      <AlertDialog open={confirmDiscard} onOpenChange={setConfirmDiscard}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Discard changes?</AlertDialogTitle>
            <AlertDialogDescription>The changes to this dashboard are not saved yet.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep editing</AlertDialogCancel>
            <AlertDialogAction variant="destructive" onClick={closeDashboardSheet}>
              Discard
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Sheet>
  );
}

/**
 * The sheet's form. Without a source it creates a dashboard; with one it
 * edits it or, when `duplicate` is set, creates a new dashboard prefilled
 * from it and named "<name> copy".
 */
function DashboardForm({
  source,
  duplicate = false,
  ref,
}: {
  source?: Dashboard;
  duplicate?: boolean;
  ref: Ref<FormHandle>;
}) {
  const navigate = useNavigate();
  const create = useMutation(createDashboardMutation);
  const update = useMutation(updateDashboardMutation);
  const app = useQuery(appSettingsQuery);
  const existing = duplicate ? undefined : source;
  const mode = (source?.mode as SheetValues["mode"]) ?? domain.DashboardMode.ModeReviewing;
  const otherMode =
    mode === domain.DashboardMode.ModeReviewing ? domain.DashboardMode.ModeMyPRs : domain.DashboardMode.ModeReviewing;
  const defaultValues: SheetValues = {
    name: source ? (duplicate ? `${source.name} copy` : source.name) : "",
    mode,
    defaultFilter: filterInfo(source?.defaultFilter ?? "").value,
    defaultSort: defaultSortOf(mode, source?.defaultSort),
    showDrafts: source?.showDrafts ?? defaultShowDrafts(mode),
    otherMode: {
      filter: filterInfo(source?.otherMode.filter ?? "").value,
      sort: defaultSortOf(otherMode, source?.otherMode.sort),
      showDrafts: source?.otherMode.showDrafts ?? defaultShowDrafts(otherMode),
    },
    excludedAuthors: source?.excludedAuthors ?? [],
    categories: categoryDrafts(source?.categories ?? []),
    repos: source?.repos ?? [],
  };
  const form = useForm({
    defaultValues,
    validators: { onSubmit: sheetSchema },
    onSubmit: async ({ value }) => {
      const input = {
        name: value.name.trim(),
        mode: value.mode,
        defaultFilter: value.defaultFilter,
        defaultSort: value.defaultSort,
        showDrafts: value.showDrafts,
        otherMode: value.otherMode,
        repos: value.repos,
        excludedAuthors: value.excludedAuthors,
        categories: categoriesFromDrafts(value.categories),
      };
      try {
        if (existing) {
          await update.mutateAsync({ id: existing.id, input });
          closeDashboardSheet();
        } else {
          const d = await create.mutateAsync(input);
          closeDashboardSheet();
          void navigate({ to: "/dashboards/$dashboardId", params: { dashboardId: String(d.id) } });
        }
      } catch (error) {
        toast.error(existing ? "The dashboard could not be saved" : "The dashboard could not be created", {
          description: errorMessage(error),
        });
      }
    },
  });
  useImperativeHandle(ref, () => ({ isDirty: () => form.state.isDirty }), [form]);

  return (
    <form
      className="flex min-h-0 flex-1 flex-col"
      onSubmit={(e) => {
        e.preventDefault();
        void form.handleSubmit();
      }}
    >
      {/* The form lays its fields out against the sheet's own width (a
          container), not the window's: labels above the controls in a
          narrow sheet, beside them in a wide one. */}
      <div className="@container flex min-h-0 flex-1 flex-col gap-6 overflow-y-auto p-4">
        <form.Field name="name">
          {(field) => (
            <div className={fieldRow}>
              <Label htmlFor="dashboard-name" className={fieldLabel}>
                Name
              </Label>
              <div className={fieldBody}>
                <Input
                  id="dashboard-name"
                  autoFocus
                  // A copy's name is meant to be changed, so it starts selected.
                  onFocus={duplicate ? (e) => e.currentTarget.select() : undefined}
                  autoComplete="off"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.target.value)}
                  aria-invalid={field.state.meta.errors.length > 0}
                  aria-describedby={field.state.meta.errors.length > 0 ? "dashboard-name-error" : undefined}
                />
                {field.state.meta.errors.length > 0 ? (
                  <p id="dashboard-name-error" className="text-sm text-danger">
                    {field.state.meta.errors.map((e) => e?.message).join(" ")}
                  </p>
                ) : null}
              </div>
            </div>
          )}
        </form.Field>
        <form.Field name="mode">
          {(field) => (
            <div className={fieldRow}>
              <Label id="dashboard-mode" className={fieldLabel}>
                Mode
              </Label>
              <div className={fieldBody}>
                <ToggleGroup
                  type="single"
                  variant="outline"
                  spacing={1}
                  value={field.state.value}
                  onValueChange={(v) => {
                    if (!v || v === field.state.value) return;
                    // Each mode keeps its own filter, sort and drafts choice:
                    // the shown ones trade places with the kept ones.
                    const { defaultFilter, defaultSort, showDrafts, otherMode } = form.state.values;
                    field.handleChange(v as SheetValues["mode"]);
                    form.setFieldValue("defaultFilter", otherMode.filter);
                    form.setFieldValue("defaultSort", otherMode.sort);
                    form.setFieldValue("showDrafts", otherMode.showDrafts);
                    form.setFieldValue("otherMode", { filter: defaultFilter, sort: defaultSort, showDrafts });
                  }}
                  aria-labelledby="dashboard-mode"
                  className={wrappingGroup}
                >
                  {dashboardModes.map(({ value, label, icon: Icon }) => (
                    <ToggleGroupItem key={value} value={value} className={wrappingItem}>
                      <Icon aria-hidden />
                      {label}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
                <p className="text-sm text-muted-foreground">{modeInfo(field.state.value).description}</p>
              </div>
            </div>
          )}
        </form.Field>
        <form.Subscribe selector={(s) => s.values.mode}>
          {(currentMode) =>
            currentMode === domain.DashboardMode.ModeReviewing ? (
              <form.Field name="defaultFilter">
                {(field) => (
                  <div className={fieldRow}>
                    <Label id="dashboard-filter" className={fieldLabel}>
                      Default filter
                    </Label>
                    <div className={fieldBody}>
                      <ToggleGroup
                        type="single"
                        variant="outline"
                        spacing={1}
                        value={field.state.value}
                        onValueChange={(v) => {
                          if (v) field.handleChange(v as SheetValues["defaultFilter"]);
                        }}
                        aria-labelledby="dashboard-filter"
                        className={wrappingGroup}
                      >
                        {reviewFilters.map(({ value, label }) => (
                          <ToggleGroupItem key={value} value={value} className={wrappingItem}>
                            {label}
                          </ToggleGroupItem>
                        ))}
                      </ToggleGroup>
                      <p className="text-sm text-muted-foreground">
                        {filterInfo(field.state.value).description} The dashboard opens with this filter. A filter
                        chosen on its page becomes the new default.
                      </p>
                    </div>
                  </div>
                )}
              </form.Field>
            ) : null
          }
        </form.Subscribe>
        <form.Subscribe selector={(s) => s.values.mode}>
          {(currentMode) => (
            <form.Field name="defaultSort">
              {(field) => (
                <div className={fieldRow}>
                  <Label htmlFor="dashboard-sort" className={fieldLabel}>
                    Default sort
                  </Label>
                  <div className={fieldBody}>
                    <Select value={field.state.value} onValueChange={(v) => field.handleChange(v as SheetValues["defaultSort"])}>
                      <SelectTrigger id="dashboard-sort" className="h-10 w-full" aria-describedby="dashboard-sort-description">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(sortsByMode[currentMode] ?? []).map((o) => (
                          <SelectItem key={o.value} value={o.value}>
                            {o.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <p id="dashboard-sort-description" className="text-sm text-muted-foreground">
                      The dashboard opens sorted this way. A sort chosen on its page becomes the new default.
                    </p>
                  </div>
                </div>
              )}
            </form.Field>
          )}
        </form.Subscribe>
        <form.Field name="showDrafts">
          {(field) => (
            <div className={fieldRow}>
              <Label htmlFor="dashboard-drafts" className={fieldLabel}>
                Show drafts
              </Label>
              <div className="flex min-w-0 items-start gap-3 @lg:pt-2.5">
                <Switch
                  id="dashboard-drafts"
                  className="mt-0.5"
                  checked={field.state.value}
                  onCheckedChange={field.handleChange}
                  aria-describedby="dashboard-drafts-description"
                />
                <p id="dashboard-drafts-description" className="text-sm text-muted-foreground">
                  New "Reviewing" dashboards hide draft pull requests; new "My PRs" dashboards show them, because
                  your drafts are your work in progress.
                </p>
              </div>
            </div>
          )}
        </form.Field>
        <form.Field name="excludedAuthors">
          {(field) => (
            <div className={fieldRow}>
              <Label htmlFor="dashboard-authors" className={fieldLabel}>
                Excluded authors
              </Label>
              <div className={fieldBody}>
                <TagsInput
                  className="w-full"
                  value={field.state.value}
                  // Only empty entries are refused here: checking for
                  // duplicates in onValidate would also refuse a tag being
                  // edited, which is still in the list. Duplicates are
                  // dropped from the new list instead.
                  onValueChange={(v) => field.handleChange(uniqueAuthors(v))}
                  editable
                  addOnPaste
                  addOnTab
                  blurBehavior="add"
                  onValidate={(v) => v.trim() !== ""}
                >
                  <TagsInputList>
                    {field.state.value.map((a) => (
                      <TagsInputItem key={a} value={a}>
                        {a}
                      </TagsInputItem>
                    ))}
                    <TagsInputInput
                      id="dashboard-authors"
                      autoComplete="off"
                      className="min-w-24"
                      aria-describedby="dashboard-authors-description"
                    />
                  </TagsInputList>
                </TagsInput>
                <p id="dashboard-authors-description" className="text-sm text-muted-foreground">
                  Pull requests by these logins are left out, for example bots such as dependabot or renovate. Case
                  and a trailing "[bot]" are ignored. Press Enter after each login.
                </p>
              </div>
            </div>
          )}
        </form.Field>
        <form.Field name="categories">
          {(field) => (
            <CategoryEditor
              label="File categories"
              description="Added to the app-wide categories on every repo this dashboard pins. Use an existing category's name to add globs to it, or a new name for a category of this dashboard's own."
              broader={app.data?.categories}
              value={field.state.value}
              onChange={field.handleChange}
              onBlur={field.handleBlur}
              error={field.state.meta.errors.map((e) => e?.message).join(" ") || undefined}
            />
          )}
        </form.Field>
        <form.Subscribe selector={(s) => s.isDirty}>
          {(dirty) => (
            <form.Field name="repos">
              {(field) => (
                <>
                  <PinnedRepos repos={field.state.value} onChange={field.handleChange} dirty={dirty} />
                  <RepoPicker
                    heading="Add repos"
                    selected={new Set(field.state.value.map(repoKeyOf))}
                    selectedLabel="pinned"
                    preferredAccount={field.state.value[0]}
                    noAccountsHint="Log in with the gh or glab command-line tool, then reopen this sheet."
                    onSelect={(repo) => {
                      const key = repoKeyOf(pinnedRepoOf(repo));
                      const repos = field.state.value;
                      field.handleChange(
                        repos.some((r) => repoKeyOf(r) === key)
                          ? repos.filter((r) => repoKeyOf(r) !== key)
                          : [...repos, pinnedRepoOf(repo)],
                      );
                    }}
                  />
                </>
              )}
            </form.Field>
          )}
        </form.Subscribe>
      </div>
      <SheetFooter className="flex-row justify-end border-t">
        <Button type="button" variant="outline" className="h-10" onClick={closeDashboardSheet}>
          Cancel
        </Button>
        <form.Subscribe selector={(s) => s.isSubmitting}>
          {(submitting) => (
            <Button type="submit" className="h-10" disabled={submitting}>
              {existing ? "Save" : "Create dashboard"}
            </Button>
          )}
        </form.Subscribe>
      </SheetFooter>
    </form>
  );
}

/**
 * The pinned repos in the dashboard's order. Each moves by dragging its
 * handle, or by focusing the handle, pressing Space, the arrow keys and
 * Space again. A repo's settings are a page of their own, so the link to
 * them waits until the sheet's changes are saved.
 */
function PinnedRepos({
  repos,
  onChange,
  dirty,
}: {
  repos: PinnedRepo[];
  onChange: (repos: PinnedRepo[]) => void;
  dirty: boolean;
}) {
  return (
    <section className="flex flex-col gap-2" aria-labelledby="pinned-repos">
      <h3 id="pinned-repos" className="text-sm font-medium">
        Pinned repos
      </h3>
      {repos.length === 0 ? (
        <p className="rounded-lg border border-dashed p-3 text-sm text-muted-foreground">
          No repos pinned yet. Search for repos below and pick them to pin them.
        </p>
      ) : (
        <Sortable
          value={repos}
          onValueChange={onChange}
          getItemValue={repoKeyOf}
          getItemLabel={(r) => r.repoFullPath}
          flatCursor
        >
          <SortableContent asChild>
            <ul className="flex flex-col divide-y rounded-lg border">
              {repos.map((r) => (
                <SortableItem key={repoKeyOf(r)} value={repoKeyOf(r)} asChild>
                  <li className="flex min-h-12 items-center gap-1 bg-popover px-1 first:rounded-t-lg last:rounded-b-lg">
                    <SortableItemHandle asChild>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-10 shrink-0 text-muted-foreground"
                        aria-label={`Move ${r.repoFullPath}`}
                      >
                        <GripVertical aria-hidden />
                      </Button>
                    </SortableItemHandle>
                    <div className="flex min-w-0 flex-1 flex-col py-1.5">
                      <span className="truncate text-sm font-medium">{r.repoFullPath}</span>
                      <span className="truncate text-xs text-muted-foreground">
                        {r.serverHost}, through {r.accountLogin}
                      </span>
                    </div>
                    {dirty ? null : (
                      <Button
                        asChild
                        variant="ghost"
                        size="icon"
                        className="size-10 shrink-0"
                        aria-label={`Settings of ${r.repoFullPath}`}
                        title="Repo settings"
                      >
                        <Link
                          to="/repos/$repoKey/settings"
                          params={{ repoKey: repoParamOf(r) }}
                          onClick={closeDashboardSheet}
                        >
                          <Settings2 aria-hidden />
                        </Link>
                      </Button>
                    )}
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="size-10 shrink-0"
                      aria-label={`Unpin ${r.repoFullPath}`}
                      title="Unpin"
                      onClick={() => onChange(repos.filter((x) => repoKeyOf(x) !== repoKeyOf(r)))}
                    >
                      <X aria-hidden />
                    </Button>
                  </li>
                </SortableItem>
              ))}
            </ul>
          </SortableContent>
        </Sortable>
      )}
      {repos.length > 0 ? (
        <p className="text-xs text-muted-foreground">
          {dirty
            ? "Save the dashboard to open a repo's settings, such as its ignore globs."
            : "Drag a repo by its handle to reorder, or focus the handle and use Space and the arrow keys."}
        </p>
      ) : null}
    </section>
  );
}
