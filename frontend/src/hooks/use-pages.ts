import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams, useRouter, useRouterState } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { FolderGit2, LayoutDashboard, type LucideIcon } from "lucide-react";
import { useCallback, useEffect } from "react";
import { toast } from "sonner";
import { modeInfo } from "@/components/shell/dashboard-mode";
import {
  dashboardPage,
  dashboardsQuery,
  errorMessage,
  onSharedMutation,
  openWindow,
  type Page,
  pageExists,
  pageKeyOf,
  parseRepoKey,
  repoPage,
  repoParamOf,
  saveSplitLayoutMutation,
  showPage,
  type SplitPane,
  splitLayoutQuery,
} from "@/lib/api";
import { focusPane, revealPane, shellStore } from "@/stores/shell";

/** The route of a page, for navigate and Link. */
export function pageRoute(page: Page) {
  return page.repo
    ? ({ to: "/repos/$repoKey", params: { repoKey: repoParamOf(page.repo) } } as const)
    : ({ to: "/dashboards/$dashboardId", params: { dashboardId: String(page.dashboardId) } } as const);
}

/** Looks up a page's name and icon. */
export function usePageInfo(): (page: Page) => { name: string; icon: LucideIcon } {
  const dashboards = useQuery(dashboardsQuery);
  return (page) => {
    if (page.repo) return { name: page.repo.repoFullPath, icon: FolderGit2 };
    const d = dashboards.data?.find((x) => x.id === page.dashboardId);
    return { name: d?.name ?? "Dashboard", icon: d ? modeInfo(d.mode).icon : LayoutDashboard };
  };
}

/** The page the route shows, or null on the start page and in the settings. */
function useMainPage(): Page | null {
  const { dashboardId, repoKey } = useParams({ strict: false });
  const onSettings = useRouterState({ select: (s) => s.matches.some((m) => m.routeId === "/repos/$repoKey/settings") });
  if (dashboardId !== undefined && Number.isInteger(Number(dashboardId))) return dashboardPage(Number(dashboardId));
  const repo = repoKey !== undefined && !onSettings ? parseRepoKey(repoKey) : null;
  return repo && repoPage(repo);
}

/** The panes of a main page: its saved split, or the page alone. */
export function panesOf(main: Page, layout: SplitPane[] | undefined): SplitPane[] {
  return layout && layout.length > 1 ? layout : [{ page: main, size: 1 }];
}

/** The focused page of a split: the main page unless another open pane has the focus. */
export function useFocusedPage(main: Page, panes: SplitPane[]): Page {
  const focusedKey = useSelector(shellStore, (s) => s.focusedPane);
  return panes.find((p) => pageKeyOf(p.page) === focusedKey)?.page ?? main;
}

/**
 * The open pages: the route's page and the ones split beside it, and which
 * of them is focused. All are empty on the start page and in the settings.
 */
export function useOpenPages(): { main: Page | null; panes: SplitPane[]; focused: Page | null } {
  const main = useMainPage();
  const layout = useQuery({ ...splitLayoutQuery(main ?? dashboardPage(0)), enabled: main !== null });
  const panes = main ? panesOf(main, layout.data) : [];
  const focused = useFocusedPage(main ?? dashboardPage(0), panes);
  return { main, panes, focused: main && focused };
}

/** Saves a main page's panes, showing them at once. */
export function useSaveSplit() {
  const { mutate } = useMutation({
    ...saveSplitLayoutMutation,
    onError: (e, { main }, _ctx, { client }) => {
      void client.invalidateQueries({ queryKey: splitLayoutQuery(main).queryKey });
      toast.error("The split view could not be saved", { description: errorMessage(e) });
    },
  });
  return mutate;
}

/** Opening pages, as the main page, beside it or in a window of their own. */
export function usePageActions() {
  const navigate = useNavigate();
  const client = useQueryClient();
  const main = useMainPage();
  const mainKey = main && pageKeyOf(main);
  const save = useSaveSplit();

  /** Shows a page as the main page, or focuses its pane when it is that already. */
  const open = useCallback(
    (page: Page) => {
      if (pageKeyOf(page) === mainKey) return revealPane(mainKey);
      focusPane(null);
      void navigate(pageRoute(page));
    },
    [navigate, mainKey],
  );
  /**
   * Shows a page beside the main one, or focuses its pane when it is open
   * already. Without a main page it becomes the main page.
   */
  const openInSplit = useCallback(
    async (page: Page) => {
      if (!main) return open(page);
      const panes = panesOf(main, await client.ensureQueryData(splitLayoutQuery(main)));
      if (!panes.some((p) => pageKeyOf(p.page) === pageKeyOf(page))) {
        const size = panes.reduce((sum, p) => sum + p.size, 0) / panes.length;
        save({ main, panes: [...panes, { page, size }] });
      }
      revealPane(pageKeyOf(page));
    },
    // The key stands for main, which is a new object on every render.
    [client, mainKey, open, save],
  );
  return { open, openInSplit, openInWindow };
}

/** Opens a page in a window of its own, or focuses the other window that shows it. */
function openInWindow(page: Page): void {
  openWindow(page).catch((e) => toast.error("The window could not be opened", { description: errorMessage(e) }));
}

/**
 * Ties this window to the other ones: it applies the changes made in them,
 * leaves for the start page when they removed the page it shows, and tells Go
 * which page it shows.
 */
export function useWindowSync(): void {
  const client = useQueryClient();
  const router = useRouter();
  const main = useMainPage();
  const mainKey = main && pageKeyOf(main);
  const { name } = usePageInfo()(main ?? dashboardPage(0));
  useEffect(
    () =>
      onSharedMutation(client, async () => {
        if (main && !(await pageExists(client, main).catch(() => true))) await router.navigate({ to: "/" });
      }),
    // The key stands for main, which is a new object on every render.
    [client, router, mainKey],
  );
  useEffect(() => {
    // Outside the app (a plain browser) there is no Go side.
    showPage(main, main ? `${name} – Greenlight` : "Greenlight").catch(() => {});
  }, [mainKey, name]);
}
