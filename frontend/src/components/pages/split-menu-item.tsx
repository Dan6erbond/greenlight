import { Columns2 } from "lucide-react";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { openPalette } from "@/stores/shell";

/** The entry of a page's chevron menu that chooses a page to open beside it. */
export function SplitMenuItem() {
  return (
    <DropdownMenuItem onSelect={() => openPalette("split")}>
      <Columns2 aria-hidden />
      Open in split view…
    </DropdownMenuItem>
  );
}
