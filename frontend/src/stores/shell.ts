import { Store } from "@tanstack/react-store";

/**
 * Client state of the desktop shell: which of its dialogs is open. The
 * command palette, the shortcuts, the sidebar and the native context menus
 * all open these, so they live in one store instead of being passed around.
 */
export interface ShellState {
  paletteOpen: boolean;
  /**
   * The dashboard sheet: "new" while creating a dashboard, the id of the
   * dashboard being edited, `{ duplicateOf }` while creating a copy of a
   * dashboard, or null when the sheet is closed.
   */
  dashboardSheet: "new" | number | { duplicateOf: number } | null;
  /** The dashboard whose delete confirmation is open, or null. */
  deleteDashboardId: number | null;
  /** Whether the "Add repository" dialog (the sidebar's repo search) is open. */
  addRepoOpen: boolean;
}

export const shellStore = new Store<ShellState>({
  paletteOpen: false,
  dashboardSheet: null,
  deleteDashboardId: null,
  addRepoOpen: false,
});

export function setPaletteOpen(open: boolean): void {
  shellStore.setState((s) => ({ ...s, paletteOpen: open }));
}

/** Opens the dashboard sheet to create a dashboard. */
export function openNewDashboard(): void {
  shellStore.setState((s) => ({ ...s, dashboardSheet: "new", paletteOpen: false }));
}

/** Opens the dashboard sheet to edit a dashboard. */
export function openEditDashboard(id: number): void {
  shellStore.setState((s) => ({ ...s, dashboardSheet: id, paletteOpen: false }));
}

/**
 * Opens the dashboard sheet to create a copy of a dashboard: prefilled from
 * it, named "<name> copy". Saving creates a new dashboard; the source stays.
 */
export function openDuplicateDashboard(id: number): void {
  shellStore.setState((s) => ({ ...s, dashboardSheet: { duplicateOf: id }, paletteOpen: false }));
}

export function closeDashboardSheet(): void {
  shellStore.setState((s) => ({ ...s, dashboardSheet: null }));
}

export function setDeleteDashboardId(id: number | null): void {
  shellStore.setState((s) => ({ ...s, deleteDashboardId: id }));
}

/** Opens or closes the "Add repository" dialog, which adds a repo to the sidebar. */
export function setAddRepoOpen(open: boolean): void {
  shellStore.setState((s) => ({ ...s, addRepoOpen: open, paletteOpen: open ? false : s.paletteOpen }));
}

/** Whether any of the shell's dialogs is open; the global shortcuts pause then. */
export function anyDialogOpen(s: ShellState): boolean {
  return s.paletteOpen || s.dashboardSheet !== null || s.deleteDashboardId !== null || s.addRepoOpen;
}
