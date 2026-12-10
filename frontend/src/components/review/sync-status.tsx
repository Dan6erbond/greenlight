import { Gauge, Hourglass, KeyRound, RefreshCw, SearchX, Settings2, TriangleAlert, UserX } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverDescription, PopoverHeader, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import { useNow } from "@/hooks/use-now";
import { type core, type RateLimitStatus, RepoProblemKind, type RepoStatus } from "@/lib/api";
import { ago, clockTime, formatCount } from "./format";

/** The account key the rate-limit budgets carry, as Go's domain.Account.Key. */
function accountKey(r: RepoStatus["repo"]): string {
  return `${r.provider}:${r.host}/${r.account}`.toLowerCase();
}

/**
 * The rate-limit states narrowed to the budgets of the accounts that the
 * given repos are pinned through, dropping hosts without any.
 */
export function rateLimitsFor(all: RateLimitStatus[], repos: RepoStatus[]): RateLimitStatus[] {
  const accounts = new Set(repos.map((r) => accountKey(r.repo)));
  return all
    .map((st) => ({ ...st, budgets: st.budgets.filter((b) => accounts.has(b.account.toLowerCase())) }))
    .filter((st) => st.budgets.length > 0);
}

/** Syncs now; spins while a sync runs. */
export function RefreshButton({
  syncing,
  disabled,
  onRefresh,
}: {
  syncing: boolean;
  disabled?: boolean;
  onRefresh: () => void;
}) {
  return (
    <Button variant="outline" className="h-10" disabled={disabled || syncing} onClick={onRefresh}>
      <RefreshCw className={syncing ? "motion-safe:animate-spin" : undefined} aria-hidden />
      Refresh
    </Button>
  );
}

/**
 * When the shown repos last synced, whether a sync runs now, why the last
 * one failed, and the rate-limit state of their accounts: a visible warning
 * while Greenlight holds requests back, and the budgets on demand.
 * `syncedAt` is the oldest last successful sync, null when a repo never
 * synced.
 */
export function SyncLine({
  syncing,
  syncedAt,
  error,
  rateLimits,
  onRateLimitsOpen,
}: {
  syncing: boolean;
  syncedAt: string | null | undefined;
  error: string | null | undefined;
  rateLimits: RateLimitStatus[];
  /** Called when the budgets popover opens, so the caller can re-read them. */
  onRateLimitsOpen?: () => void;
}) {
  const now = useNow();
  const holds = rateLimits.filter((l) => l.backoffUntil && new Date(l.backoffUntil).getTime() > now);
  return (
    <div className="flex flex-col gap-1 text-sm">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <p className="text-muted-foreground">
          {/* Only the start of a sync is announced; the relative time ticks
              every minute and would be read aloud each time. */}
          <span aria-live="polite">{syncing ? "Syncing with the forges…" : ""}</span>
          {syncing
            ? null
            : syncedAt
              ? `Synced ${ago(syncedAt, now)}.`
              : "Not every repo has synced yet; showing what the cache holds."}
        </p>
        {rateLimits.length > 0 ? <RateLimits limits={rateLimits} now={now} onOpen={onRateLimitsOpen} /> : null}
      </div>
      <div aria-live="polite" className="flex flex-col gap-1 empty:hidden">
        {holds.map((h) => (
          <p key={h.host} className="flex items-start gap-1.5 text-warning">
            <Hourglass className="mt-0.5 size-4 shrink-0" aria-hidden />
            Holding back requests to {h.host} until {clockTime(h.backoffUntil as string)}
            {h.backoffReason ? `: ${h.backoffReason}` : ""}.
          </p>
        ))}
        {error && !syncing ? <p className="text-danger">{error}</p> : null}
      </div>
    </div>
  );
}

