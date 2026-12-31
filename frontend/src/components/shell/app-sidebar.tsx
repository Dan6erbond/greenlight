import { useMutation, useQuery } from "@tanstack/react-query";
import { useFormatForDisplay } from "@tanstack/react-hotkeys";
import { createLink, Link, useParams } from "@tanstack/react-router";
import { ChevronRight, ChevronsUpDown, CircleCheckBig, FolderGit2, GripVertical, Keyboard, Menu, Pin, Plus, Power, Search, Settings, X } from "lucide-react";
import { useLocalStorage } from "usehooks-ts";
import { toast } from "sonner";
import { removable, useRemoveSidebarRepo } from "@/components/repos/repo-dialogs";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Kbd } from "@/components/ui/kbd";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
  useSidebar,
} from "@/components/ui/sidebar";
import { Sortable, SortableContent, SortableItem, SortableItemHandle } from "@/components/ui/sortable";
import { useOpenPages } from "@/hooks/use-pages";
import {
  type Account,
  type Dashboard,
  dashboardPage,
  dashboardsQuery,
  errorMessage,
  nativeContextMenu,
  type Page,
  pageKeyOf,
  type Platform,
  providersQuery,
  quitApp,
  reorderDashboardsMutation,
  repoPage,
  repoParamOf,
  settingsKeys,
  sidebarReposQuery,
} from "@/lib/api";
import { cn } from "@/lib/utils";
import { focusPane, openNewDashboard, setAddRepoOpen, openPalette, revealPane } from "@/stores/shell";
import { modeInfo } from "./dashboard-mode";
import { ThemeMenuToggle } from "./theme";
import { captionRegion } from "./title-bar";

/**
 * The app's sidebar: it reaches the top edge of the frameless window and
 * holds only content navigation, the dashboards and "New dashboard", with
 * the profile menu (accounts, theme, settings) at the bottom. It
 * collapses to icons (Ctrl+B, Cmd+B on macOS) and becomes a sheet at narrow
 * widths.
 */
export function AppSidebar({ platform }: { platform: Platform }) {
  const formatHotkey = useFormatForDisplay();
  return (
    <Sidebar collapsible="icon" className="group-data-[side=left]:border-r-0">
      <SidebarHeader className="gap-1 p-2 pt-0">
        {/* The window's title area: the app menu, then the app's name in a
            drag region. The menu sits beside the region, because native hit
            testing works on rectangles. Collapsed, only the menu fits. On
            macOS the traffic lights sit at the start, and collapsed the menu
            moves to its own row below them. */}
        <div className={cn("flex h-10 items-center", platform === "mac" && "group-data-[collapsible=icon]:h-auto group-data-[collapsible=icon]:pt-10")}>
          {platform === "mac" ? (
            <div className="h-full w-18 shrink-0 group-data-[collapsible=icon]:hidden" style={captionRegion} />
          ) : null}
          <AppMenu />
          <div
            className="flex h-full min-w-0 flex-1 items-center gap-2 pl-1 group-data-[collapsible=icon]:hidden"
            style={captionRegion}
          >
            <CircleCheckBig className="size-4 shrink-0 text-brand" aria-hidden />
            <span className="truncate text-xs font-medium">Greenlight</span>
          </div>
        </div>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton tooltip={`Search (${formatHotkey("Mod+K")})`} onClick={() => openPalette("commands")}>
              <Search aria-hidden />
              <span>Search</span>
              <Kbd className="ml-auto group-data-[collapsible=icon]:hidden">{formatHotkey("Mod+K")}</Kbd>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <DashboardsGroup />
        <RepositoriesGroup />
      </SidebarContent>
      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <ProfileMenu />
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
    </Sidebar>
  );
}

/**
 * The look of a page's button. The focused page is marked with a softer
 * accent than shadcn's full one, the other pages of its split with a lighter
 * one and the hovered button with the lightest.
 */
const pageButton =
  "hover:bg-sidebar-accent/25 active:bg-sidebar-accent/25 data-open:bg-sidebar-accent/40 data-open:hover:bg-sidebar-accent/40 data-active:bg-sidebar-accent/80 data-active:hover:bg-sidebar-accent/80";

/**
 * A sidebar link to a page. The router marks the main page's link as the
 * current page; `current` says so of the focused pane's page instead.
 */
