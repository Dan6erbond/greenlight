import { focusManager, MutationCache, QueryClient } from "@tanstack/react-query";
import { shareMutation } from "@/lib/api";

/**
 * The app's single QueryClient. All data comes from the Go backend through
 * Wails bindings; Go decides how little it needs to fetch.
 */
export const queryClient = new QueryClient({
  // The other windows follow what this one changes.
  mutationCache: new MutationCache({
    onSuccess: (data, variables, _result, mutation) => shareMutation(mutation.options.mutationKey, variables, data),
  }),
  defaultOptions: {
    queries: {
      // "Refresh on focus only if older than a minute".
      staleTime: 60_000,
      refetchOnWindowFocus: true,
    },
  },
});

/**
 * TanStack Query only listens to `visibilitychange` by default, which in a
 * desktop window fires on minimize and restore but not when the user switches
 * to another app and back. Report focus from the window's `focus` and `blur`
 * events as well, and keep `visibilitychange` for minimize and restore.
 */
export function installWindowFocusListener(): void {
  focusManager.setEventListener((setFocused) => {
    const onFocus = () => setFocused(true);
    const onBlur = () => setFocused(false);
    const onVisibility = () => setFocused(document.visibilityState === "visible" && document.hasFocus());

    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onBlur);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  });
}
