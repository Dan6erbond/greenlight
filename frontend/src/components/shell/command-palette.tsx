import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useFormatForDisplay } from "@tanstack/react-hotkeys";
import { useNavigate } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { AppWindow, Columns2, Copy, FolderGit2, FolderPlus, PanelLeft, Plus, Power, RefreshCw, Settings } from "lucide-react";
import { useRef } from "react";
import { focusPaneElement } from "@/components/pages/split-view";
import {
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
  CommandShortcut,
} from "@/components/ui/command";
import { useSidebar } from "@/components/ui/sidebar";
import { useOpenPages, usePageActions, usePageInfo } from "@/hooks/use-pages";
import {
  dashboardPage,
  dashboardsQuery,
  type Page,
  quitApp,
  refreshActive,
  repoPage,
  repoParamOf,
  sidebarReposQuery,
  supportsWindowsQuery,
} from "@/lib/api";
import { openDuplicateDashboard, openNewDashboard, openPalette, setAddRepoOpen, closePalette, shellStore } from "@/stores/shell";
import { modeInfo } from "./dashboard-mode";
import { themes, useSetTheme } from "./theme";

/**
 * The command palette (Ctrl+K): search and open the dashboards and the
 * sidebar's repos ("Repo: <path>"), reach the settings (which hold the
 * accounts), and run the shell's actions. Each entry shows its
 * own shortcut where it has one. Opened for the split view, it lists only the
 * dashboards and repos, and opens the chosen one beside the main page.
 */
