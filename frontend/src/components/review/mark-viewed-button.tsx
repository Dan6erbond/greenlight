import { Eye, LoaderCircle } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { DashboardItem } from "@/lib/api";
import { formatCount, plural } from "./format";
import { useRowTabIndex } from "./list-navigation";

/** What marking files as viewed needs from the page that shows the items. */
export interface MarkViewed {
  /** Marks the counted files of the item's given pull requests as viewed. */
  mark: (item: DashboardItem, numbers: number[]) => void;
  /** How far marking any of them has come; undefined when it is not running. */
  running: (item: DashboardItem, numbers: number[]) => { done: number; total: number } | undefined;
}

/**
 * Marks the files that count as viewed without being so as viewed on the
 * forge, for one pull request or a stack. It names how many files that is,
 * and is absent when there are none or the server does not support it.
 */
export function MarkViewedButton({
  item,
  numbers,
  files,
  markViewed,
}: {
  item: DashboardItem;
  numbers: number[];
  files: number;
  markViewed: MarkViewed;
}) {
  const tabIndex = useRowTabIndex();
  if (!item.repo.capabilities.markViewed || files === 0) return null;
  const running = markViewed.running(item, numbers);
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          tabIndex={tabIndex}
          variant="outline"
          size="sm"
          className="w-fit"
          // aria-disabled keeps the focus and the tooltip while it runs.
          aria-disabled={running ? true : undefined}
          onClick={running ? undefined : () => markViewed.mark(item, numbers)}
        >
          {running ? <LoaderCircle className="animate-spin" aria-hidden /> : <Eye aria-hidden />}
          {running
            ? running.total > 0
              ? `Marking, ${formatCount(running.done)} of ${plural(running.total, "file")} done`
              : "Marking…"
            : `Mark ${plural(files, "file")} viewed`}
        </Button>
      </TooltipTrigger>
      <TooltipContent>
        Marks the unviewed files that are deleted, ignored or in a category that counts as progress as viewed on{" "}
        {item.repo.host}.
      </TooltipContent>
    </Tooltip>
  );
}