const PageLink = createLink(({ current, ...props }: React.ComponentProps<"a"> & { current?: "page" | true }) => (
  <a {...props} aria-current={current} />
));

/**
 * Marks the links of the open pages, for pageButton and screen readers. The
 * main page's link focuses its pane, as there is nowhere to navigate.
 */
function useOpenMark() {
  const { main, panes, focused } = useOpenPages();
  const mainKey = main && pageKeyOf(main);
  const { repoKey } = useParams({ strict: false });
  // A repo's settings page counts as its page.
  const active = focused ? pageKeyOf(focused) : repoKey?.toLowerCase();
  const open = new Set(panes.map((p) => pageKeyOf(p.page)));
  return (page: Page) => {
    const key = pageKeyOf(page);
    const onClick = (e: React.MouseEvent) => {
      if (key !== mainKey) return focusPane(null);
      e.preventDefault();
      revealPane(key);
    };
    if (key === active) return { onClick, "data-active": true, current: "page" as const };
    return open.has(key) ? { onClick, "data-open": true, current: true as const } : { onClick };
  };
}

/** The app menu: what concerns the app as a whole. */
function AppMenu() {
  const formatHotkey = useFormatForDisplay();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="size-8 shrink-0" aria-label="App menu">
          <Menu aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-52">
        <DropdownMenuItem asChild>
          <Link to="/settings">
            <Settings aria-hidden />
            Settings
            <DropdownMenuShortcut>{formatHotkey("Mod+,")}</DropdownMenuShortcut>
          </Link>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => void quitApp()}>
          <Power aria-hidden />
          Quit Greenlight
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The dashboards from the settings database, in their stored order. Each has
 * the native "dashboard" context menu (open, edit, duplicate, delete) and Ctrl+1 to
 * Ctrl+9 for the first nine. They reorder by dragging the handle that shows
 * on hover and focus (always at narrow widths), or from the keyboard: focus
 * the handle, press Space, move with the arrow keys and press Space again. The sidebar sheet at narrow widths closes on navigation
 * (useCloseSidebarSheetOnNavigate), so the links need no handler for it.
 */
function DashboardsGroup() {
  const dashboards = useQuery(dashboardsQuery);
  const openMark = useOpenMark();
  const { isMobile, setOpenMobile } = useSidebar();
  const formatHotkey = useFormatForDisplay();
  const reorder = useMutation({
    ...reorderDashboardsMutation,
    // Show the new order at once; a refetch in flight would overwrite it, so
    // it is cancelled. On failure the stored order is read back.
    onMutate: async (ids, { client }) => {
      await client.cancelQueries({ queryKey: settingsKeys.dashboards, exact: true });
      const prev = client.getQueryData<Dashboard[]>(settingsKeys.dashboards);
      if (prev) client.setQueryData(settingsKeys.dashboards, ids.map((id) => prev.find((d) => d.id === id)).filter((d) => d !== undefined));
    },
    onError: (error, _ids, _ctx, { client }) => {
      void client.invalidateQueries({ queryKey: settingsKeys.dashboards, exact: true });
      toast.error("The new order could not be saved", { description: errorMessage(error) });
    },
  });

  return (
    <SidebarGroup>
      <SidebarGroupLabel>Dashboards</SidebarGroupLabel>
      <SidebarGroupAction title="New dashboard" onClick={() => openNewDashboard()}>
        <Plus aria-hidden />
        <span className="sr-only">New dashboard</span>
      </SidebarGroupAction>
      <SidebarGroupContent>
        <SidebarMenu>
          {dashboards.isPending ? (
            <>
              <SidebarMenuItem>
                <SidebarMenuSkeleton showIcon />
              </SidebarMenuItem>
              <SidebarMenuItem>
                <SidebarMenuSkeleton showIcon />
              </SidebarMenuItem>
            </>
          ) : dashboards.isError ? (
            <SidebarMenuItem>
              <p
                role="alert"
                className="px-2 py-1 text-xs text-danger group-data-[collapsible=icon]:hidden"
                title={errorMessage(dashboards.error)}
              >
                The dashboards could not be loaded.
              </p>
            </SidebarMenuItem>
          ) : (
            <Sortable
              value={dashboards.data}
              onValueChange={(ds) => reorder.mutate(ds.map((d) => d.id))}
              getItemValue={(d) => d.id}
              getItemLabel={(d) => d.name}
              flatCursor
            >
              <SortableContent withoutSlot>
                {dashboards.data.map((d, i) => {
                  const mode = modeInfo(d.mode);
                  const shortcut = i < 9 ? formatHotkey(`Mod+${i + 1}` as "Mod+1") : null;
                  return (
                    <SortableItem key={d.id} value={d.id} asChild style={nativeContextMenu("dashboard", d.id)}>
                      <SidebarMenuItem>
                        <SidebarMenuButton
                          asChild
                          tooltip={shortcut ? `${d.name} (${shortcut})` : d.name}
                          className={pageButton}
                        >
                          <PageLink
                            to="/dashboards/$dashboardId"
                            params={{ dashboardId: String(d.id) }}
                            {...openMark(dashboardPage(d.id))}
                          >
                            <mode.icon role="img" aria-label={mode.label} />
                            <span>{d.name}</span>
                          </PageLink>
                        </SidebarMenuButton>
                        <SortableItemHandle asChild>
                          <SidebarMenuAction showOnHover aria-label={`Move ${d.name}`}>
                            <GripVertical aria-hidden />
                          </SidebarMenuAction>
                        </SortableItemHandle>
                      </SidebarMenuItem>
                    </SortableItem>
                  );
                })}
              </SortableContent>
            </Sortable>
          )}
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip="New dashboard"
              className="text-sidebar-foreground/70"
              onClick={() => {
                // The dialog opens over the page, so the sheet goes first.
                if (isMobile) setOpenMobile(false);
                openNewDashboard();
              }}
            >
              <Plus aria-hidden />
              <span>New dashboard</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  );
}