export function CommandPalette() {
  const open = useSelector(shellStore, (s) => s.paletteOpen);
  const splitting = useSelector(shellStore, (s) => s.paletteMode === "split");
  const dashboards = useQuery(dashboardsQuery);
  const repos = useQuery(sidebarReposQuery);
  const navigate = useNavigate();
  const client = useQueryClient();
  const { toggleSidebar } = useSidebar();
  const { theme, setTheme } = useSetTheme();
  const formatHotkey = useFormatForDisplay();
  const { main, focused } = useOpenPages();
  const actions = usePageActions();
  const pageInfo = usePageInfo();
  const supportsWindows = useQuery(supportsWindowsQuery);
  // The focused dashboard, if any, for the commands that act on it.
  const current = dashboards.data?.find((d) => d.id === focused?.dashboardId);
  // Whether the closing palette hands the keyboard to a pane instead of back
  // to where it was.
  const toPane = useRef(false);

  /** Closes the palette, then runs the command. */
  const run = (command: () => void) => () => {
    closePalette();
    command();
  };

  const pick = (page: Page) =>
    run(() => {
      if (!splitting) return actions.open(page);
      toPane.current = true;
      void actions.openInSplit(page);
    });

  return (
    <CommandDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) closePalette();
      }}
      onCloseAutoFocus={(e) => {
        if (toPane.current && focusPaneElement()) e.preventDefault();
        toPane.current = false;
      }}
      title={splitting ? "Open in split view" : "Commands"}
      description={splitting ? "Search the dashboard or repo to open beside this page" : "Search dashboards, repos and commands"}
    >
      <Command key={splitting ? "split" : "commands"}>
        <CommandInput
          // Switching from the commands to the split view mounts a new input.
          autoFocus
          placeholder={splitting ? "Open a dashboard or repo in split view" : "Search dashboards, repos and commands"}
        />
        <CommandList>
          <CommandEmpty>Nothing matches.</CommandEmpty>
          {dashboards.data && dashboards.data.length > 0 ? (
            <CommandGroup heading="Dashboards">
              {dashboards.data.map((d, i) => {
                const mode = modeInfo(d.mode);
                return (
                  <CommandItem
                    key={d.id}
                    value={`dashboard ${d.id} ${d.name}`}
                    keywords={[d.name, mode.label]}
                    onSelect={pick(dashboardPage(d.id))}
                  >
                    <mode.icon role="img" aria-label={mode.label} />
                    <span className="truncate">{d.name}</span>
                    {!splitting && i < 9 ? <CommandShortcut>{formatHotkey(`Mod+${i + 1}` as "Mod+1")}</CommandShortcut> : null}
                  </CommandItem>
                );
              })}
            </CommandGroup>
          ) : null}
          {repos.data && repos.data.length > 0 ? (
            <CommandGroup heading="Repositories">
              {repos.data.map((r) => {
                const param = repoParamOf(r.repo);
                return (
                  <CommandItem
                    key={param}
                    value={`repo ${param}`}
                    keywords={["repo", r.repo.repoFullPath, r.repo.serverHost]}
                    onSelect={pick(repoPage(r.repo))}
                  >
                    <FolderGit2 aria-hidden />
                    <span className="truncate">Repo: {r.repo.repoFullPath}</span>
                  </CommandItem>
                );
              })}
            </CommandGroup>
          ) : null}
          {splitting ? null : (
            <>
              <CommandGroup heading="Go to">
                <CommandItem
                  keywords={["accounts", "providers", "servers", "theme", "export", "import", "cache"]}
                  onSelect={run(() => navigate({ to: "/settings" }))}
                >
                  <Settings aria-hidden />
                  Settings
                  <CommandShortcut>{formatHotkey("Mod+,")}</CommandShortcut>
                </CommandItem>
              </CommandGroup>
              <CommandSeparator />
              <CommandGroup heading="Actions">
                <CommandItem onSelect={run(() => openNewDashboard())}>
                  <Plus aria-hidden />
                  New dashboard
                </CommandItem>
                <CommandItem keywords={["repo", "repository", "sidebar"]} onSelect={run(() => setAddRepoOpen(true))}>
                  <FolderPlus aria-hidden />
                  Add repository
                </CommandItem>
                {main ? (
                  <CommandItem keywords={["pane", "side by side", "beside"]} onSelect={() => openPalette("split")}>
                    <Columns2 aria-hidden />
                    Open in split view…
                  </CommandItem>
                ) : null}
                {focused && supportsWindows.data ? (
                  <CommandItem
                    value={`open in new window ${pageInfo(focused).name}`}
                    keywords={["separate", "own", "detach"]}
                    onSelect={run(() => actions.openInWindow(focused))}
                  >
                    <AppWindow aria-hidden />
                    <span className="truncate">Open “{pageInfo(focused).name}” in new window</span>
                  </CommandItem>
                ) : null}
                {current ? (
                  <CommandItem
                    value={`duplicate dashboard ${current.name}`}
                    keywords={["copy", "duplicate", current.name]}
                    onSelect={run(() => openDuplicateDashboard(current.id))}
                  >
                    <Copy aria-hidden />
                    <span className="truncate">Duplicate “{current.name}”</span>
                  </CommandItem>
                ) : null}
                <CommandItem onSelect={run(() => void refreshActive(client))}>
                  <RefreshCw aria-hidden />
                  Refresh
                  <CommandShortcut>{formatHotkey("Mod+R")}</CommandShortcut>
                </CommandItem>
                <CommandItem onSelect={run(toggleSidebar)}>
                  <PanelLeft aria-hidden />
                  Toggle sidebar
                  <CommandShortcut>{formatHotkey("Mod+B")}</CommandShortcut>
                </CommandItem>
                <CommandItem keywords={["exit", "close"]} onSelect={run(() => void quitApp())}>
                  <Power aria-hidden />
                  Quit Greenlight
                </CommandItem>
              </CommandGroup>
              <CommandSeparator />
              <CommandGroup heading="Theme">
                {themes.map(({ value, label, icon: Icon }) => (
                  <CommandItem
                    key={value}
                    value={`theme ${label}`}
                    keywords={["theme", "appearance", label]}
                    data-checked={theme === value}
                    onSelect={run(() => setTheme(value))}
                  >
                    <Icon aria-hidden />
                    {label} theme
                    {theme === value ? <CommandShortcut>Current</CommandShortcut> : null}
                  </CommandItem>
                ))}
              </CommandGroup>
            </>
          )}
        </CommandList>
      </Command>
    </CommandDialog>
  );
}
