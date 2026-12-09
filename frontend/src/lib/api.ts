import { mutationOptions, type QueryClient, queryOptions } from "@tanstack/react-query";
import { Events, System, Window } from "@wailsio/runtime";
import type { CSSProperties } from "react";
import { GreenlightDashboardMenu, GreenlightRateLimit, GreenlightSyncStatus } from "../../bindings/events";
import {
  AccountService,
  SettingsService,
  ShellService,
  SyncService,
  SyncState,
} from "../../bindings/github.com/Dan6erbond/greenlight";
import type {
  DashboardMenuEvent,
  FileResult,
  StorageInfo,
  SyncStatusEvent,
} from "../../bindings/github.com/Dan6erbond/greenlight";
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
export { domain, store };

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
 * The sorts of a dashboard view, mirroring domain.Sort in
 * internal/domain/enums.go. Wails v3 now generates domain.Sort as well (the
 * dashboards carry a default sort), but the generated enum has the extra
 * `$zero` member, and search parameters must not accept the empty value, so
 * this hand-written copy without it stays for those.
 */
export enum Sort {
  SortQuickWins = "quick_wins",
  SortWaitingLongest = "waiting_longest",
  SortNeedsMyAction = "needs_my_action",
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
  onSuccess: (saved, _vars, _result, { client }) => client.setQueryData(settingsKeys.app, saved),
});

export const restoreDefaultIgnoreGlobsMutation = mutationOptions({
  mutationKey: ["settings", "app", "restoreDefaults"],
  mutationFn: async (): Promise<RestoreResult> => {
    const res = await SettingsService.RestoreDefaultIgnoreGlobs();
    return { settings: appSettings(res.settings), added: res.added };
  },
  onSuccess: (res, _vars, _result, { client }) => client.setQueryData(settingsKeys.app, res.settings),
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
    return invalidate(client, settingsKeys.dashboards);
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
  onSuccess: (saved, _vars, _result, { client }) => {
    client.setQueryData(settingsKeys.repo(saved), saved);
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
    return client.invalidateQueries({ queryKey: settingsKeys.all });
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
