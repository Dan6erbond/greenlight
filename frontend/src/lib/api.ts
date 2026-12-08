import { queryOptions } from "@tanstack/react-query";
import { GetConfig, ListAccounts } from "../../wailsjs/go/main/App";
import { config, domain, main } from "../../wailsjs/go/models";

/**
 * The one module that talks to the Go backend. Components and other modules
 * never import from `wailsjs/` themselves: they use the query and mutation
 * functions and the types re-exported here, so a later mobile or web shell
 * can swap the Wails bindings for HTTP calls in this file alone.
 */

// The generated models, re-exported as values because the domain enums are
// real TypeScript enums used at runtime (for example by Zod schemas).
export { config, domain, main };

export type Account = domain.Account;
export type AccountProblem = domain.AccountProblem;
export type AccountDiscovery = domain.AccountDiscovery;
export type ConfigInfo = main.ConfigInfo;

/**
 * Query options for the Go bindings, so routes, loaders and later batches
 * share one query key per binding.
 */
export const accountsQuery = queryOptions({
  queryKey: ["accounts"],
  queryFn: (): Promise<AccountDiscovery> => ListAccounts(),
  // Logins change rarely, and discovery runs two CLIs.
  staleTime: 5 * 60_000,
});

export const configQuery = queryOptions({
  queryKey: ["config"],
  queryFn: (): Promise<ConfigInfo> => GetConfig(),
});

/** Wails rejects binding promises with a plain string; normalize it. */
export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  return "Unknown error";
}
