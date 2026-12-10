import { Store } from "@tanstack/react-store";
import {
  fetchRateLimits,
  onRateLimit,
  onSyncStatus,
  type RateLimitStatus,
  SyncState,
  type SyncStatusEvent,
} from "@/lib/api";

/**
 * Client state for the sync and rate-limit status that Go pushes through
 * Wails events (installSyncStatusListener subscribes through lib/api). Kept in
 * TanStack Store because it is neither server data nor URL state.
 */
/**
 * The key a repo page's sync status is stored under, beside the dashboards'
 * ids: "repo:" and the repo key (repoKeyOf).
 */
export function repoSyncKey(repoKey: string): string {
  return `repo:${repoKey}`;
}

/**
 * The status of the syncs of dashboards (by dashboard id) and repo pages
 * (by repoSyncKey).
 */
export interface SyncStatus {
  /** Dashboards and repo pages currently refreshing. */
  syncing: Record<string, boolean>;
  /** Last successful sync per dashboard or repo page, as an ISO timestamp. */
  lastSyncedAt: Record<string, string>;
  /**
   * The error of the latest sync per dashboard or repo page, when it failed. Cleared
   * by the next successful sync; the last successful time is kept meanwhile.
   */
  lastError: Record<string, string>;
  /**
   * The latest rate-limit status per API host: every account's budgets and,
   * in `backoffUntil`, when Greenlight stops holding requests back (a past
   * time means the backoff is over).
   */
  rateLimit: Record<string, RateLimitStatus>;
}

export const syncStatusStore = new Store<SyncStatus>({
  syncing: {},
  lastSyncedAt: {},
  lastError: {},
  rateLimit: {},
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

/** Records a host's latest rate-limit status. */
export function rateLimitChanged(status: RateLimitStatus): void {
  syncStatusStore.setState((prev) => ({
    ...prev,
    rateLimit: { ...prev.rateLimit, [status.host]: status },
  }));
}

/** Applies one sync event from Go to the store. */
export function applySyncEvent(event: SyncStatusEvent): void {
  const id = event.repoKey ? repoSyncKey(event.repoKey) : String(event.dashboardId);
  switch (event.state) {
    case SyncState.SyncStarted:
      syncStarted(id);
      break;
    case SyncState.SyncSucceeded:
      syncSucceeded(id, new Date(event.at));
      void refreshRateLimits();
      break;
    case SyncState.SyncFailed:
      syncFailed(id, event.message || "The sync failed.");
      void refreshRateLimits();
      break;
  }
}

/**
 * Re-reads every host's rate-limit status from Go. Go only pushes an event
 * when a hold starts or ends, so the budgets themselves are re-read after
 * every sync and whenever the budgets popover opens.
 */
export async function refreshRateLimits(): Promise<void> {
  try {
    for (const status of await fetchRateLimits()) rateLimitChanged(status);
  } catch {
    // Outside the app (a plain browser) there is no Go side.
  }
}

/**
 * Subscribes the store to Go's sync and rate-limit events and loads the
 * rate-limit status Go already has. Call it once at start; it returns the
 * function that unsubscribes.
 */
export function installSyncStatusListener(): () => void {
  const offSync = onSyncStatus(applySyncEvent);
  const offRate = onRateLimit(rateLimitChanged);
  fetchRateLimits()
    .then((all) => {
      // An event that arrived meanwhile is newer than this snapshot.
      const known = syncStatusStore.state.rateLimit;
      for (const status of all) if (!known[status.host]) rateLimitChanged(status);
    })
    .catch(() => {
      // Outside the app (a plain browser) there is no Go side; the events
      // fill the store once there is one.
    });
  return () => {
    offSync();
    offRate();
  };
}
