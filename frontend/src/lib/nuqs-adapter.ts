import { useRouter, useRouterState } from "@tanstack/react-router";
import {
  renderQueryString,
  unstable_createAdapterProvider as createAdapterProvider,
  type unstable_AdapterInterface as AdapterInterface,
} from "nuqs/adapters/custom";
import { useCallback, useMemo } from "react";

/**
 * Connects nuqs to the router's own search. nuqs' TanStack Router adapter
 * starts every update from window.location.search, which is always empty with
 * hash history, so changing one parameter dropped all others.
 */
function useRouterSearchAdapter(watchKeys: string[]): AdapterInterface {
  const router = useRouter();
  const search = useRouterState({
    select: (s) =>
      new URLSearchParams([...new URLSearchParams(s.location.searchStr)].filter(([key]) => watchKeys.includes(key))).toString(),
  });
  return {
    searchParams: useMemo(() => new URLSearchParams(search), [search]),
    // The history has the latest search even while a navigation is pending.
    getSearchParamsSnapshot: useCallback(() => new URLSearchParams(router.history.location.search), [router]),
    updateUrl: useCallback(
      (next, { history, scroll }) =>
        router.navigate({
          to: ".",
          search: router.options.parseSearch(renderQueryString(next)) as never,
          replace: history === "replace",
          resetScroll: scroll,
        }),
      [router],
    ),
  };
}

export const NuqsAdapter = createAdapterProvider(useRouterSearchAdapter);
