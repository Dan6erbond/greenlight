import { useDebouncedValue } from "@tanstack/react-pacer";
import { useForm } from "@tanstack/react-form";
import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { Archive, Check, GripVertical, Lock, Settings2, TriangleAlert, X } from "lucide-react";
import { type Ref, useImperativeHandle, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import { z } from "zod";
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
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";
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
  type Account,
  createDashboardMutation,
  type Dashboard,
  dashboardQuery,
  domain,
  enumValues,
  errorMessage,
  type PinnedRepo,
  type ProviderStatus,
  providersQuery,
  type Repo,
  repoKeyOf,
  repoParamOf,
  repoSearchQuery,
  updateDashboardMutation,
} from "@/lib/api";
import { closeDashboardSheet, shellStore } from "@/stores/shell";
import { defaultShowDrafts, defaultSortOf, filterInfo, reviewFilters, sortsByMode } from "@/components/review/options";

const sheetSchema = z.object({
  name: z.string().trim().min(1, "Give the dashboard a name."),
  mode: z.enum([domain.DashboardMode.ModeReviewing, domain.DashboardMode.ModeMyPRs]),
  defaultFilter: z.enum([domain.Filter.FilterNeedsMyReview, domain.Filter.FilterNotMine, domain.Filter.FilterAllOpen]),
  defaultSort: z.enum(enumValues(domain.Sort)),
  showDrafts: z.boolean(),
  excludedAuthors: z.array(z.string()),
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
 * The layout of a field against the sheet's width (the form body is a
 * container): label above the control in a narrow sheet, label column beside
 * it once the sheet is wide enough.
 */
const fieldRow = "grid gap-2 @lg:grid-cols-[8rem_minmax(0,1fr)] @lg:gap-x-4";
const fieldLabel = "self-start @lg:pt-2.5";
const fieldBody = "flex min-w-0 flex-col gap-2";
/**
 * Segmented choices whose options keep their full text: they share the row
 * while they fit and wrap onto a second row when they do not.
 */
const wrappingGroup = "w-full flex-wrap";
const wrappingItem = "h-10 flex-1 basis-auto";

/** An account with the name of its provider, for the account picker. */
type PickableAccount = Account & { providerName: string };

function accountKey(a: { provider: string; host: string; login: string }): string {
  return `${a.provider}:${a.host}/${a.login}`.toLowerCase();
}

function pinnedAccountKey(r: PinnedRepo): string {
  return accountKey({ provider: r.providerKind, host: r.serverHost, login: r.accountLogin });
}

function accountsOf(providers: ProviderStatus[] | undefined): PickableAccount[] {
  return (providers ?? []).flatMap((p) =>
    p.enabled ? p.servers.flatMap((s) => s.accounts.map((a) => ({ ...a, providerName: p.name }))) : [],
  );
}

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
          const t = e.target;
          if (t instanceof HTMLInputElement && t.hasAttribute("cmdk-input") && t.value !== "") e.preventDefault();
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
  const existing = duplicate ? undefined : source;
  const mode = (source?.mode as SheetValues["mode"]) ?? domain.DashboardMode.ModeReviewing;
  const defaultValues: SheetValues = {
    name: source ? (duplicate ? `${source.name} copy` : source.name) : "",
    mode,
    defaultFilter: filterInfo(source?.defaultFilter ?? "").value,
    defaultSort: defaultSortOf(mode, source?.defaultSort),
    showDrafts: source?.showDrafts ?? defaultShowDrafts(mode),
    excludedAuthors: source?.excludedAuthors ?? [],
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
        repos: value.repos,
        excludedAuthors: value.excludedAuthors,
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
                  autoFocus={!existing}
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
                    field.handleChange(v as SheetValues["mode"]);
                    // Drafts and sort follow the new mode's defaults, as for a
                    // new dashboard; back in the source's mode they return to
                    // its stored values.
                    const back = source !== undefined && v === source.mode;
                    form.setFieldValue("showDrafts", back ? source.showDrafts : defaultShowDrafts(v));
                    form.setFieldValue("defaultSort", defaultSortOf(v, back ? source.defaultSort : undefined));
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
        <form.Subscribe selector={(s) => s.isDirty}>
          {(dirty) => (
            <form.Field name="repos">
              {(field) => (
                <>
                  <PinnedRepos repos={field.state.value} onChange={field.handleChange} dirty={dirty} />
                  <RepoPicker repos={field.state.value} onChange={field.handleChange} />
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

/**
 * Finds repos through one account and pins or unpins them. Without a query
 * it lists the account's own repos, most recently active first.
 */
function RepoPicker({ repos, onChange }: { repos: PinnedRepo[]; onChange: (repos: PinnedRepo[]) => void }) {
  const providers = useQuery(providersQuery);
  const accounts = useMemo(() => accountsOf(providers.data), [providers.data]);
  const [chosen, setChosen] = useState<string | null>(null);
  // The account of the first pinned repo, the active one, or the first.
  const fallback =
    accounts.find((a) => repos[0] && accountKey(a) === pinnedAccountKey(repos[0])) ??
    accounts.find((a) => a.active) ??
    accounts[0];
  const account = accounts.find((a) => accountKey(a) === chosen) ?? fallback;

  const [search, setSearch] = useState("");
  const [query] = useDebouncedValue(search.trim(), { wait: 300 });
  const results = useQuery({
    ...repoSearchQuery(account ?? { provider: "", host: "", login: "", sources: [], active: false }, query),
    enabled: account !== undefined,
    placeholderData: keepPreviousData,
  });

  const pinned = new Set(repos.map(repoKeyOf));
  const toggle = (repo: Repo) => {
    const p: PinnedRepo = {
      providerKind: repo.ref.provider,
      serverHost: repo.ref.host,
      accountLogin: repo.ref.account,
      repoFullPath: repo.ref.fullPath,
    };
    const key = repoKeyOf(p);
    onChange(pinned.has(key) ? repos.filter((r) => repoKeyOf(r) !== key) : [...repos, p]);
  };

  const byProvider = new Map<string, PickableAccount[]>();
  for (const a of accounts) byProvider.set(a.providerName, [...(byProvider.get(a.providerName) ?? []), a]);

  return (
    <section className="flex flex-col gap-2" aria-labelledby="add-repos">
      <h3 id="add-repos" className="text-sm font-medium">
        Add repos
      </h3>
      {providers.isPending ? (
        <Skeleton className="h-10" />
      ) : accounts.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          No logged-in accounts found. Log in with the gh or glab command-line tool, then reopen this sheet.
        </p>
      ) : (
        <>
          <div className={fieldRow}>
            <Label htmlFor="repo-account" className={`${fieldLabel} text-muted-foreground`}>
              Account
            </Label>
            <Select
              value={account ? accountKey(account) : undefined}
              onValueChange={(key) => {
                setChosen(key);
                // A new account starts a new search.
                setSearch("");
              }}
            >
              <SelectTrigger id="repo-account" className="h-10 w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {[...byProvider].map(([name, list]) => (
                  <SelectGroup key={name}>
                    <SelectLabel>{name}</SelectLabel>
                    {list.map((a) => (
                      <SelectItem key={accountKey(a)} value={accountKey(a)}>
                        {a.login} on {a.host}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Command shouldFilter={false} className="rounded-lg border">
            <CommandInput
              value={search}
              onValueChange={setSearch}
              onKeyDown={(e) => {
                // The sheet leaves this Escape alone while there is text.
                if (e.key === "Escape" && search !== "") setSearch("");
              }}
              placeholder="Search repos by name or owner/name"
              aria-label="Search repos"
            />
            <CommandList className="max-h-72">
              {results.isPending ? (
                <div className="flex flex-col gap-2 p-2">
                  <Skeleton className="h-10" />
                  <Skeleton className="h-10" />
                  <Skeleton className="h-10" />
                </div>
              ) : results.isError ? (
                <p role="alert" className="flex items-start gap-2 p-3 text-sm text-danger">
                  <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
                  {errorMessage(results.error)}
                </p>
              ) : (
                <>
                  <CommandEmpty>{query ? "No repos match." : "This account has no repos."}</CommandEmpty>
                  <CommandGroup heading={query ? "Results" : "Recently active"}>
                    {results.data.map((repo) => {
                      const key = repoKeyOf({
                        providerKind: repo.ref.provider,
                        serverHost: repo.ref.host,
                        accountLogin: repo.ref.account,
                        repoFullPath: repo.ref.fullPath,
                      });
                      const isPinned = pinned.has(key);
                      return (
                        <CommandItem key={key} value={key} onSelect={() => toggle(repo)} className="min-h-10">
                          <Check className={isPinned ? "text-brand" : "invisible"} aria-hidden />
                          <div className="flex min-w-0 flex-1 flex-col">
                            <span className="truncate">
                              {repo.ref.fullPath}
                              {isPinned ? <span className="sr-only"> (pinned)</span> : null}
                            </span>
                            {repo.description ? (
                              <span className="truncate text-xs text-muted-foreground">{repo.description}</span>
                            ) : null}
                          </div>
                          {repo.private ? <Lock className="text-muted-foreground" aria-label="Private" /> : null}
                          {repo.archived ? <Archive className="text-muted-foreground" aria-label="Archived" /> : null}
                        </CommandItem>
                      );
                    })}
                  </CommandGroup>
                </>
              )}
            </CommandList>
          </Command>
        </>
      )}
    </section>
  );
}
