import { mutationOptions, type QueryClient, queryOptions } from "@tanstack/react-query";
import { Browser, Events, System, Window } from "@wailsio/runtime";
import type { CSSProperties } from "react";
import { GreenlightDashboardMenu, GreenlightRateLimit, GreenlightSyncStatus } from "../../bindings/events";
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
  DashboardData as DashboardDataModel,
  DashboardSync as DashboardSyncModel,
  DashboardMenuEvent,
  DashboardViewOptions,
  FileResult,
  RepoProblem,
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
export type AppSettings = Omit<store.AppSettings, "ignoreGlobs"> & { ignoreGlobs: string[] };
/** The colour theme: system (the default), light or dark. */
export type Theme = store.Theme;
export type PinnedRepo = store.PinnedRepo;
export type Dashboard = Omit<store.Dashboard, "repos" | "excludedAuthors"> & {
  repos: PinnedRepo[];
  excludedAuthors: string[];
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
export type RepoSettings = Omit<store.RepoSettings, "ignoreGlobs"> & { ignoreGlobs: string[] };
export type StoredServer = store.Server;
export type SettingsSnapshot = Omit<store.Snapshot, "settings" | "providers" | "servers" | "dashboards" | "repos"> & {
  settings: AppSettings;
  providers: ProviderSetting[];
  servers: StoredServer[];
  dashboards: Dashboard[];
  repos: RepoSettings[];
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

function appSettings(s: store.AppSettings): AppSettings {
  return { ...s, ignoreGlobs: s.ignoreGlobs ?? [] };
}

function dashboard(d: store.Dashboard): Dashboard {
  return { ...d, repos: d.repos ?? [], excludedAuthors: d.excludedAuthors ?? [] };
}

function repoSettings(r: store.RepoSettings): RepoSettings {
  return { ...r, ignoreGlobs: r.ignoreGlobs ?? [] };
}

function snapshot(s: store.Snapshot): SettingsSnapshot {
  return {
    ...s,
    settings: appSettings(s.settings),
    providers: s.providers ?? [],
    servers: s.servers ?? [],
    dashboards: (s.dashboards ?? []).map(dashboard),
    repos: (s.repos ?? []).map(repoSettings),
  };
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
    return client.invalidateQueries({ queryKey: dashboardDataKeys.all, predicate: isViewQuery });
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
    return client.invalidateQueries({ queryKey: dashboardDataKeys.all, predicate: isViewQuery });
  },
});

export const createDashboardMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "create"],
  mutationFn: async (input: DashboardInput): Promise<Dashboard> =>
    dashboard(await SettingsService.CreateDashboard(input)),
  onSuccess: (_d, _vars, _result, { client }) => invalidate(client, settingsKeys.dashboards),
});

