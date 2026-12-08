import { queryOptions } from "@tanstack/react-query";
import { AccountService, ConfigService } from "../../bindings/github.com/Dan6erbond/greenlight";
import type { ConfigInfo, RestoreResult } from "../../bindings/github.com/Dan6erbond/greenlight";
import * as config from "../../bindings/github.com/Dan6erbond/greenlight/internal/config";
import * as domain from "../../bindings/github.com/Dan6erbond/greenlight/internal/domain";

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
export { config, domain };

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
export type { ConfigInfo, RestoreResult };

/**
 * The sorts of a dashboard view, mirroring domain.Sort in
 * internal/domain/enums.go. Wails v3 only generates enums that a bound method
 * reaches, and no bound method returns or takes a Sort yet, so this is written
 * by hand. Replace it with the generated domain.Sort once the core service is
 * bound.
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

export const configQuery = queryOptions({
  queryKey: ["config"],
  queryFn: ({ signal }): Promise<ConfigInfo> => ConfigService.GetConfig().cancelOn(signal),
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
