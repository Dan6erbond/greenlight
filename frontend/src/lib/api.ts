import { mutationOptions, type QueryClient, queryOptions } from "@tanstack/react-query";
import { AccountService, SettingsService } from "../../bindings/github.com/Dan6erbond/greenlight";
import type { FileResult, StorageInfo } from "../../bindings/github.com/Dan6erbond/greenlight";
import * as domain from "../../bindings/github.com/Dan6erbond/greenlight/internal/domain";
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

export type Account = domain.Account;
export type AccountProblem = domain.AccountProblem;
/**
 * The accounts and problems from account discovery. Go sends a nil slice as
 * null, so the generated type allows null; accountsQuery turns null into an
 * empty list, so components always get arrays.
 */
export type AccountDiscovery = {
  [K in keyof domain.AccountDiscovery]: NonNullable<domain.AccountDiscovery[K]>;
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
export type Provider = store.Provider;
export type RepoKey = store.RepoKey;
/** requiredApprovals: null means automatic (follow the forge), a number overrides it. */
export type RepoSettings = Omit<store.RepoSettings, "ignoreGlobs"> & { ignoreGlobs: string[] };
export type Server = store.Server;
export type SettingsSnapshot = Omit<store.Snapshot, "settings" | "providers" | "servers" | "dashboards" | "repos"> & {
  settings: AppSettings;
  providers: Provider[];
  servers: Server[];
  dashboards: Dashboard[];
  repos: RepoSettings[];
};
export type RestoreResult = { settings: AppSettings; added: number };
export type ImportResult = FileResult & { settings: SettingsSnapshot };
export type { FileResult, StorageInfo };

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
export const accountsQuery = queryOptions({
  queryKey: ["accounts"],
  queryFn: async ({ signal }): Promise<AccountDiscovery> => {
    const res = await AccountService.ListAccounts().cancelOn(signal);
    return { accounts: res.accounts ?? [], problems: res.problems ?? [] };
  },
  // Logins change rarely, and discovery runs two CLIs.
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
export const providersQuery = queryOptions({
  queryKey: settingsKeys.providers,
  queryFn: async ({ signal }): Promise<Provider[]> => (await SettingsService.ListProviders().cancelOn(signal)) ?? [],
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
  mutationFn: ({ kind, enabled }: { kind: string; enabled: boolean }): Promise<Provider> =>
    SettingsService.SetProviderEnabled(kind, enabled),
  onSuccess: (_p, _vars, _result, { client }) => invalidate(client, settingsKeys.providers),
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
