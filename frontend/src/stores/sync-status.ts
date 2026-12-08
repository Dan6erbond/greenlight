import { Store } from "@tanstack/react-store";

/**
 * Client state for the sync and rate-limit status that Go will push through
 * Wails events (the cache and sync layer wires the events up). Kept in
 * TanStack Store because it is neither server data nor URL state.
 */
export interface SyncStatus {
  /** Dashboards currently refreshing, by dashboard id. */
  syncing: Record<string, boolean>;
  /** Last successful sync per dashboard id, as an ISO timestamp. */
  lastSyncedAt: Record<string, string>;
  /**
   * The error of the latest sync per dashboard id, when it failed. Cleared
   * by the next successful sync; the last successful time is kept meanwhile.
   */
  lastError: Record<string, string>;
  /** Remaining API budget per account key, when known. */
  rateLimit: Record<string, { remaining: number; resetAt: string }>;
  /** Set while Go backs off from a host, with the time it resumes. */
  backoffUntil: string | null;
}

export const syncStatusStore = new Store<SyncStatus>({
  syncing: {},
  lastSyncedAt: {},
  lastError: {},
  rateLimit: {},
  backoffUntil: null,
});

/** Marks a dashboard as refreshing. */
export function syncStarted(dashboardId: string): void {
  syncStatusStore.setState((prev) => ({
    ...prev,
    syncing: { ...prev.syncing, [dashboardId]: true },
  }));
}

/** Ends a refresh that succeeded: stamps the sync time and clears any error. */
export function syncSucceeded(dashboardId: string, at: Date = new Date()): void {
  syncStatusStore.setState((prev) => {
    const lastError = { ...prev.lastError };
    delete lastError[dashboardId];
    return {
      ...prev,
      syncing: { ...prev.syncing, [dashboardId]: false },
      lastSyncedAt: { ...prev.lastSyncedAt, [dashboardId]: at.toISOString() },
      lastError,
    };
  });
}

/** Ends a refresh that failed: records the error and keeps the last sync time. */
export function syncFailed(dashboardId: string, error: string): void {
  syncStatusStore.setState((prev) => ({
    ...prev,
    syncing: { ...prev.syncing, [dashboardId]: false },
    lastError: { ...prev.lastError, [dashboardId]: error },
  }));
}
