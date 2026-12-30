import { createHashHistory, createRouter } from "@tanstack/react-router";
import { queryClient } from "@/lib/query";
import { routeTree } from "./routeTree.gen";

/**
 * Hash history, because Wails serves the app from its own asset server where
 * reloading a deep link such as /dashboards/work is not guaranteed to work.
 */
export const router = createRouter({
  routeTree,
  history: createHashHistory(),
  context: { queryClient },
  defaultPreload: "intent",
  // Let TanStack Query decide freshness instead of the router's own cache.
  defaultPreloadStaleTime: 0,
  // The content scrolls inside <main> or a pane, not the document. The router tracks
  // and restores its position through its data-scroll-restoration-id, and
  // this selector resets it to the top on a new navigation.
  scrollRestoration: true,
  scrollToTopSelectors: ['[data-scroll-restoration-id="main"]', '[data-scroll-restoration-id="stack"]'],
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
