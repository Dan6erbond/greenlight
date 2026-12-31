import { hashKey, type MutationOptions, mutationOptions, type QueryClient, queryOptions } from "@tanstack/react-query";
import { Browser, Events, System, Window } from "@wailsio/runtime";
import type { CSSProperties } from "react";
import {
  GreenlightDashboardMenu,
  GreenlightMarkViewed,
  GreenlightMutation,
  GreenlightRateLimit,
  GreenlightRepoMenu,
  GreenlightSyncStatus,
  GreenlightViewedRefreshed,
} from "../../bindings/events";
import {
  AccountService,
  DashboardService,
  RepoProblemKind,
  SettingsService,
  ShellService,
  SyncService,
  SyncState,
} from "../../bindings/github.com/Dan6erbond/greenlight";
import type {
  AutostartState,
  DashboardData as DashboardDataModel,
  DashboardMenuEvent,
  DashboardViewOptions,
  FileResult,
  MarkViewedFailure,
  MarkViewedProgress,
  MarkViewedRequest,
  AuthorCard as AuthorCardModel,
  MarkViewedResult as MarkViewedResultModel,
  PullRequestFiles as PullRequestFilesModel,
  PullRequestKey,
  RepoMenuEvent,
  RepoPageData as RepoPageDataModel,
  RepoProblem,
  RepoViewOptions as RepoViewOptionsModel,
  StorageInfo,
  SyncStatusEvent,
} from "../../bindings/github.com/Dan6erbond/greenlight";
import * as core from "../../bindings/github.com/Dan6erbond/greenlight/internal/core";
import * as domain from "../../bindings/github.com/Dan6erbond/greenlight/internal/domain";
import type * as fetch from "../../bindings/github.com/Dan6erbond/greenlight/internal/fetch";
import * as store from "../../bindings/github.com/Dan6erbond/greenlight/internal/store";

/**
 * The one module that talks to the Go backend. Components and other modules
 * never import from `frontend/bindings/` or `@wailsio/runtime` themselves:
 * they use the query and mutation functions and the types re-exported here,
 * so a later mobile or web shell can swap the Wails bindings for HTTP calls in
 * this file alone.
 */

// The generated models, re-exported as namespaces. The domain enums are real
// TypeScript enums used at runtime (for example by Zod schemas). Wails v3
// generates them from the Go constants, so their members carry the Go constant
// names (domain.ProviderKind.ProviderGitHub), and each enum has an extra
// `$zero` member for the Go zero value ("").
export { core, domain, store };

/**
 * Provider and source kinds are open identifiers in Go: a provider added
 * later (Gitea, Forgejo) brings its own kind, which the generated enums do
 * not list. Components therefore treat them as plain strings, show the
 * provider's `name` from the backend, and adapt to its `capabilities` rather
 * than to its kind.
 */
export type ProviderKind = domain.ProviderKind | (string & {});
export type SourceKind = domain.SourceKind | (string & {});

/**
 * A login on a server, identified by provider, host and login. `sources` lists
 * every source that knows it, highest precedence first; its token comes from
 * the first.
 */
export type Account = Omit<domain.Account, "provider" | "sources"> & { provider: ProviderKind; sources: SourceKind[] };
export type Problem = Omit<domain.Problem, "provider" | "source"> & { provider: ProviderKind; source: SourceKind };
export type Capabilities = domain.Capabilities;
/**
 * A server a provider reaches, merged across the sources that know it, with
 * its own capabilities and its accounts. Go sends a nil slice as null, so the
 * generated types allow null; providersQuery turns every null list into an
 * empty one, so components always get arrays.
 */
export type Server = Omit<domain.Server, "provider" | "sources" | "accounts"> & {
  provider: ProviderKind;
  sources: SourceKind[];
  accounts: Account[];
};
export type ProviderStatus = Omit<domain.ProviderStatus, "kind" | "servers" | "problems"> & {
  kind: ProviderKind;
  servers: Server[];
  problems: Problem[];
};

/**
 * The settings types. Go never sends null for these lists (the store returns
 * empty lists), but the generated types allow null for every Go slice, so the
 * query functions below normalize defensively and these types drop the null.
 */
/**
 * A file category: a name, a colour from the palette in
 * `@/lib/category-colors`, globs and whether its unviewed files count as
 * progress. Categories are set app-wide, per dashboard and per repo.
 */
export type Category = Omit<store.Category, "globs"> & { globs: string[] };
/** One category's counts in a pull request, stack or dashboard. */
export type CategoryTotals = core.CategoryTotals;
export type AppSettings = Omit<store.AppSettings, "ignoreGlobs" | "categories"> & {
  ignoreGlobs: string[];
  categories: Category[];
};
/** The colour theme: system (the default), light or dark. */
export type Theme = store.Theme;
export type PinnedRepo = store.PinnedRepo;
export type Dashboard = Omit<store.Dashboard, "repos" | "excludedAuthors" | "categories"> & {
  repos: PinnedRepo[];
  excludedAuthors: string[];
  categories: Category[];
};
/**
 * What creating or updating a dashboard takes. An empty defaultFilter or
 * defaultSort, and a null showDrafts, take the mode's defaults in Go.
 */
export type DashboardInput = store.DashboardInput;
export type ProviderSetting = store.Provider;
export type RepoKey = store.RepoKey;

/**
 * The stable key of a repo, the same as Go's domain.RepoRef.Key, for example
 * "github:github.com/owner/name". It is lower-cased, because both forges treat
 * host and path case-insensitively, so it identifies a repo; the view's items
 * carry it.
 */
export function repoKeyOf(r: RepoKey | PinnedRepo): string {
  return repoParamOf(r).toLowerCase();
}

/**
 * The repo settings page's URL parameter for a repo, like repoKeyOf but in
 * the repo's own casing, so the page shows and saves the real path.
 */
export function repoParamOf(r: RepoKey | PinnedRepo): string {
  return `${r.providerKind}:${r.serverHost}/${r.repoFullPath}`;
}

/** Reads a parameter made by repoParamOf back into its parts; null when it is not one. */
export function parseRepoKey(key: string): RepoKey | null {
  const m = /^([^:/]+):([^/]+)\/(.+)$/.exec(key);
  if (!m?.[1] || !m[2] || !m[3]) return null;
  return { providerKind: m[1], serverHost: m[2], repoFullPath: m[3] };
}
/** requiredApprovals: null means automatic (follow the forge), a number overrides it. */
export type RepoSettings = Omit<store.RepoSettings, "ignoreGlobs" | "categories"> & {
  ignoreGlobs: string[];
  categories: Category[];
};
export type StoredServer = store.Server;
/**
 * One entry of the sidebar's "Repositories" group: a repo that dashboards
 * pin (`dashboards`, in sidebar order), that was added directly (`direct`),
 * or both. `repo` carries the account its page reads it through. Only a
 * direct repo that no dashboard pins can be removed.
 */
