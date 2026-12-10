import { ExternalLink, Layers } from "lucide-react";
import { Card } from "@/components/ui/card";
import { type DashboardItem, domain } from "@/lib/api";
import { formatCount, plural } from "./format";
import { MyPRRow, ReviewingRow, BrowserLink } from "./pr-row";
import { ProgressRing, progressSegments } from "./progress";

/**
 * A list of review items in the order given. `showRepo` names each item's
 * repo, for lists that mix repos.
 */
export function ItemList({ items, mode, showRepo }: { items: DashboardItem[]; mode: string; showRepo: boolean }) {
  return (
    <ul className="flex flex-col gap-3">
      {items.map((it) => (
        <li key={it.key}>
          <ItemCard item={it} mode={mode} showRepo={showRepo} />
        </li>
      ))}
    </ul>
  );
}

/**
 * One review item: a single pull request, or a stack with its
 * combined progress and its pull requests in order, bottom first.
 */
export function ItemCard({ item, mode, showRepo }: { item: DashboardItem; mode: string; showRepo: boolean }) {
  const Row = mode === domain.DashboardMode.ModeMyPRs ? MyPRRow : ReviewingRow;
  const caps = item.repo.capabilities;
  if (!item.stack) {
    const pr = item.prs[0];
    if (!pr) return null;
    return (
      <Card className="gap-0 py-0">
        <Row pr={pr} caps={caps} repo={showRepo ? item.repo.fullPath : undefined} />
      </Card>
    );
  }

  const s = item.stack;
  return (
    <Card className="@container gap-0 py-0" aria-label={`Stack of ${plural(item.prs.length, "pull request")}`}>
      <div className="flex flex-col gap-2 border-b bg-muted/40 px-3 py-2.5 @md:flex-row @md:items-center @md:justify-between">
        <div className="flex min-w-0 items-center gap-2">
          <Layers className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <div className="flex min-w-0 flex-col">
            <span className="text-sm font-medium">
              {s.native && s.number > 0 ? `Stack #${s.number}` : "Stack"} of {plural(item.prs.length, "pull request")}
            </span>
            <span className="truncate text-xs text-muted-foreground">
              {showRepo ? `${item.repo.fullPath}, ` : ""}onto {s.baseBranch}
              {s.native ? "" : ", inferred from the branches"}
            </span>
          </div>
          {s.url ? (
            <BrowserLink url={s.url} className="ml-1 shrink-0 text-xs">
              Open stack
              <ExternalLink className="size-3" aria-hidden />
            </BrowserLink>
          ) : null}
        </div>
        <StackProgress item={item} />
      </div>
      <ol className="flex flex-col divide-y" aria-label="Pull requests, bottom first">
        {item.prs.map((pr) => (
          <li key={pr.id || pr.number}>
            <Row pr={pr} caps={caps} />
          </li>
        ))}
      </ol>
    </Card>
  );
}

/** The stack's combined progress: lines reviewed, or merge readiness. */
function StackProgress({ item }: { item: DashboardItem }) {
  if (item.review) {
    const t = item.review;
    return (
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <ProgressRing segments={progressSegments(t.linesProgress, "Lines reviewed in the stack")} label="Lines reviewed in the stack" size={32} thickness={3} />
        <span>
          {t.remainingLines === 0
            ? "Nothing left to review"
            : `${formatCount(t.remainingLines)} of ${formatCount(t.lines)} lines left in the stack`}
        </span>
      </div>
    );
  }
  if (item.readiness) {
    const r = item.readiness;
    return (
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <ProgressRing segments={progressSegments(r.readiness, "Merge readiness of the stack")} label="Merge readiness of the stack" size={32} thickness={3} />
        <span>
          {formatCount(r.readyCount)} of {plural(r.prCount, "pull request")} ready
          {r.readyToMerge ? ", the bottom one can merge" : ""}
        </span>
      </div>
    );
  }
  return null;
}