/**
 * The "Repositories" group: every repo a dashboard pins and every repo added
 * directly, sorted by path, each opening its repo page. It collapses, and
 * remembers whether it is open. The "+" opens the repo search to add a repo
 * directly. A repo added directly that no dashboard pins can be removed
 * through the hover action or its native context menu; a pinned repo shows
 * a pin and stays while a dashboard pins it (its page names the dashboards).
 */
function RepositoriesGroup() {
  const repos = useQuery(sidebarReposQuery);
  const openMark = useOpenMark();
  const { isMobile, setOpenMobile } = useSidebar();
  const [open, setOpen] = useLocalStorage("greenlight:sidebar-repos-open", true);
  const remove = useRemoveSidebarRepo();
  const addRepo = () => {
    // The dialog opens over the page, so the sheet goes first.
    if (isMobile) setOpenMobile(false);
    setAddRepoOpen(true);
  };

  return (
    <Collapsible open={open} onOpenChange={setOpen} className="group/repos">
      <SidebarGroup>
        <SidebarGroupLabel asChild>
          <CollapsibleTrigger>
            <ChevronRight
              className="transition-transform group-data-[state=open]/repos:rotate-90 motion-reduce:transition-none"
              aria-hidden
            />
            Repositories
          </CollapsibleTrigger>
        </SidebarGroupLabel>
        <SidebarGroupAction title="Add repository" onClick={addRepo}>
          <Plus aria-hidden />
          <span className="sr-only">Add repository</span>
        </SidebarGroupAction>
        <CollapsibleContent>
          <SidebarGroupContent>
            <SidebarMenu>
              {repos.isPending ? (
                <SidebarMenuItem>
                  <SidebarMenuSkeleton showIcon />
                </SidebarMenuItem>
              ) : repos.isError ? (
                <SidebarMenuItem>
                  <p
                    role="alert"
                    className="px-2 py-1 text-xs text-danger group-data-[collapsible=icon]:hidden"
                    title={errorMessage(repos.error)}
                  >
                    The repositories could not be loaded.
                  </p>
                </SidebarMenuItem>
              ) : (
                repos.data.map((r) => {
                  const param = repoParamOf(r.repo);
                  const canRemove = removable(r);
                  const pinnedIn = r.dashboards.map((d) => d.name).join(", ");
                  return (
                    <SidebarMenuItem key={param} style={nativeContextMenu(canRemove ? "repo-removable" : "repo", param)}>
                      <SidebarMenuButton
                        asChild
                        tooltip={`${r.repo.repoFullPath} on ${r.repo.serverHost}`}
                        className={pageButton}
                      >
                        <PageLink
                          to="/repos/$repoKey"
                          params={{ repoKey: param }}
                          {...openMark(repoPage(r.repo))}
                        >
                          <FolderGit2 aria-hidden />
                          <span>{r.repo.repoFullPath}</span>
                        </PageLink>
                      </SidebarMenuButton>
                      {canRemove ? (
                        <SidebarMenuAction
                          showOnHover
                          aria-label={`Remove ${r.repo.repoFullPath} from the sidebar`}
                          title="Remove from the sidebar"
                          onClick={() => remove(r)}
                        >
                          <X aria-hidden />
                        </SidebarMenuAction>
                      ) : r.dashboards.length > 0 ? (
                        <SidebarMenuBadge title={`Pinned in ${pinnedIn}`}>
                          <Pin className="size-3.5" aria-label={`Pinned in ${pinnedIn}`} />
                        </SidebarMenuBadge>
                      ) : null}
                    </SidebarMenuItem>
                  );
                })
              )}
              {repos.data?.length === 0 ? (
                <SidebarMenuItem>
                  <SidebarMenuButton tooltip="Add repository" className="text-sidebar-foreground/70" onClick={addRepo}>
                    <Plus aria-hidden />
                    <span>Add repository</span>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ) : null}
            </SidebarMenu>
          </SidebarGroupContent>
        </CollapsibleContent>
      </SidebarGroup>
    </Collapsible>
  );
}