export type SidebarRepo = Omit<store.SidebarRepo, "dashboards"> & { dashboards: store.DashboardRef[] };
/** What a repo page opens with: its mode, filter, sort and drafts setting. */
export type RepoPageChoices = store.RepoView;
/**
 * A page that a pane can show: a dashboard (`dashboardId`) or a repo page
 * (`repo`). Exactly one is set.
 */
export type Page = store.Page;
/** A page in a split view, with its width relative to the other panes. */
export type SplitPane = store.SplitPane;

export function dashboardPage(id: number): Page {
  return { dashboardId: id, repo: null };
}

export function repoPage({ providerKind, serverHost, repoFullPath }: RepoKey | PinnedRepo): Page {
  return { dashboardId: 0, repo: { providerKind, serverHost, repoFullPath } };
}

/** The stable key of a page: "dashboard-3", or the repo's key. */
export function pageKeyOf(page: Page): string {
  return page.repo ? repoKeyOf(page.repo) : `dashboard-${page.dashboardId}`;
}

export type SettingsSnapshot = Omit<
  store.Snapshot,
  "settings" | "providers" | "servers" | "dashboards" | "repos" | "sidebarRepos" | "repoViews"
> & {
  settings: AppSettings;
  providers: ProviderSetting[];
  servers: StoredServer[];
  dashboards: Dashboard[];
  repos: RepoSettings[];
  sidebarRepos: PinnedRepo[];
  repoViews: RepoPageChoices[];
};
export type RestoreResult = { settings: AppSettings; added: number };
export type ImportResult = FileResult & { settings: SettingsSnapshot };
export type { FileResult, StorageInfo };

/**
 * A dashboard's sync started, succeeded or failed (`state`), at `at` (an
 * ISO timestamp); `message` is the plain-language reason of a failure.
 */
export type { SyncStatusEvent };
export { SyncState };
/** One account's latest rate-limit budget on a host, from the response headers. */
export type RateLimitBudget = fetch.Budget;
/**
 * The rate-limit state of one host. `backoffUntil` is when Greenlight stops
 * holding requests back (a past time means the backoff is over), null when it
 * never did.
 */
export type RateLimitStatus = Omit<fetch.RateLimitStatus, "budgets"> & { budgets: RateLimitBudget[] };

function rateLimitStatus(s: fetch.RateLimitStatus): RateLimitStatus {
  return { ...s, budgets: s.budgets ?? [] };
}

/**
 * The values of a generated enum without its `$zero` member, for example to
 * validate a URL parameter, where the Go zero value is not a valid choice.
 */
export function enumValues<T extends string>(e: Record<string, T>): [T, ...T[]] {
  const values = Object.entries(e)
    .filter(([key]) => key !== "$zero")
    .map(([, value]) => value);
  if (values.length === 0) throw new Error("enumValues: the enum has no members besides $zero");
  return values as [T, ...T[]];
}

function categories(cs: store.Category[] | null | undefined): Category[] {
  return (cs ?? []).map((c) => ({ ...c, globs: c.globs ?? [] }));
}

function appSettings(s: store.AppSettings): AppSettings {
  return { ...s, ignoreGlobs: s.ignoreGlobs ?? [], categories: categories(s.categories) };
}

function dashboard(d: store.Dashboard): Dashboard {
  return { ...d, repos: d.repos ?? [], excludedAuthors: d.excludedAuthors ?? [], categories: categories(d.categories) };
}

function repoSettings(r: store.RepoSettings): RepoSettings {
  return { ...r, ignoreGlobs: r.ignoreGlobs ?? [], categories: categories(r.categories) };
}

function snapshot(s: store.Snapshot): SettingsSnapshot {
  return {
    ...s,
    settings: appSettings(s.settings),
    providers: s.providers ?? [],
    servers: s.servers ?? [],
    dashboards: (s.dashboards ?? []).map(dashboard),
    repos: (s.repos ?? []).map(repoSettings),
    sidebarRepos: s.sidebarRepos ?? [],
    repoViews: s.repoViews ?? [],
  };
}

function sidebarRepo(r: store.SidebarRepo): SidebarRepo {
  return { ...r, dashboards: r.dashboards ?? [] };
}

/**
 * Query options for the Go bindings, so routes, loaders and later batches
 * share one query key per binding.
 *
 * Each queryFn hands TanStack Query's abort signal to the binding's
 * CancellablePromise: `cancelOn(signal)` calls `.cancel()` on the promise when
 * the query is aborted (for example when its last observer unmounts), which
 * cancels the Go method's context.
 */
export const providersQuery = queryOptions({
  queryKey: ["providers"],
  queryFn: async ({ signal }): Promise<ProviderStatus[]> => {
    const res = await AccountService.ListProviders().cancelOn(signal);
    return (res.providers ?? []).map((p) => ({
      ...p,
      problems: p.problems ?? [],
      servers: (p.servers ?? []).map((s) => ({
        ...s,
        sources: s.sources ?? [],
        accounts: (s.accounts ?? []).map((a) => ({ ...a, sources: a.sources ?? [] })),
      })),
    }));
  },
  // Logins change rarely, and discovery runs a CLI per source.
  staleTime: 5 * 60_000,
});

/**
 * Query keys of the settings. Everything stored in the settings database
 * lives under ["settings"], so an import can invalidate it all at once.
 */
export const settingsKeys = {
  all: ["settings"] as const,
  storage: ["settings", "storage"] as const,
  app: ["settings", "app"] as const,
  dashboards: ["settings", "dashboards"] as const,
  dashboard: (id: number) => ["settings", "dashboards", id] as const,
  repos: ["settings", "repos"] as const,
  repo: (key: RepoKey) =>
    ["settings", "repos", key.providerKind.toLowerCase(), key.serverHost.toLowerCase(), key.repoFullPath.toLowerCase()] as const,
  sidebarRepos: ["settings", "sidebar-repos"] as const,
  repoPageChoices: (key: RepoKey) => ["settings", "repo-pages", repoKeyOf(key)] as const,
  splitLayouts: ["settings", "split-layouts"] as const,
  providers: ["settings", "providers"] as const,
};

export const storageInfoQuery = queryOptions({
  queryKey: settingsKeys.storage,
  queryFn: ({ signal }): Promise<StorageInfo> => SettingsService.GetStorageInfo().cancelOn(signal),
  staleTime: Infinity,
});

export const appSettingsQuery = queryOptions({
  queryKey: settingsKeys.app,
  queryFn: async ({ signal }): Promise<AppSettings> => appSettings(await SettingsService.GetAppSettings().cancelOn(signal)),
});

export const dashboardsQuery = queryOptions({
  queryKey: settingsKeys.dashboards,
  queryFn: async ({ signal }): Promise<Dashboard[]> =>
    ((await SettingsService.ListDashboards().cancelOn(signal)) ?? []).map(dashboard),
});

export const dashboardQuery = (id: number) =>
  queryOptions({
    queryKey: settingsKeys.dashboard(id),
    queryFn: async ({ signal }): Promise<Dashboard> => dashboard(await SettingsService.GetDashboard(id).cancelOn(signal)),
  });

