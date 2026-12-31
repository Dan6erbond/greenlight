import { useQuery } from "@tanstack/react-query";
import { AppWindow } from "lucide-react";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { usePageActions } from "@/hooks/use-pages";
import { type Page, supportsWindowsQuery } from "@/lib/api";

/** The entry of a page's chevron menu that opens the page in a window of its own. */
export function WindowMenuItem({ page }: { page: Page }) {
  const { openInWindow } = usePageActions();
  const supported = useQuery(supportsWindowsQuery);
  if (!supported.data) return null;
  return (
    <DropdownMenuItem onSelect={() => openInWindow(page)}>
      <AppWindow aria-hidden />
      Open in new window
    </DropdownMenuItem>
  );
}