/**
 * The profile menu: the logged-in accounts Greenlight found, the theme and
 * the way to the settings, which also list the accounts in detail.
 */
function ProfileMenu() {
  const providers = useQuery(providersQuery);
  const { isMobile } = useSidebar();
  const accounts: (Account & { providerName: string })[] = (providers.data ?? []).flatMap((p) =>
    p.enabled ? p.servers.flatMap((s) => s.accounts.map((a) => ({ ...a, providerName: p.name }))) : [],
  );
  const primary = accounts.find((a) => a.active) ?? accounts[0];
  const formatHotkey = useFormatForDisplay();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <SidebarMenuButton
          size="lg"
          tooltip="Profile and theme"
          className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
        >
          <Avatar className="size-8 rounded-lg">
            <AvatarFallback className="rounded-lg">{initials(primary?.login)}</AvatarFallback>
          </Avatar>
          <div className="grid min-w-0 flex-1 text-left text-sm leading-tight">
            <span className="truncate font-medium">{primary?.login ?? "No account"}</span>
            <span className="truncate text-xs text-muted-foreground">
              {primary
                ? accounts.length > 1
                  ? `${primary.host} and ${accounts.length - 1} more`
                  : primary.host
                : providers.isPending
                  ? "Looking for accounts"
                  : "Log in with gh or glab"}
            </span>
          </div>
          <ChevronsUpDown className="ml-auto size-4" aria-hidden />
        </SidebarMenuButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        side={isMobile ? "bottom" : "right"}
        align="end"
        sideOffset={4}
        className="w-(--radix-dropdown-menu-trigger-width) min-w-60"
      >
        <DropdownMenuLabel className="text-xs text-muted-foreground">Accounts</DropdownMenuLabel>
        {accounts.length === 0 ? (
          <p className="px-2 pb-1.5 text-sm text-muted-foreground">
            {providers.isPending ? "Looking for accounts…" : "No logged-in accounts found."}
          </p>
        ) : (
          <DropdownMenuGroup>
            {accounts.map((a) => (
              <div key={`${a.provider}:${a.host}:${a.login}`} className="flex min-w-0 flex-col px-2 py-1">
                <span className="truncate text-sm">{a.login}</span>
                <span className="truncate text-xs text-muted-foreground">
                  {a.providerName}, {a.host}
                </span>
              </div>
            ))}
          </DropdownMenuGroup>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuLabel className="text-xs text-muted-foreground">Theme</DropdownMenuLabel>
        <ThemeMenuToggle />
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/settings">
            <Settings aria-hidden />
            Settings
            <DropdownMenuShortcut>{formatHotkey("Mod+,")}</DropdownMenuShortcut>
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => openPalette("commands")}>
          <Keyboard aria-hidden />
          Commands and shortcuts
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function initials(login: string | undefined): string {
  if (!login) return "?";
  return login.slice(0, 2).toUpperCase();
}