export const repoSettingsListQuery = queryOptions({
  queryKey: settingsKeys.repos,
  queryFn: async ({ signal }): Promise<RepoSettings[]> =>
    ((await SettingsService.ListRepoSettings().cancelOn(signal)) ?? []).map(repoSettings),
});

export const repoSettingsQuery = (key: RepoKey) =>
  queryOptions({
    queryKey: settingsKeys.repo(key),
    queryFn: async ({ signal }): Promise<RepoSettings> =>
      repoSettings(await SettingsService.GetRepoSettings(key).cancelOn(signal)),
  });

/**
 * The sidebar's "Repositories" group: every repo a dashboard pins and every
 * repo added directly, once each, sorted by path. The dashboard mutations
 * invalidate it, since pinning changes it.
 */
export const sidebarReposQuery = queryOptions({
  queryKey: settingsKeys.sidebarRepos,
  queryFn: async ({ signal }): Promise<SidebarRepo[]> =>
    ((await SettingsService.ListSidebarRepos().cancelOn(signal)) ?? []).map(sidebarRepo),
});

/** Adds a repo to the sidebar directly, read through the account that found it. */
export const addSidebarRepoMutation = mutationOptions({
  mutationKey: ["settings", "sidebar-repos", "add"],
  mutationFn: async (repo: PinnedRepo): Promise<SidebarRepo> => sidebarRepo(await SettingsService.AddSidebarRepo(repo)),
  onSuccess: async (_r, _vars, _result, { client }) => {
    // A repo that was listed before returns to its split views, whose panes
    // look it up in the sidebar's list.
    await invalidate(client, settingsKeys.sidebarRepos);
    return invalidate(client, settingsKeys.splitLayouts);
  },
});

/**
 * Takes a directly added repo off the sidebar. A page that shows the repo
 * must navigate away first (useRepoMenu does), or its queries refetch a repo
 * that is no longer in the sidebar.
 */
export const removeSidebarRepoMutation = mutationOptions({
  mutationKey: ["settings", "sidebar-repos", "remove"],
  mutationFn: (key: RepoKey): Promise<void> => SettingsService.RemoveSidebarRepo(key),
  onSuccess: async (_r, key, _result, { client }) => {
    // The panes that show the repo close before its data goes.
    await invalidate(client, settingsKeys.splitLayouts);
    client.removeQueries({ queryKey: repoDataKeys.repo(key) });
    return invalidate(client, settingsKeys.sidebarRepos);
  },
});

/** What a repo page opens with: "Reviewing" and its defaults until the page saves a choice. */
export const repoPageChoicesQuery = (key: RepoKey) =>
  queryOptions({
    queryKey: settingsKeys.repoPageChoices(key),
    queryFn: ({ signal }): Promise<RepoPageChoices> => SettingsService.GetRepoView(key).cancelOn(signal),
  });

/**
 * Saves what a repo page opens with, as the page changes it; empty values
 * keep the stored ones, and a new mode brings back the filter, sort and
 * drafts setting it was left with unless they are given too. Every view of the page is
 * rebuilt: those with an override in their key still take the stored
 * choices the override leaves out.
 */
export const saveRepoPageChoicesMutation = mutationOptions({
  mutationKey: ["settings", "repo-pages", "save"],
  mutationFn: ({ key, choices }: { key: RepoKey; choices: RepoViewOptions }): Promise<RepoPageChoices> =>
    SettingsService.SaveRepoView(key, repoViewOptions(choices)),
  onSuccess: (saved, { key }, _result, { client }) => {
    client.setQueryData(settingsKeys.repoPageChoices(key), saved);
    return client.invalidateQueries({ queryKey: repoDataKeys.repo(key), predicate: isViewQuery });
  },
});

/**
 * The panes a main page shows side by side, its own included; empty when it
 * was never split. Go takes deleted dashboards out of every split, and
 * leaves out repos while they are not in the sidebar.
 */
export const splitLayoutQuery = (main: Page) =>
  queryOptions({
    queryKey: [...settingsKeys.splitLayouts, pageKeyOf(main)] as const,
    queryFn: async ({ signal }): Promise<SplitPane[]> => (await SettingsService.GetSplitLayout(main).cancelOn(signal)) ?? [],
    staleTime: Infinity,
  });

/** Saves a main page's panes. The page shows them at once. */
export const saveSplitLayoutMutation = mutationOptions({
  mutationKey: ["settings", "split-layouts", "save"],
  // One after the other, so quick changes are stored in their order.
  scope: { id: "split-layouts" },
  mutationFn: ({ main, panes }: { main: Page; panes: SplitPane[] }): Promise<void> => SettingsService.SaveSplitLayout(main, panes),
  onMutate: ({ main, panes }, { client }) => {
    client.setQueryData(splitLayoutQuery(main).queryKey, panes);
  },
});

/** The provider kinds with a stored row; a kind without one is enabled. */
export const providerSettingsQuery = queryOptions({
  queryKey: settingsKeys.providers,
  queryFn: async ({ signal }): Promise<ProviderSetting[]> => (await SettingsService.ListProviders().cancelOn(signal)) ?? [],
});

/**
 * Mutation options for the settings. Each one invalidates the queries its
 * change affects through the client TanStack Query passes to onSuccess, so a
 * component only needs `useMutation(saveAppSettingsMutation)`.
 */
function invalidate(client: QueryClient, ...keys: readonly (readonly unknown[])[]) {
  return Promise.all(keys.map((queryKey) => client.invalidateQueries({ queryKey })));
}

export const saveAppSettingsMutation = mutationOptions({
  mutationKey: ["settings", "app", "save"],
  mutationFn: async (settings: AppSettings): Promise<AppSettings> =>
    appSettings(await SettingsService.SaveAppSettings(settings)),
  onSuccess: (saved, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.app, saved);
    // The ignore globs and the reading pace feed every dashboard view.
    return invalidateViews(client);
  },
});

export const restoreDefaultIgnoreGlobsMutation = mutationOptions({
  mutationKey: ["settings", "app", "restoreDefaults"],
  mutationFn: async (): Promise<RestoreResult> => {
    const res = await SettingsService.RestoreDefaultIgnoreGlobs();
    return { settings: appSettings(res.settings), added: res.added };
  },
  onSuccess: (res, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.app, res.settings);
    return invalidateViews(client);
  },
});

export const createDashboardMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "create"],
  mutationFn: async (input: DashboardInput): Promise<Dashboard> =>
    dashboard(await SettingsService.CreateDashboard(input)),
  onSuccess: async (_d, _vars, _result, { client }) => {
    await invalidate(client, settingsKeys.dashboards, settingsKeys.sidebarRepos);
    // A repo it pins may return to its split views.
    return invalidate(client, settingsKeys.splitLayouts);
  },
});

