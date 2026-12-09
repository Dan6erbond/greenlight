import { Store } from "@tanstack/react-store";

/**
 * Client state of the desktop shell: which of its dialogs is open. The
 * command palette, the shortcuts, the sidebar and the native context menus
 * all open these, so they live in one store instead of being passed around.
 */
export interface ShellState {
  paletteOpen: boolean;
  newDashboardOpen: boolean;
  /** The dashboard whose delete confirmation is open, or null. */
  deleteDashboardId: number | null;
}

export const shellStore = new Store<ShellState>({
  paletteOpen: false,
  newDashboardOpen: false,
  deleteDashboardId: null,
});

export function setPaletteOpen(open: boolean): void {
  shellStore.setState((s) => ({ ...s, paletteOpen: open }));
}

export function setNewDashboardOpen(open: boolean): void {
  shellStore.setState((s) => ({ ...s, newDashboardOpen: open, paletteOpen: false }));
}

export function setDeleteDashboardId(id: number | null): void {
  shellStore.setState((s) => ({ ...s, deleteDashboardId: id }));
}

/** Whether any of the shell's dialogs is open; the global shortcuts pause then. */
export function anyDialogOpen(s: ShellState): boolean {
  return s.paletteOpen || s.newDashboardOpen || s.deleteDashboardId !== null;
}
