import { useQuery } from "@tanstack/react-query";
import { useFormatForDisplay } from "@tanstack/react-hotkeys";
import { Link } from "@tanstack/react-router";
import { ChevronsUpDown, CircleCheckBig, Keyboard, Plus, Search, Settings } from "lucide-react";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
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
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSkeleton,
  useSidebar,
} from "@/components/ui/sidebar";
import {
  type Account,
  dashboardsQuery,
  errorMessage,
  nativeContextMenu,
  type Platform,
  providersQuery,
  store,
} from "@/lib/api";
import { setNewDashboardOpen, setPaletteOpen } from "@/stores/shell";
import { modeInfo } from "./dashboard-mode";
import { themes, useSetTheme } from "./theme";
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
        {/* The window's title area: the app's name, and a drag region. On
            macOS the traffic lights sit at its start. */}
        <div
          className="flex h-10 items-center gap-2 px-2 group-data-[collapsible=icon]:px-0 group-data-[collapsible=icon]:justify-center"
          style={captionRegion}
        >
          {platform === "mac" ? <div className="w-16 shrink-0 group-data-[collapsible=icon]:hidden" /> : null}
          <CircleCheckBig className="size-4 shrink-0 text-brand" aria-hidden />
          <span className="truncate text-xs font-medium group-data-[collapsible=icon]:hidden">Greenlight</span>
        </div>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton tooltip={`Search (${formatHotkey("Mod+K")})`} onClick={() => setPaletteOpen(true)}>
              <Search aria-hidden />
              <span>Search</span>
              <Kbd className="ml-auto group-data-[collapsible=icon]:hidden">{formatHotkey("Mod+K")}</Kbd>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <DashboardsGroup />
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
 * The dashboards from the settings database, in their stored order. Each has
 * the native "dashboard" context menu (open, delete) and Ctrl+1 to Ctrl+9 for
 * the first nine. The sidebar sheet at narrow widths closes on navigation
 * (useCloseSidebarSheetOnNavigate), so the links need no handler for it.
 */
function DashboardsGroup() {
  const dashboards = useQuery(dashboardsQuery);
  const { isMobile, setOpenMobile } = useSidebar();
  const formatHotkey = useFormatForDisplay();

  return (
    <SidebarGroup>
      <SidebarGroupLabel>Dashboards</SidebarGroupLabel>
      <SidebarGroupAction title="New dashboard" onClick={() => setNewDashboardOpen(true)}>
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
            dashboards.data.map((d, i) => {
              const mode = modeInfo(d.mode);
              const shortcut = i < 9 ? formatHotkey(`Mod+${i + 1}` as "Mod+1") : null;
              return (
                <SidebarMenuItem key={d.id} style={nativeContextMenu("dashboard", d.id)}>
                  <SidebarMenuButton asChild tooltip={shortcut ? `${d.name} (${shortcut})` : d.name}>
                    <Link
                      to="/dashboards/$dashboardId"
                      params={{ dashboardId: String(d.id) }}
                      activeProps={{ "data-active": true }}
                    >
                      <mode.icon role="img" aria-label={mode.label} />
                      <span>{d.name}</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              );
            })
          )}
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip="New dashboard"
              className="text-sidebar-foreground/70"
              onClick={() => {
                // The dialog opens over the page, so the sheet goes first.
                if (isMobile) setOpenMobile(false);
                setNewDashboardOpen(true);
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
  const { theme, setTheme } = useSetTheme();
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
        {/* Menu radio items, so the arrow keys reach the theme like the
            other entries. */}
        <DropdownMenuRadioGroup value={theme} onValueChange={(value) => setTheme(value as store.Theme)}>
          {themes.map(({ value, label, icon: Icon }) => (
            <DropdownMenuRadioItem key={value} value={value}>
              <Icon aria-hidden />
              {label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem asChild>
          <Link to="/settings">
            <Settings aria-hidden />
            Settings
            <DropdownMenuShortcut>{formatHotkey("Mod+,")}</DropdownMenuShortcut>
          </Link>
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setPaletteOpen(true)}>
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
