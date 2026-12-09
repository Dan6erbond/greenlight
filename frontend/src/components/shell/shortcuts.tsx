import { useQuery, useQueryClient } from "@tanstack/react-query";
import { defineHotkey, useHotkeys } from "@tanstack/react-hotkeys";
import { useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { dashboardsQuery } from "@/lib/api";
import { setPaletteOpen, shellStore } from "@/stores/shell";

/**
 * The shell's keyboard shortcuts. Ctrl+B (toggle the sidebar) comes with
 * shadcn's SidebarProvider. The list shortcuts (arrow keys, J and K, Enter, O)
 * belong to the dashboard views and come with them.
 *
 * The browser's own reload, print, find and zoom shortcuts are swallowed, so
 * the window behaves like a desktop app rather than a web page.
 */
export function useShellShortcuts(): void {
  const navigate = useNavigate();
  const client = useQueryClient();
  const dashboards = useQuery(dashboardsQuery);

  const openDashboard = (index: number) => {
    const d = dashboards.data?.[index];
    if (d) void navigate({ to: "/dashboards/$dashboardId", params: { dashboardId: String(d.id) } });
  };
  const nothing = () => {};

  useHotkeys([
    defineHotkey({ hotkey: "Mod+K", callback: () => setPaletteOpen(!shellStore.state.paletteOpen) }),
    defineHotkey({ hotkey: "Mod+,", callback: () => void navigate({ to: "/settings" }) }),
    defineHotkey({ hotkey: "Mod+R", callback: () => void client.refetchQueries({ type: "active" }) }),
    defineHotkey({ hotkey: "Mod+1", callback: () => openDashboard(0) }),
    defineHotkey({ hotkey: "Mod+2", callback: () => openDashboard(1) }),
    defineHotkey({ hotkey: "Mod+3", callback: () => openDashboard(2) }),
    defineHotkey({ hotkey: "Mod+4", callback: () => openDashboard(3) }),
    defineHotkey({ hotkey: "Mod+5", callback: () => openDashboard(4) }),
    defineHotkey({ hotkey: "Mod+6", callback: () => openDashboard(5) }),
    defineHotkey({ hotkey: "Mod+7", callback: () => openDashboard(6) }),
    defineHotkey({ hotkey: "Mod+8", callback: () => openDashboard(7) }),
    defineHotkey({ hotkey: "Mod+9", callback: () => openDashboard(8) }),
    // Browser shortcuts that make no sense in a desktop app.
    defineHotkey({ hotkey: "F5", callback: nothing }),
    defineHotkey({ hotkey: "Mod+Shift+R", callback: nothing }),
    defineHotkey({ hotkey: "Mod+P", callback: nothing }),
    defineHotkey({ hotkey: "Mod+F", callback: nothing }),
    defineHotkey({ hotkey: "Mod+G", callback: nothing }),
    defineHotkey({ hotkey: "Mod+=", callback: nothing }),
    defineHotkey({ hotkey: "Mod+-", callback: nothing }),
    defineHotkey({ hotkey: "Mod+0", callback: nothing }),
  ]);

  // Ctrl and the mouse wheel zoom the page in a browser.
  useEffect(() => {
    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey) e.preventDefault();
    };
    window.addEventListener("wheel", onWheel, { passive: false });
    return () => window.removeEventListener("wheel", onWheel);
  }, []);
}