export const updateDashboardMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "update"],
  mutationFn: async ({ id, input }: { id: number; input: DashboardInput }): Promise<Dashboard> =>
    dashboard(await SettingsService.UpdateDashboard(id, input)),
  onSuccess: (d, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.dashboard(d.id), d);
    // Its pinned repos or mode may have changed: rebuild its views from the
    // cache and sync it.
    return invalidate(
      client,
      settingsKeys.dashboards,
      settingsKeys.sidebarRepos,
      settingsKeys.splitLayouts,
      dashboardDataKeys.dashboard(d.id),
    );
  },
});

/**
 * Saves the filter, sort and drafts setting a dashboard opens with, as its
 * page changes them; empty values keep the stored ones. The views built with
 * the stored defaults (no override in their key, such as the start screen's)
 * are rebuilt.
 */
export const saveDashboardViewMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "view"],
  mutationFn: async ({ id, view }: { id: number; view: Partial<store.DashboardView> }): Promise<Dashboard> =>
    dashboard(
      await SettingsService.SaveDashboardView(id, {
        defaultFilter: view.defaultFilter ?? domain.Filter.$zero,
        defaultSort: view.defaultSort ?? domain.Sort.$zero,
        showDrafts: view.showDrafts ?? null,
      }),
    ),
  onSuccess: (d, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.dashboard(d.id), d);
    return Promise.all([
      client.invalidateQueries({ queryKey: settingsKeys.dashboards }),
      client.invalidateQueries({
        queryKey: dashboardDataKeys.dashboard(d.id),
        predicate: (q) => isViewQuery(q) && q.queryKey[3] === "" && q.queryKey[4] === "" && q.queryKey[5] === null,
      }),
    ]);
  },
});

/**
 * Deletes a dashboard and drops its query. A page that shows the dashboard
 * must navigate away first (DeleteDashboardDialog does), or its mounted query
 * refetches the deleted id once the query is removed.
 */
export const deleteDashboardMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "delete"],
  mutationFn: (id: number): Promise<void> => SettingsService.DeleteDashboard(id),
  onSuccess: async (_d, id, _result, { client }) => {
    // The panes that show the dashboard close before its data goes.
    await invalidate(client, settingsKeys.splitLayouts);
    client.removeQueries({ queryKey: settingsKeys.dashboard(id) });
    client.removeQueries({ queryKey: dashboardDataKeys.dashboard(id) });
    return invalidate(client, settingsKeys.dashboards, settingsKeys.sidebarRepos);
  },
});

/** Takes every dashboard id once, in the new sidebar order. */
export const reorderDashboardsMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "reorder"],
  mutationFn: async (ids: number[]): Promise<Dashboard[]> =>
    ((await SettingsService.ReorderDashboards(ids)) ?? []).map(dashboard),
  onSuccess: (ds, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.dashboards, ds);
    // A reorder changes every dashboard's position, so the single-dashboard
    // queries get the fresh copies too.
    for (const d of ds) client.setQueryData(settingsKeys.dashboard(d.id), d);
  },
});

export const saveRepoSettingsMutation = mutationOptions({
  mutationKey: ["settings", "repos", "save"],
  mutationFn: async (settings: RepoSettings): Promise<RepoSettings> =>
    repoSettings(await SettingsService.SaveRepoSettings(settings)),
  onSuccess: async (saved, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.repo(saved), saved);
    await invalidateViews(client);
    return invalidate(client, settingsKeys.repos);
  },
});

export const setProviderEnabledMutation = mutationOptions({
  mutationKey: ["settings", "providers", "setEnabled"],
  mutationFn: ({ kind, enabled }: { kind: string; enabled: boolean }): Promise<ProviderSetting> =>
    SettingsService.SetProviderEnabled(kind, enabled),
  onSuccess: async (_p, _vars, _result, { client }) => {
    await invalidate(client, settingsKeys.providers);
    await client.invalidateQueries({ queryKey: providersQuery.queryKey });
  },
});

/** Opens the native save dialog and writes the settings as YAML; `cancelled` when the dialog was closed. */
export const exportSettingsMutation = mutationOptions({
  mutationKey: ["settings", "export"],
  mutationFn: (): Promise<FileResult> => SettingsService.ExportSettings(),
});

/**
 * Opens the native open dialog and replaces every setting with the chosen
 * file. An invalid file changes nothing and rejects with the problems found.
 */
export const importSettingsMutation = mutationOptions({
  mutationKey: ["settings", "import"],
  mutationFn: async (): Promise<ImportResult> => {
    const res = await SettingsService.ImportSettings();
    return { cancelled: res.cancelled, path: res.path, settings: snapshot(res.settings) };
  },
  onSuccess: (res, _vars, _result, { client }) => {
    if (res.cancelled) return;
    return invalidate(client, settingsKeys.all, dashboardDataKeys.all, repoDataKeys.all);
  },
});

/**
 * Empties the cache (stored responses, pull request snapshots, sync times) and
 * leaves the settings alone. Every query is invalidated, so the open views
 * refetch from the forges.
 */
export const clearCacheMutation = mutationOptions({
  mutationKey: ["settings", "cache", "clear"],
  mutationFn: (): Promise<void> => SettingsService.ClearCache(),
  onSuccess: (_d, _vars, _result, { client }) => client.invalidateQueries(),
});

/**
 * Dashboard data: each dashboard's view built in Go from the cached pull
 * requests, and its sync with the forges.
 *
 * A dashboard page uses two queries. The view query reads the cache
 * (DashboardFromCache), so the page renders at once, and is keyed by the
 * page's filter and sort; it never asks a forge, so it stays fresh until a
 * sync or a settings change invalidates it. The sync query (SyncDashboard)
 * asks the forges for what changed. When a sync ends, Go tells every window,
 * and each one rebuilds its views from the updated cache and counts its own
 * sync query as just refreshed (installUpdateListeners), so a page open in
 * two windows syncs once. Its staleTime of a minute and the refetch on focus
 * give "refresh on focus only if older than a minute", and its interval the
 * background refresh while the window is visible. A "Reviewing" dashboard
 * also has the light viewed-state query (RefreshViewed), which runs when the
 * window regains focus.
 */
export type DashboardItem = Omit<core.ItemView, "prs"> & { prs: core.PRView[] };
export type DashboardPR = core.PRView;
export type DashboardView = Omit<core.DashboardView, "items"> & { items: DashboardItem[] };
export type RepoStatus = NonNullable<DashboardDataModel["repos"]>[number];
export type { RepoProblem };
export { RepoProblemKind };
/**
 * A dashboard's view with the state of its pinned repos. Go never sends null
 * for these lists, but the generated types allow null, so dashboardData
 * normalizes them.
 */
export type DashboardData = Omit<DashboardDataModel, "view" | "repos"> & { view: DashboardView; repos: RepoStatus[] };
/** A repo from the repo search, with the account that found it. */
export type Repo = domain.Repo;
/**
 * The page's filter, sort and drafts toggle; left out, they take the
 * dashboard's defaults.
 */
export type ViewOptions = { filter?: domain.Filter; sort?: domain.Sort; drafts?: boolean };
/** The figures of the view model, re-exported for the dashboard components. */
export type ReviewTotals = core.ReviewTotals;
export type ReadinessCheck = core.ReadinessCheck;
export type ApprovalStatus = core.ApprovalStatus;
export type ThreadView = core.ThreadView;
export type ReviewingHeader = core.ReviewingHeader;
export type MyPRsHeader = core.MyPRsHeader;

