import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Link, Outlet } from "@tanstack/react-router";
import { CircleCheckBig, LayoutDashboard, Settings } from "lucide-react";
import type { ReactNode } from "react";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";

export interface RouterContext {
  queryClient: QueryClient;
}

export const Route = createRootRouteWithContext<RouterContext>()({
  component: AppShell,
  notFoundComponent: () => <p className="text-muted-foreground">This page does not exist.</p>,
});

/**
 * A top bar link. Below the `sm` breakpoint only the icon shows (the label
 * stays for screen readers), so the bar fits a 360 pixel phone screen; the
 * link is at least 40 by 40 pixels at every width so it is easy to tap.
 */
function NavLink({ to, icon, children }: { to: "/" | "/settings"; icon: ReactNode; children: ReactNode }) {
  return (
    <Link
      to={to}
      activeOptions={{ exact: to === "/" }}
      className="inline-flex min-h-10 min-w-10 items-center justify-center gap-1.5 rounded-md px-2.5 text-sm text-muted-foreground transition-colors hover:bg-accent hover:text-accent-foreground focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none data-[status=active]:bg-accent data-[status=active]:text-foreground"
    >
      {icon}
      <span className="sr-only sm:not-sr-only">{children}</span>
    </Link>
  );
}

function AppShell() {
  return (
    <TooltipProvider>
      {/* dvh rather than vh, so mobile browser toolbars do not hide the bottom. */}
      <div className="flex h-dvh flex-col bg-background text-foreground">
        <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b px-3 sm:justify-start sm:gap-4 sm:px-4">
          <Link
            to="/"
            className="flex min-h-10 min-w-0 items-center gap-2 rounded-md font-semibold tracking-tight focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
          >
            <CircleCheckBig className="size-5 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden />
            <span className="truncate">Greenlight</span>
          </Link>
          <nav aria-label="Main" className="flex shrink-0 items-center gap-1">
            <NavLink to="/" icon={<LayoutDashboard className="size-4" aria-hidden />}>
              Dashboards
            </NavLink>
            <NavLink to="/settings" icon={<Settings className="size-4" aria-hidden />}>
              Settings
            </NavLink>
          </nav>
        </header>
        {/* The content scrolls here, not in the document. The router restores
            this element's position on back and forward through its
            data-scroll-restoration-id, and resets it on new navigations
            (scrollToTopSelectors in router.tsx). */}
        <main data-scroll-restoration-id="main" className="min-h-0 flex-1 overflow-auto p-4 sm:p-6">
          <Outlet />
        </main>
      </div>
      <Toaster />
    </TooltipProvider>
  );
}
