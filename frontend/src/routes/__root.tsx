import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { AppSidebar } from "@/components/shell/app-sidebar";
import { CommandPalette } from "@/components/shell/command-palette";
import { DashboardSheet } from "@/components/dashboards/dashboard-sheet";
import { DeleteDashboardDialog, useDashboardMenu } from "@/components/shell/dashboard-dialogs";
import { AddRepoDialog, useRepoMenu } from "@/components/repos/repo-dialogs";
import { useCloseSidebarSheetOnNavigate, useShellShortcuts } from "@/components/shell/shortcuts";
import { useStoredTheme } from "@/components/shell/theme";
import { TitleBar } from "@/components/shell/title-bar";
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import { useQuery } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { useNeedsYouBadge } from "@/components/dashboards/headlines";
import { dashboardsQuery, onPlatformKnown, platform } from "@/lib/api";
import { NuqsAdapter } from "@/lib/nuqs-adapter";
import { useWindowSync } from "@/hooks/use-pages";

export interface RouterContext {
  queryClient: QueryClient;
}

export const Route = createRootRouteWithContext<RouterContext>()({
  component: AppShell,
  notFoundComponent: () => <p className="text-muted-foreground">This page does not exist.</p>,
});

/** shadcn's sidebar stores its open state in this cookie; read it back at start. */
function sidebarWasOpen(): boolean {
  return !document.cookie.split("; ").includes("sidebar_state=false");
}

/**
 * The desktop shell: the sidebar reaching to the top of the frameless window,
 * and beside it the title bar and the content, which sits on its own layer
 * with a rounded top-left corner like the system's own apps.
 */
function AppShell() {
  useStoredTheme();
  const currentPlatform = useSyncExternalStore(onPlatformKnown, platform);
  return (
    <NuqsAdapter>
      <TooltipProvider>
        <SidebarProvider defaultOpen={sidebarWasOpen()} className="h-dvh min-h-0">
          <ShellHooks />
          <AppSidebar platform={currentPlatform} />
          <SidebarInset className="min-w-0 bg-transparent">
            <TitleBar platform={currentPlatform} />
            {/* The content scrolls here, not in the document. The router
                restores this element's position on back and forward through
                its data-scroll-restoration-id, and resets it on new navigations
                (scrollToTopSelectors in router.tsx). It is positioned, so the
                absolutely positioned inputs Radix hides beside its switches and
                radio groups scroll with it instead of making the document taller.
                A split view fills it, and its panes scroll by themselves. */}
            <div
              data-scroll-restoration-id="main"
              className="relative min-h-0 flex-1 overflow-auto border-t bg-layer p-4 select-text has-data-[slot=split-view]:overflow-hidden has-data-[slot=split-view]:p-0 sm:p-6 md:rounded-tl-lg md:border-l"
            >
              <Outlet />
            </div>
          </SidebarInset>
          <CommandPalette />
          <DashboardSheet />
          <DeleteDashboardDialog />
          <AddRepoDialog />
        </SidebarProvider>
        <Toaster />
      </TooltipProvider>
    </NuqsAdapter>
  );
}

/**
 * The shortcuts, the native menu listeners, closing the sidebar sheet on
 * navigation and following the other windows, which need the router and the
 * sidebar, and the taskbar badge.
 */
function ShellHooks() {
  useShellShortcuts();
  useCloseSidebarSheetOnNavigate();
  useDashboardMenu();
  useRepoMenu();
  useWindowSync();
  const dashboards = useQuery(dashboardsQuery);
  useNeedsYouBadge(dashboards.data ?? []);
  return null;
}
