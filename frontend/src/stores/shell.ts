import { Store } from "@tanstack/react-store";

/**
 * Client state of the desktop shell: which of its dialogs is open. The
 * command palette, the shortcuts, the sidebar and the native context menus
 * all open these, so they live in one store instead of being passed around.
 */
export interface ShellState {
  paletteOpen: boolean;
  /**
   * What the command palette offers: every command, or the pages to open one
   * of them in the split view. It stays while the palette closes.
   */
  paletteMode: "commands" | "split";
  /**
   * The key (pageKeyOf) of the split view's focused pane; null until one is
   * clicked, tabbed into or opened, when the main page counts as focused.
   */
  focusedPane: string | null;
  /**
   * The key of the pane that still has to take the keyboard and scroll into
   * view, because it was focused from outside it; the pane clears it.
   */
  revealPane: string | null;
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
  paletteMode: "commands",
  focusedPane: null,
  revealPane: null,
  dashboardSheet: null,
  deleteDashboardId: null,
  addRepoOpen: false,
});

let beforePalette: Element | null = null;

export function openPalette(mode: ShellState["paletteMode"]): void {
  // Switching the mode of the open palette keeps what it was opened from.
  if (!shellStore.state.paletteOpen) beforePalette = document.activeElement;
  shellStore.setState((s) => ({ ...s, paletteOpen: true, paletteMode: mode }));
}

export function closePalette(): void {
  shellStore.setState((s) => ({ ...s, paletteOpen: false }));
}

/** Gives the focus back to what had it when the palette opened; false when that is gone. */
export function focusBeforePalette(): boolean {
  if (!(beforePalette instanceof HTMLElement) || !beforePalette.isConnected) return false;
  beforePalette.focus({ preventScroll: true });
  return true;
}

/**
 * Marks a pane of the split view as focused by its page's key, or the main
 * page with null. It moves nothing: a press or Tab inside the pane has
 * already put the keyboard where it belongs.
 */
export function focusPane(key: string | null): void {
  shellStore.setState((s) => (s.focusedPane === key && s.revealPane === null ? s : { ...s, focusedPane: key, revealPane: null }));
}

/**
 * Focuses a pane from outside it, such as from the sidebar: the pane takes
 * the keyboard and scrolls into view, once it is there when it just opened.
 */
export function revealPane(key: string): void {
  shellStore.setState((s) => ({ ...s, focusedPane: key, revealPane: key }));
}

/** The revealed pane has the keyboard and is in view. */
export function paneRevealed(): void {
  shellStore.setState((s) => ({ ...s, revealPane: null }));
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