function dashboardData(d: DashboardDataModel): DashboardData {
  return {
    ...d,
    repos: d.repos ?? [],
    view: { ...d.view, items: (d.view.items ?? []).map((it) => ({ ...it, prs: it.prs ?? [] })) },
  };
}

function viewOptions(o: ViewOptions): DashboardViewOptions {
  return { filter: o.filter ?? domain.Filter.$zero, sort: o.sort ?? domain.Sort.$zero, showDrafts: o.drafts ?? null };
}

export const dashboardDataKeys = {
  all: ["dashboard-data"] as const,
  dashboard: (id: number) => ["dashboard-data", id] as const,
  view: (id: number, o: ViewOptions) =>
    ["dashboard-data", id, "view", o.filter ?? "", o.sort ?? "", o.drafts ?? null] as const,
  sync: (id: number) => ["dashboard-data", id, "sync"] as const,
  viewed: (id: number) => ["dashboard-data", id, "viewed"] as const,
};

/** Whether a query builds a view of a dashboard or a repo page from the cache. */
function isViewQuery(q: { queryKey: readonly unknown[] }): boolean {
  return (q.queryKey[0] === dashboardDataKeys.all[0] || q.queryKey[0] === repoDataKeys.all[0]) && q.queryKey[2] === "view";
}

/**
 * Rebuilds every view of a dashboard or repo page from the cache, after a
 * settings change that feeds them all. Only the open views refetch now; the
 * others do when they open again.
 */
function invalidateViews(client: QueryClient): Promise<void> {
  return client.invalidateQueries({ predicate: isViewQuery });
}

/** The repo keys a cached view of a dashboard or repo page lists. */
function viewRepoKeys(q: { state: { data: unknown } }): string[] {
  return ((q.state.data as { repos?: RepoStatus[] } | undefined)?.repos ?? []).map((r) => r.key);
}

/**
 * Rebuilds the views after a sync or a "Viewed" refresh of one dashboard or
 * repo page (target, its query key prefix): its own views, and every other
 * view that lists one of the repos it brought up to date (repoKeys), since
 * dashboards and repo pages share the cache.
 */
function invalidateSyncedViews(client: QueryClient, target: readonly unknown[], repoKeys: string[]): Promise<void> {
  const isOwn = (q: { queryKey: readonly unknown[] }) => target.every((part, i) => q.queryKey[i] === part);
  const synced = new Set(repoKeys);
  return client.invalidateQueries({
    predicate: (q) =>
      (isViewQuery(q) && (isOwn(q) || viewRepoKeys(q).some((k) => synced.has(k)))) ||
      // A pull request's details belong to the state just synced. Only open
      // ones load again now. The author and repo cards keep their own time.
      (q.queryKey[0] === detailKeys.all[0] && typeof q.queryKey[2] === "number" && synced.has(String(q.queryKey[1]))),
  });
}

/** A dashboard's view from the cache, without asking any forge. */
export const dashboardViewQuery = (id: number, o: ViewOptions) =>
  queryOptions({
    queryKey: dashboardDataKeys.view(id, o),
    queryFn: async ({ signal }): Promise<DashboardData> =>
      dashboardData(await DashboardService.DashboardFromCache(id, viewOptions(o)).cancelOn(signal)),
    // Only a sync or a settings change makes it stale, and both invalidate it.
    staleTime: Infinity,
  });

/**
 * Syncs a dashboard with the forges; the views are rebuilt when Go reports
 * its end. refreshMinutes is the background interval from the app settings;
 * offsetMs spreads the dashboards' refreshes so they do not run in lockstep.
 * The interval runs while the window is visible (`visible`, from
 * useDocumentVisible), focused or not, so a dashboard next to a browser
 * stays current; TanStack's own background check would stop it on every
 * blur, because the window's focus listener reports blur as unfocused.
 * syncedAt is the view's last sync (undefined until the view is read), so a
 * new window does not sync again what another one just synced.
 */
export const dashboardSyncQuery = (
  id: number,
  refreshMinutes: number,
  offsetMs: number,
  visible: boolean,
  syncedAt: string | null | undefined,
) =>
  queryOptions({
    queryKey: dashboardDataKeys.sync(id),
    queryFn: async ({ signal }): Promise<null> => {
      await DashboardService.SyncDashboard(id, false).cancelOn(signal);
      return null;
    },
    ...syncOptions(refreshMinutes, offsetMs, visible, syncedAt),
  });

function syncOptions(refreshMinutes: number, offsetMs: number, visible: boolean, syncedAt: string | null | undefined) {
  return {
    initialData: syncedAt === undefined ? undefined : null,
    initialDataUpdatedAt: syncedAt ? Date.parse(syncedAt) : 0,
    staleTime: 60_000,
    refetchInterval: visible ? refreshMinutes * 60_000 + offsetMs : (false as const),
    refetchIntervalInBackground: true,
  };
}

/**
 * A refresh the user asked for (the refresh button, Ctrl+R): Go revalidates
 * what the forges marked fresh and, on a "Reviewing" dashboard, refetches the
 * files' "Viewed" states. When an automatic sync of the dashboard is running,
 * Go runs this one right after it, so the two never overlap.
 */
export async function refreshDashboard(id: number): Promise<void> {
  await DashboardService.SyncDashboard(id, true);
}

/**
 * Fetches the files' "Viewed" states of a "Reviewing" dashboard's pull
 * requests, which a sync's change detection cannot see, when the window
 * regains focus (and its last fetch is older than a minute), so ticks made in
 * the browser show up on return. It does not run when the page mounts or on
 * the interval; a manual refresh fetches them as part of its sync.
 */
export const dashboardViewedQuery = (id: number) =>
  queryOptions({
    queryKey: dashboardDataKeys.viewed(id),
    queryFn: async ({ signal }): Promise<null> => {
      await DashboardService.RefreshViewed(id).cancelOn(signal);
      return null;
    },
    initialData: null,
    initialDataUpdatedAt: 0,
    refetchOnMount: false,
    refetchOnWindowFocus: true,
  });

/**
 * Repo pages: one repo's view, built in Go through the same core as a
 * dashboard's, with the page's stored choices (repoPageChoicesQuery) in
 * place of a dashboard's defaults, and its sync. They work like the
 * dashboard queries: the view reads the cache, the sync asks the forges, and
 * a "Reviewing" page refreshes the "Viewed" states on focus. Go never syncs
 * a repo for a repo page and a dashboard at the same time.
 */
export type RepoPageData = Omit<RepoPageDataModel, "view" | "repos"> & { view: DashboardView; repos: RepoStatus[] };
/** The page's mode, filter, sort and drafts toggle; left out, they take the stored choices. */
export type RepoViewOptions = ViewOptions & { mode?: domain.DashboardMode };