export const updateDashboardMutation = mutationOptions({
  mutationKey: ["settings", "dashboards", "update"],
  mutationFn: async ({ id, input }: { id: number; input: DashboardInput }): Promise<Dashboard> =>
    dashboard(await SettingsService.UpdateDashboard(id, input)),
  onSuccess: (d, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.dashboard(d.id), d);
    // Its pinned repos or mode may have changed: rebuild its views from the
    // cache and sync it.
    return invalidate(client, settingsKeys.dashboards, dashboardDataKeys.dashboard(d.id));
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
  onSuccess: (_d, id, _result, { client }) => {
    client.removeQueries({ queryKey: settingsKeys.dashboard(id) });
    client.removeQueries({ queryKey: dashboardDataKeys.dashboard(id) });
    return invalidate(client, settingsKeys.dashboards);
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
    await client.invalidateQueries({ queryKey: dashboardDataKeys.all, predicate: isViewQuery });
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
    return invalidate(client, settingsKeys.all, dashboardDataKeys.all);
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
 * asks the forges for what changed; when it ends, it invalidates the
 * dashboard's view queries, which rebuild from the updated cache. Its
 * staleTime of a minute and the refetch on focus give "refresh on focus only
 * if older than a minute", and its interval the background refresh while the
 * window is visible. A "Reviewing" dashboard also has the light viewed-state
 * query (RefreshViewed), which runs when the window regains focus.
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

function isViewQuery(q: { queryKey: readonly unknown[] }): boolean {
  return q.queryKey[0] === dashboardDataKeys.all[0] && q.queryKey[2] === "view";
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
 * Syncs a dashboard with the forges, then rebuilds its views from the cache.
 * refreshMinutes is the background interval from the app settings; offsetMs
 * spreads the dashboards' refreshes so they do not run in lockstep. The
 * interval runs while the window is visible (`visible`, from
 * useDocumentVisible), focused or not, so a dashboard next to a browser
 * stays current; TanStack's own background check would stop it on every
 * blur, because the window's focus listener reports blur as unfocused.
 */
export const dashboardSyncQuery = (id: number, refreshMinutes: number, offsetMs: number, visible: boolean) =>
  queryOptions({
    queryKey: dashboardDataKeys.sync(id),
    queryFn: ({ signal, client }) => syncDashboard(client, id, false, signal),
    staleTime: 60_000,
    refetchInterval: visible ? refreshMinutes * 60_000 + offsetMs : false,
    refetchIntervalInBackground: true,
  });

/** The state of a dashboard's pinned repos after a sync; the view comes from dashboardViewQuery. */
export type DashboardSync = Omit<DashboardSyncModel, "repos"> & { repos: RepoStatus[] };

async function syncDashboard(client: QueryClient, id: number, manual: boolean, signal?: AbortSignal): Promise<DashboardSync> {
  const call = DashboardService.SyncDashboard(id, manual);
  const res = await (signal ? call.cancelOn(signal) : call);
  await client.invalidateQueries({ queryKey: dashboardDataKeys.dashboard(id), predicate: isViewQuery });
  return { ...res, repos: res.repos ?? [] };
}

/**
 * A refresh the user asked for (the refresh button, Ctrl+R): Go revalidates
 * what the forges marked fresh and, on a "Reviewing" dashboard, refetches the
 * files' "Viewed" states. When an automatic sync of the dashboard is running,
 * Go runs this one right after it, so the two never overlap.
 */
export async function refreshDashboard(client: QueryClient, id: number): Promise<DashboardSync> {
  const data = await syncDashboard(client, id, true);
  client.setQueryData(dashboardDataKeys.sync(id), data);
  return data;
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
    queryFn: async ({ signal, client }): Promise<null> => {
      await DashboardService.RefreshViewed(id).cancelOn(signal);
      await client.invalidateQueries({ queryKey: dashboardDataKeys.dashboard(id), predicate: isViewQuery });
      return null;
    },
    initialData: null,
    initialDataUpdatedAt: 0,
    refetchOnMount: false,
    refetchOnWindowFocus: true,
  });

/**
 * Refreshes everything the open page shows: a manual sync of every dashboard
 * on it, and a refetch of the other active queries.
 */
export async function refreshActive(client: QueryClient): Promise<void> {
  const syncs = client
    .getQueryCache()
    .findAll({ queryKey: dashboardDataKeys.all, type: "active" })
    .filter((q) => q.queryKey[2] === "sync");
  await Promise.allSettled([
    ...syncs.map((q) => refreshDashboard(client, q.queryKey[1] as number)),
    client.refetchQueries({ type: "active", predicate: (q) => q.queryKey[0] !== dashboardDataKeys.all[0] }),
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

export function onRateLimit(callback: (status: RateLimitStatus) => void): () => void {
  return Events.On(GreenlightRateLimit, (event) => callback(rateLimitStatus(event.data)));
}

/** The latest rate-limit status of every host Go has talked to, by host. */
export async function fetchRateLimits(): Promise<RateLimitStatus[]> {
  return ((await SyncService.RateLimits()) ?? []).map(rateLimitStatus);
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
  /** Closing hides the window to the tray; the tray menu quits the app. */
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

/** Shows a count on the taskbar button (Windows) or dock icon (macOS); 0 removes it. */
export function setBadgeCount(count: number): Promise<void> {
  return ShellService.SetBadgeCount(count);
}

/** The native context menus Go registers (see shell_service.go). */
export type NativeMenu = "dashboard";

/**
 * The style that attaches a native context menu to an element: Wails reads
 * the --custom-contextmenu CSS properties on right click and hands `data` to
 * the menu's handlers in Go.
 */
export function nativeContextMenu(menu: NativeMenu, data: string | number): CSSProperties {
  return { "--custom-contextmenu": menu, "--custom-contextmenu-data": String(data) } as CSSProperties;
}

/** An entry picked in a dashboard's native context menu: "open" or "delete". */
export type { DashboardMenuEvent };

export function onDashboardMenu(callback: (event: DashboardMenuEvent) => void): () => void {
  return Events.On(GreenlightDashboardMenu, (event) => callback(event.data));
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
