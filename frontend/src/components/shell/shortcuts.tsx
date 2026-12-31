import { useQuery, useQueryClient } from "@tanstack/react-query";
import { defineHotkey, useHotkeys } from "@tanstack/react-hotkeys";
import { useNavigate, useRouter } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { useEffect } from "react";
import { useSidebar } from "@/components/ui/sidebar";
import { usePageActions } from "@/hooks/use-pages";
import { dashboardPage, dashboardsQuery, refreshActive } from "@/lib/api";
import { anyDialogOpen, closePalette, openPalette, shellStore } from "@/stores/shell";

/**
 * The shell's keyboard shortcuts. Ctrl+B (toggle the sidebar) comes with
 * shadcn's SidebarProvider. The list shortcuts belong to the lists: moving with the
 * arrow keys, J and K is in review/list-navigation, and the keys of a row
 * (Enter, O and those of its details) are in review/detail-button.
 *
 * The browser's own reload, print, find and zoom shortcuts need no blocking
 * here: Wails turns off WebView2's browser accelerator keys and zoom.
 *
 * While one of the shell's dialogs is open, the navigation and refresh
 * shortcuts are off, so they cannot act behind the dialog. Ctrl+K still
 * closes the command palette, but does not open it over another dialog.
 */
export function useShellShortcuts(): void {
  const navigate = useNavigate();
  const { open } = usePageActions();
  const client = useQueryClient();
  const dashboards = useQuery(dashboardsQuery);
  const dialogOpen = useSelector(shellStore, anyDialogOpen);
  const otherDialogOpen = useSelector(shellStore, (s) => s.dashboardSheet !== null || s.deleteDashboardId !== null);

  const openDashboard = (index: number) => {
    const d = dashboards.data?.[index];
    if (d) open(dashboardPage(d.id));
  };
  const outsideDialogs = { enabled: !dialogOpen };

  useHotkeys([
    defineHotkey({
      hotkey: "Mod+K",
      callback: () => (shellStore.state.paletteOpen ? closePalette() : openPalette("commands")),
      options: { enabled: !otherDialogOpen },
    }),
    defineHotkey({ hotkey: "Mod+,", callback: () => void navigate({ to: "/settings" }), options: outsideDialogs }),
    defineHotkey({
      hotkey: "Mod+R",
      callback: () => void refreshActive(client),
      options: outsideDialogs,
    }),
    defineHotkey({ hotkey: "Mod+1", callback: () => openDashboard(0), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+2", callback: () => openDashboard(1), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+3", callback: () => openDashboard(2), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+4", callback: () => openDashboard(3), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+5", callback: () => openDashboard(4), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+6", callback: () => openDashboard(5), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+7", callback: () => openDashboard(6), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+8", callback: () => openDashboard(7), options: outsideDialogs }),
    defineHotkey({ hotkey: "Mod+9", callback: () => openDashboard(8), options: outsideDialogs }),
  ]);
}

/**
 * Closes the sidebar sheet (shown at narrow widths) after every navigation,
 * whether it came from a sidebar link, the profile menu, the command palette,
 * a shortcut or a native context menu.
 */
export function useCloseSidebarSheetOnNavigate(): void {
  const router = useRouter();
  const { setOpenMobile } = useSidebar();
  useEffect(
    () =>
      router.subscribe("onResolved", (event) => {
        if (event.pathChanged) setOpenMobile(false);
      }),
    [router, setOpenMobile],
  );
}