function repoViewOptions(o: RepoViewOptions): RepoViewOptionsModel {
  return { mode: o.mode ?? domain.DashboardMode.$zero, ...viewOptions(o) };
}

export const repoDataKeys = {
  all: ["repo-data"] as const,
  repo: (key: RepoKey) => ["repo-data", repoKeyOf(key)] as const,
  view: (key: RepoKey, o: RepoViewOptions) =>
    ["repo-data", repoKeyOf(key), "view", o.mode ?? "", o.filter ?? "", o.sort ?? "", o.drafts ?? null] as const,
  sync: (key: RepoKey) => ["repo-data", repoKeyOf(key), "sync"] as const,
  viewed: (key: RepoKey) => ["repo-data", repoKeyOf(key), "viewed"] as const,
};

/** A repo page's view from the cache, without asking any forge. */
export const repoPageViewQuery = (key: RepoKey, o: RepoViewOptions) =>
  queryOptions({
    queryKey: repoDataKeys.view(key, o),
    queryFn: async ({ signal }): Promise<RepoPageData> => {
      const d = await DashboardService.RepoFromCache(key, repoViewOptions(o)).cancelOn(signal);
      return {
        ...d,
        repos: d.repos ?? [],
        view: { ...d.view, items: (d.view.items ?? []).map((it) => ({ ...it, prs: it.prs ?? [] })) },
      };
    },
    staleTime: Infinity,
  });

/** Syncs a repo page's repo with the forge, as dashboardSyncQuery does for a dashboard. */
export const repoPageSyncQuery = (
  key: RepoKey,
  refreshMinutes: number,
  offsetMs: number,
  visible: boolean,
  syncedAt: string | null | undefined,
) =>
  queryOptions({
    queryKey: repoDataKeys.sync(key),
    queryFn: async ({ signal }): Promise<null> => {
      await DashboardService.SyncRepo(key, false).cancelOn(signal);
      return null;
    },
    ...syncOptions(refreshMinutes, offsetMs, visible, syncedAt),
  });

/** A refresh of a repo page the user asked for, as refreshDashboard. */
export async function refreshRepoPage(key: RepoKey): Promise<void> {
  await DashboardService.SyncRepo(key, true);
}

/**
 * Fetches the "Viewed" states of a repo page in "Reviewing" mode (its
 * stored mode) when the window regains focus, as dashboardViewedQuery.
 */
export const repoPageViewedQuery = (key: RepoKey) =>
  queryOptions({
    queryKey: repoDataKeys.viewed(key),
    queryFn: async ({ signal }): Promise<null> => {
      await DashboardService.RefreshRepoViewed(key).cancelOn(signal);
      return null;
    },
    initialData: null,
    initialDataUpdatedAt: 0,
    refetchOnMount: false,
    refetchOnWindowFocus: true,
  });

/**
 * Refreshes everything the open page shows: a manual sync of every
 * dashboard and repo page on it, and a refetch of the other active queries.
 */
export async function refreshActive(client: QueryClient): Promise<void> {
  const active = client
    .getQueryCache()
    .getAll()
    .filter((q) => q.isActive() && q.queryKey[2] === "sync");
  const syncs = active.flatMap((q) => {
    if (q.queryKey[0] === dashboardDataKeys.all[0]) return [refreshDashboard(q.queryKey[1] as number)];
    const key = q.queryKey[0] === repoDataKeys.all[0] ? parseRepoKey(String(q.queryKey[1])) : null;
    return key ? [refreshRepoPage(key)] : [];
  });
  await Promise.allSettled([
    ...syncs,
    client.refetchQueries({
      type: "active",
      predicate: (q) => q.queryKey[0] !== dashboardDataKeys.all[0] && q.queryKey[0] !== repoDataKeys.all[0],
    }),
  ]);
}

/**
 * Searches the repos an account can read, for the repo picker. An empty query
 * lists the account's own repos, most recently active first.
 */
export const repoSearchQuery = (account: Account, query: string) =>
  queryOptions({
    queryKey: ["repo-search", account.provider, account.host, account.login, query],
    queryFn: async ({ signal }): Promise<Repo[]> =>
      (await DashboardService.SearchRepos(account as domain.Account, query).cancelOn(signal)) ?? [],
    staleTime: 5 * 60_000,
  });

export type { MarkViewedProgress, MarkViewedRequest };
export type MarkViewedResult = Omit<MarkViewedResultModel, "failures"> & { failures: MarkViewedFailure[] };

/**
 * Marks the files that count as viewed without being so as viewed on the
 * forge, for servers with the markViewed capability, then rebuilds the views
 * that list the repo. Go reads the pull requests' files again before it
 * returns. Files the forge refused are in the result.
 */
export const markViewedMutation = mutationOptions({
  mutationKey: ["mark-viewed"],
  mutationFn: async (req: MarkViewedRequest): Promise<MarkViewedResult> => {
    const res = await DashboardService.MarkFilesViewed(req);
    return { ...res, failures: res.failures ?? [] };
  },
  onSuccess: (_res, req, _result, { client }) =>
    invalidateSyncedViews(client, repoDataKeys.repo(req.repo), [repoKeyOf(req.repo)]),
});

/**
 * The details behind a row's figures. Each query runs only while its popover
 * or sheet is open. Go retries transient failures itself and holds requests
 * back when the rate limit is low, so a failed one is shown rather than
 * retried here.
 */
export type { PullRequestKey };
export type FileView = core.FileView;
export type PullRequestFiles = Omit<PullRequestFilesModel, "files" | "wholeFiles"> & { files: FileView[]; wholeFiles: string[] };

export const detailKeys = {
  all: ["pr-details"] as const,
  of: (t: PullRequestKey, kind: string, ...rest: unknown[]) =>
    ["pr-details", repoKeyOf(t.repo), t.number, kind, ...rest] as const,
};

function pullRequestFiles(f: PullRequestFilesModel): PullRequestFiles {
  return { ...f, files: f.files ?? [], wholeFiles: f.wholeFiles ?? [] };
}

export type ApprovalRules = { rules: domain.ApprovalRule[]; conditions: domain.ApprovalCondition[] };
export type Job = domain.Job;
export type Discussion = domain.Discussion;
export type Commit = domain.Commit;
export type Activity = Omit<domain.Activity, "events" | "labels"> & { events: domain.ActivityEvent[]; labels: string[] };
export type AuthorCard = Omit<AuthorCardModel, "openPrs"> & { openPrs: string[] };
export type CheckRuns = Omit<domain.CheckRuns, "runs"> & { runs: domain.CheckRun[] };

/** The changed files of a pull request, from Go's cache. */
export const pullRequestFilesQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "files", t.dashboardId),
    queryFn: async ({ signal }) => pullRequestFiles(await DashboardService.GetPullRequestFiles(t).cancelOn(signal)),
    // Settings change how the files count, and reading them again is free.
    staleTime: 0,
    retry: false,
  });

