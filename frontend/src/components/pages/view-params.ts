import { parseAsBoolean, parseAsStringLiteral, type UseQueryStatesKeysMap, useQueryStates } from "nuqs";
import { createContext, useContext, useMemo } from "react";
import { domain, enumValues } from "@/lib/api";

/**
 * The search parameters of a dashboard, read and written through nuqs. Each
 * overrides the stored default until it is saved as such; unknown values read
 * as absent, so an old link still opens. Filters ("Reviewing" mode):
 * needs_my_review, not_mine, all_open. Sorts: each mode's, as in
 * components/review/options. Drafts: true or false.
 */
export const dashboardParams = {
  filter: parseAsStringLiteral(enumValues(domain.Filter)),
  sort: parseAsStringLiteral(enumValues(domain.Sort)),
  drafts: parseAsBoolean,
};

/** A repo page's search parameters: a dashboard's, and the mode. */
export const repoParams = {
  mode: parseAsStringLiteral(enumValues(domain.DashboardMode)),
  ...dashboardParams,
};

/**
 * What a page puts before the names of its search parameters. The main page
 * uses the plain names; a side pane uses its page's key, so the panes of a
 * split share the URL without clashing.
 */
export const ParamPrefix = createContext("");

/** The search parameters of the page this runs in. */
export function useViewParams<T extends UseQueryStatesKeysMap>(params: T) {
  const prefix = useContext(ParamPrefix);
  const urlKeys = useMemo(
    () => Object.fromEntries(Object.keys(params).map((k) => [k, prefix + k])) as Partial<Record<keyof T, string>>,
    [params, prefix],
  );
  return useQueryStates(params, { history: "replace", urlKeys });
}
