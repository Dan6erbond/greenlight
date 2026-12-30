import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useFormatForDisplay } from "@tanstack/react-hotkeys";
import { useNavigate, useParams } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { Copy, FolderGit2, FolderPlus, PanelLeft, Plus, Power, RefreshCw, Settings } from "lucide-react";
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
import { dashboardsQuery, quitApp, refreshActive, repoParamOf, sidebarReposQuery } from "@/lib/api";
import { openDuplicateDashboard, openNewDashboard, setAddRepoOpen, setPaletteOpen, shellStore } from "@/stores/shell";
import { modeInfo } from "./dashboard-mode";
import { themes, useSetTheme } from "./theme";

/**
 * The command palette (Ctrl+K): search and open the dashboards and the
 * sidebar's repos ("Repo: <path>"), reach the settings (which hold the
 * accounts), and run the shell's actions. Each entry shows its
 * own shortcut where it has one.
 */
export function CommandPalette() {
  const open = useSelector(shellStore, (s) => s.paletteOpen);
  const dashboards = useQuery(dashboardsQuery);
  const repos = useQuery(sidebarReposQuery);
  const navigate = useNavigate();
  const client = useQueryClient();
  const { toggleSidebar } = useSidebar();
  const { theme, setTheme } = useSetTheme();
  const formatHotkey = useFormatForDisplay();
  // The dashboard the page shows, if any, for the commands that act on it.
  const { dashboardId } = useParams({ strict: false });
  const current = dashboards.data?.find((d) => String(d.id) === dashboardId);

  /** Closes the palette, then runs the command. */
  const run = (command: () => void) => () => {
    setPaletteOpen(false);
    command();
  };

  return (
    <CommandDialog
      open={open}
      onOpenChange={setPaletteOpen}
      title="Commands"
      description="Search dashboards, repos and commands"
    >
      <Command>
        <CommandInput placeholder="Search dashboards, repos and commands" />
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
                    onSelect={run(() =>
                      navigate({ to: "/dashboards/$dashboardId", params: { dashboardId: String(d.id) } }),
                    )}
                  >
                    <mode.icon role="img" aria-label={mode.label} />
                    <span className="truncate">{d.name}</span>
                    {i < 9 ? <CommandShortcut>{formatHotkey(`Mod+${i + 1}` as "Mod+1")}</CommandShortcut> : null}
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
                    onSelect={run(() => navigate({ to: "/repos/$repoKey", params: { repoKey: param } }))}
                  >
                    <FolderGit2 aria-hidden />
                    <span className="truncate">Repo: {r.repo.repoFullPath}</span>
                  </CommandItem>
                );
              })}
            </CommandGroup>
          ) : null}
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
        </CommandList>
      </Command>
    </CommandDialog>
  );
}