/** The remaining API budgets, in a popover; the button shows the scarcest. */
function RateLimits({ limits, now, onOpen }: { limits: RateLimitStatus[]; now: number; onOpen?: () => void }) {
  const budgets = limits.flatMap((l) => l.budgets).filter((b) => b.limit > 0);
  const scarcest = budgets.reduce<(typeof budgets)[number] | undefined>(
    (min, b) => (!min || b.remaining / b.limit < min.remaining / min.limit ? b : min),
    undefined,
  );
  return (
    <Popover onOpenChange={(open) => (open ? onOpen?.() : undefined)}>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="sm" className="h-8 text-muted-foreground">
          <Gauge aria-hidden />
          {scarcest ? `API budget ${Math.round((scarcest.remaining / scarcest.limit) * 100)}% left` : "API budget"}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80">
        <PopoverHeader>
          <PopoverTitle>API budgets</PopoverTitle>
          <PopoverDescription>What the forges still allow these accounts until the budgets reset.</PopoverDescription>
        </PopoverHeader>
        <ul className="flex flex-col gap-2 text-xs">
          {limits.flatMap((l) =>
            l.budgets.map((b) => (
              <li key={`${l.host}/${b.account}/${b.resource}`} className="flex flex-col">
                <span className="font-medium">
                  {l.host}
                  {b.resource ? `, ${b.resource}` : ""}
                </span>
                <span className="text-muted-foreground">
                  {formatCount(b.remaining)} of {formatCount(b.limit)} left for {b.account.split("/").pop()}
                  {b.resetAt && new Date(b.resetAt).getTime() > now ? `, resets at ${clockTime(b.resetAt)}` : ""}
                </span>
              </li>
            )),
          )}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

const problemInfo: Record<string, { title: string; hint: string; icon: typeof TriangleAlert }> = {
  [RepoProblemKind.RepoNotFound]: {
    title: "Repo not found",
    hint: "Check the path and whether the account still has access, or unpin the repo.",
    icon: SearchX,
  },
  [RepoProblemKind.RepoTokenRejected]: {
    title: "Token rejected",
    hint: "Log in again with the gh or glab command-line tool, then refresh.",
    icon: KeyRound,
  },
  [RepoProblemKind.RepoRateLimited]: {
    title: "Rate limited",
    hint: "Greenlight waits for the forge's budget to reset and tries again on a later refresh.",
    icon: Hourglass,
  },
  [RepoProblemKind.RepoAccountUnavailable]: {
    title: "Account unavailable",
    hint: "Log in with the gh or glab command-line tool, or turn the provider back on in Settings.",
    icon: UserX,
  },
  [RepoProblemKind.RepoSyncFailed]: {
    title: "Sync failed",
    hint: "Greenlight tries again on the next refresh.",
    icon: TriangleAlert,
  },
};

/**
 * The repos whose last sync failed, each with the reason in the forge's words
 * and what to do about it, and the repos whose ignore globs were skipped as
 * invalid. `cachedRepoKeys` are the repos that still show cached pull
 * requests; `onOpenRepoSettings` opens a repo's settings.
 */
export function RepoProblems({
  repos,
  cachedRepoKeys,
  invalidIgnoreGlobs,
  onOpenRepoSettings,
}: {
  repos: RepoStatus[];
  cachedRepoKeys: Set<string>;
  invalidIgnoreGlobs: core.DashboardView["invalidIgnoreGlobs"];
  onOpenRepoSettings: (repo: RepoStatus["repo"]) => void;
}) {
  const now = useNow();
  const failing = repos.filter((r) => r.problem);
  const invalid = Object.entries(invalidIgnoreGlobs ?? {}).flatMap(([key, globs]) =>
    globs && globs.length > 0 ? [[key, globs] as const] : [],
  );
  if (failing.length === 0 && invalid.length === 0) return null;
  return (
    <ul className="flex flex-col gap-2" aria-label="Repos with problems">
      {failing.map((r) => {
        const p = r.problem;
        const info = p ? (problemInfo[p.kind] ?? problemInfo[RepoProblemKind.RepoSyncFailed]) : undefined;
        if (!p || !info) return null;
        return (
          <li
            key={r.key}
            role="alert"
            className="flex items-start gap-3 rounded-lg border border-danger/30 bg-danger/5 px-3 py-2.5 text-sm"
          >
            <info.icon className="mt-0.5 size-4 shrink-0 text-danger" aria-hidden />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="font-medium">
                {r.repo.fullPath} on {r.repo.host}: {info.title.toLowerCase()}
              </span>
              <span className="text-muted-foreground select-text">{p.message}</span>
              <span className="text-muted-foreground">
                {info.hint}
                {cachedRepoKeys.has(r.key) ? " Its pull requests below are from the last successful sync." : ""}
                {p.at ? ` Failed ${ago(p.at, now)}.` : ""}
              </span>
            </div>
          </li>
        );
      })}
      {invalid.map(([key, globs]) => {
        const r = repos.find((x) => x.key === key);
        if (!r) return null;
        return (
          <li
            key={`globs-${key}`}
            className="flex items-start gap-3 rounded-lg border border-warning/30 bg-warning/5 px-3 py-2.5 text-sm"
          >
            <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />
            <div className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="font-medium">
                {r.repo.fullPath}: {globs.length === 1 ? "an ignore glob is" : `${globs.length} ignore globs are`}{" "}
                invalid and skipped
              </span>
              <span className="text-muted-foreground select-text">
                {globs.map((g) => `${g.glob} (${g.reason})`).join(", ")}
              </span>
            </div>
            <Button variant="ghost" size="sm" className="h-8 shrink-0" onClick={() => onOpenRepoSettings(r.repo)}>
              <Settings2 aria-hidden />
              Repo settings
            </Button>
          </li>
        );
      })}
    </ul>
  );
}