/** The files changed since your last review of a pull request: one comparison by the forge. */
export const filesSinceReviewQuery = (t: PullRequestKey, pr: DashboardPR) =>
  queryOptions({
    queryKey: detailKeys.of(t, "files-since-review", t.dashboardId, pr.review?.lastReview?.changesSinceUrl),
    queryFn: async ({ signal }) => pullRequestFiles(await DashboardService.GetFilesSinceReview(t).cancelOn(signal)),
    retry: false,
  });

/** The approval rules of a pull request: one request. */
export const approvalRulesQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "approval-rules"),
    queryFn: async ({ signal }): Promise<ApprovalRules> => {
      const r = await DashboardService.GetApprovalRules(t).cancelOn(signal);
      return { rules: r.rules ?? [], conditions: r.conditions ?? [] };
    },
    retry: false,
  });

/** The runs and jobs behind a pull request's check status: one request. */
export const checksQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "checks"),
    queryFn: async ({ signal }): Promise<CheckRuns> => {
      const c = await DashboardService.GetChecks(t).cancelOn(signal);
      return { ...c, runs: c.runs ?? [] };
    },
    // Jobs move quickly while they run.
    staleTime: 10_000,
    retry: false,
  });

/** The review threads of a pull request with their comments: usually one request. */
export const discussionsQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "discussions"),
    queryFn: async ({ signal }) => (await DashboardService.GetDiscussions(t).cancelOn(signal)) ?? [],
    retry: false,
  });

/** An author's name, avatar and open pull requests in the repo: one request for all their pull requests there. */
export const authorCardQuery = (t: PullRequestKey, author: string) =>
  queryOptions({
    queryKey: ["pr-details", repoKeyOf(t.repo), "author", author] as const,
    queryFn: async ({ signal }): Promise<AuthorCard> => {
      const a = await DashboardService.GetAuthorCard(t).cancelOn(signal);
      return { ...a, openPrs: a.openPrs ?? [] };
    },
    staleTime: 10 * 60_000,
    retry: false,
  });

/** A repo's description, default branch and number of open pull requests: one request per repo. */
export const repoCardQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: ["pr-details", repoKeyOf(t.repo), "repo"] as const,
    queryFn: ({ signal }) => DashboardService.GetRepoCard(t).cancelOn(signal),
    staleTime: 10 * 60_000,
    retry: false,
  });

/** The latest commits of a pull request's branches and how far apart they are: one request, two on GitLab. */
export const branchesQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "branches"),
    queryFn: ({ signal }) => DashboardService.GetBranches(t).cancelOn(signal),
    retry: false,
  });

/** What happened lately on a pull request, with its labels and milestone: one request. */
export const activityQuery = (t: PullRequestKey) =>
  queryOptions({
    queryKey: detailKeys.of(t, "activity"),
    queryFn: async ({ signal }): Promise<Activity> => {
      const a = await DashboardService.GetActivity(t).cancelOn(signal);
      return { ...a, events: a.events ?? [], labels: a.labels ?? [] };
    },
    retry: false,
  });

/** Opens a link in the system's browser. */
export function openInBrowser(url: string): Promise<void> {
  return Browser.OpenURL(url);
}

/**
 * The sync layer's events. Go publishes them as they happen; these functions
 * subscribe and return the function that unsubscribes. The rate-limit status
 * Go already has when a window opens comes from fetchRateLimits.
 */
export function onSyncStatus(callback: (event: SyncStatusEvent) => void): () => void {
  return Events.On(GreenlightSyncStatus, (event) => callback(event.data));
}

export function onMarkViewed(callback: (progress: MarkViewedProgress) => void): () => void {
  return Events.On(GreenlightMarkViewed, (event) => callback(event.data));
}

export function onRateLimit(callback: (status: RateLimitStatus) => void): () => void {
  return Events.On(GreenlightRateLimit, (event) => callback(rateLimitStatus(event.data)));
}

/** The latest rate-limit status of every host Go has talked to, by host. */
export async function fetchRateLimits(): Promise<RateLimitStatus[]> {
  return ((await SyncService.RateLimits()) ?? []).map(rateLimitStatus);
}

/**
 * Keeps this window's cache in step with what Go fetched, for whichever
 * window: when a sync or a "Viewed" refresh of a dashboard or repo page ends,
 * its query counts as just refreshed, which also restarts its interval, and
 * the views that list its repos are rebuilt.
 */
export function installUpdateListeners(client: QueryClient): () => void {
  const updated = (kind: "sync" | "viewed", e: { dashboardId: number; repoKey: string; repoKeys: string[] | null }) => {
    if (!e.repoKeys) return;
    const target = e.repoKey ? [...repoDataKeys.all, e.repoKey] : dashboardDataKeys.dashboard(e.dashboardId);
    client.setQueryData([...target, kind], null);
    void invalidateSyncedViews(client, target, e.repoKeys);
  };
  const offs = [
    Events.On(GreenlightSyncStatus, (event) => updated("sync", event.data)),
    Events.On(GreenlightViewedRefreshed, (event) => updated("viewed", event.data)),
  ];
  return () => {
    for (const off of offs) off();
  };
}

/**
 * Changes made in one window reach the others as the mutation itself: each
 * one runs the mutation's own cache updates (its onMutate and onSuccess) as
 * if it had made the change.
 */
const sharedMutations = [
  addSidebarRepoMutation,
  removeSidebarRepoMutation,
  saveRepoPageChoicesMutation,
  saveSplitLayoutMutation,
  saveAppSettingsMutation,
  restoreDefaultIgnoreGlobsMutation,
  createDashboardMutation,
  updateDashboardMutation,
  saveDashboardViewMutation,
  deleteDashboardMutation,
  reorderDashboardsMutation,
  saveRepoSettingsMutation,
  setProviderEnabledMutation,
  importSettingsMutation,
  clearCacheMutation,
  markViewedMutation,
] as unknown as MutationOptions<unknown, Error, unknown>[];

/** The mutations after which a page may no longer exist. */
const removingMutations: unknown[] = [removeSidebarRepoMutation, deleteDashboardMutation, importSettingsMutation];

const sharedMutation = (key: readonly unknown[]) =>
  sharedMutations.find((m) => m.mutationKey && hashKey(m.mutationKey) === hashKey(key));

/** Tells this window's mutations from the others'; not a UUID, which a browser only makes on a secure origin. */
const windowId = String(Math.random());

/**
 * Tells the other windows about a mutation that succeeded in this one. It
 * resolves once Go has it, so mutations that run one after the other arrive
 * in that order.
 */
export async function shareMutation(key: readonly unknown[] | undefined, variables: unknown, data: unknown): Promise<void> {
  if (!key || !sharedMutation(key)) return;
  // Outside the app (a plain browser) there are no other windows.
  await Events.Emit(GreenlightMutation, { source: windowId, key: key as string[], variables, data }).catch(() => {});
}

/**
 * Applies the mutations of the other windows to this one's cache. After one
 * that may have removed the shown page, leaveGonePage runs first, so that
 * page does not ask for data that no longer exists.
 */
export function onSharedMutation(client: QueryClient, leaveGonePage: () => Promise<void>): () => void {
  return Events.On(GreenlightMutation, async ({ data: event }) => {
    const mutation = event.source === windowId ? undefined : sharedMutation(event.key ?? []);
    if (!mutation) return;
    const context = { client, meta: undefined };
    if (removingMutations.includes(mutation)) await leaveGonePage();
    await mutation.onMutate?.(event.variables, context);
    await mutation.onSuccess?.(event.data, event.variables, undefined, context);
  });
}

/** Asks Go whether a page still exists: the dashboard, or the repo in the sidebar. */
export async function pageExists(client: QueryClient, { dashboardId, repo }: Page): Promise<boolean> {
  if (!repo) return (await client.fetchQuery({ ...dashboardsQuery, staleTime: 0 })).some((d) => d.id === dashboardId);
  const listed = await client.fetchQuery({ ...sidebarReposQuery, staleTime: 0 });
  return listed.some((r) => repoKeyOf(r.repo) === repoKeyOf(repo));
}

/**
 * The desktop shell: the platform, the window's caption buttons, the taskbar
 * badge and the native context menus.
 */

/**
 * The platform the app runs on. "browser" means the frontend runs without the
 * Go side, for example in a plain browser against the Vite dev server.
 */
export type Platform = "windows" | "mac" | "linux" | "browser";

export function platform(): Platform {
  if (System.IsWindows()) return "windows";
  if (System.IsMac()) return "mac";
  if (System.IsLinux()) return "linux";
  return "browser";
}

/**
 * Go injects the platform once the page has loaded, after the app's modules
 * ran, and announces it with Wails' "wails:runtime-config-ready" event. This
 * calls back then; it returns the function that unsubscribes.
 */
export function onPlatformKnown(callback: () => void): () => void {
  window.addEventListener("wails:runtime-config-ready", callback);
  return () => window.removeEventListener("wails:runtime-config-ready", callback);
}

export const windowControls = {
  minimise: (): Promise<void> => Window.Minimise(),
  toggleMaximise: (): Promise<void> => Window.ToggleMaximise(),
  /** Closing hides the main window to the tray, whose menu quits the app; any other window really closes. */
  close: (): Promise<void> => Window.Close(),
  isMaximised: (): Promise<boolean> => Window.IsMaximised(),
};

/**
 * Calls back with the window's maximised state whenever it changes (also
 * through snapping, double-clicking the title bar or a keyboard shortcut).
 * Returns the function that unsubscribes.
 */
export function onMaximisedChange(callback: (maximised: boolean) => void): () => void {
  const types = Events.Types.Common;
  const update = () => {
    Window.IsMaximised()
      .then(callback)
      .catch(() => {});
  };
  const offs = [types.WindowMaximise, types.WindowUnMaximise, types.WindowRestore, types.WindowDidResize].map((t) =>
    Events.On(t, update),
  );
  update();
  return () => {
    for (const off of offs) off();
  };
}

/**
 * Whether the window has a translucent backdrop the page can show through
 * (Mica on Windows 11, macOS). False without the Go side.
 */
export function backdropSupported(): Promise<boolean> {
  return ShellService.BackdropSupported().catch(() => false);
}

/** Whether pages can open in windows of their own; false in a server build, which runs in a browser. */
export const supportsWindowsQuery = queryOptions({
  queryKey: ["supports-windows"],
  queryFn: ({ signal }): Promise<boolean> => ShellService.SupportsWindows().cancelOn(signal),
  staleTime: Infinity,
});

/** Opens a page in a window of its own, or focuses the other window that shows it. */
export function openWindow(page: Page): Promise<void> {
  return ShellService.OpenWindow(page);
}

/**
 * Tells Go which page this window shows (null on the start page and in the
 * settings) and its title in the taskbar. A window beside the main one opens
 * on that page again after a restart; for the main one it does nothing.
 */
export function showPage(page: Page | null, title: string): Promise<void> {
  return ShellService.ShowPage(page, title);
}

/**
 * Shows a count on the taskbar button (Windows) or dock icon (macOS); 0
 * removes it. Go ignores it from any window but the main one.
 */
export function setBadgeCount(count: number): Promise<void> {
  return ShellService.SetBadgeCount(count);
}

/** Ends the app, unlike closing the window, which hides it to the tray. */
export function quitApp(): Promise<void> {
  return ShellService.Quit();
}

/**
 * Whether the app starts at login, read from the operating system;
 * `supported` is false where it cannot, such as a server build, and
 * `disabledBySystem` is true when the user turned it off in Windows' own
 * startup settings. It is read again whenever the window gets the focus,
 * because those settings change outside the app.
 */
export const autostartQuery = queryOptions({
  queryKey: ["autostart"],
  queryFn: ({ signal }): Promise<AutostartState> => ShellService.GetAutostart().cancelOn(signal),
  staleTime: 0,
});

export const setAutostartMutation = mutationOptions({
  mutationKey: ["autostart", "set"],
  mutationFn: (enabled: boolean): Promise<AutostartState> => ShellService.SetAutostart(enabled),
  onSuccess: (state, _enabled, _result, { client }) => client.setQueryData(autostartQuery.queryKey, state),
});

/**
 * The native context menus Go registers (see shell_service.go): a
 * dashboard's, a repo's in the sidebar, and a repo's that can be removed
 * from the sidebar (added directly and pinned nowhere).
 */
export type NativeMenu = "dashboard" | "repo" | "repo-removable";

/**
 * The style that attaches a native context menu to an element: Wails reads
 * the --custom-contextmenu CSS properties on right click and hands `data` to
 * the menu's handlers in Go.
 */
export function nativeContextMenu(menu: NativeMenu, data: string | number): CSSProperties {
  // A string goes in quotes, so a repo parameter's colon and slashes stay
  // one CSS value; Go drops the quotes.
  const value = typeof data === "string" ? JSON.stringify(data) : String(data);
  return { "--custom-contextmenu": menu, "--custom-contextmenu-data": value } as CSSProperties;
}

/** An entry picked in a dashboard's native context menu: "open", "split", "window", "edit", "duplicate" or "delete". */
export type { DashboardMenuEvent };

export function onDashboardMenu(callback: (event: DashboardMenuEvent) => void): () => void {
  return Events.On(GreenlightDashboardMenu, (event) => callback(event.data));
}

/**
 * An entry picked in a repo's native context menu: "open", "split", "window", "settings" or
 * "remove"; `repo` is the repo's page parameter (repoParamOf).
 */
export type { RepoMenuEvent };

export function onRepoMenu(callback: (event: RepoMenuEvent) => void): () => void {
  return Events.On(GreenlightRepoMenu, (event) => callback(event.data));
}

/**
 * Wails v3 rejects binding promises with an Error whose message is the Go
 * error's text; anything else is normalized defensively.
 */
export function errorMessage(error: unknown): string {
  // The message is empty when the runtime got no answer from Go at all, for
  // example when the frontend runs in a plain browser without the app.
  if (error instanceof Error) return error.message || "Unknown error";
  if (typeof error === "string") return error;
  return "Unknown error";
}
