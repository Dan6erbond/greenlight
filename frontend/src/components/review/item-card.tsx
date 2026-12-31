import { ChevronRight, ExternalLink, Layers } from "lucide-react";
import { type ComponentProps, useRef, useState } from "react";
import { Card } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { type DashboardItem, type DashboardPR, domain } from "@/lib/api";
import { useRowKeys } from "./detail-button";
import { formatCount, plural } from "./format";
import { ListRow, RowList, useRowTabIndex } from "./list-navigation";
import { BrowserLink, MaybeLink, MyPRRow, ReviewingRow } from "./pr-row";
import { linesSplit, reviewSegments } from "./lines-progress";
import { type MarkViewed, MarkViewedButton } from "./mark-viewed-button";
import { ProgressRing, progressSegments } from "./progress";
import type { RowDetails } from "./row-details";
import { StackCard } from "./stack-card";

/** What the rows of a list open (see RowDetails), per pull request. */
type DetailsOf = (item: DashboardItem, pr: DashboardPR) => RowDetails;

/**
 * A list of review items in the order given. `showRepo` names each item's
 * repo, for lists that mix repos. `details` is what the figures of each pull
 * request open. `markViewed` runs the buttons that mark the counted files as
 * viewed.
 */
export function ItemList({ items, ...rest }: { items: DashboardItem[]; mode: string; showRepo: boolean; details: DetailsOf; markViewed: MarkViewed }) {
  const list = useRef<HTMLDivElement>(null);
  useRowKeys(list);
  return (
    <RowList ref={list} items={items} label="Pull requests" className="flex flex-col gap-3">
      {items.map((it) => (
        <ItemCard key={it.key} item={it} {...rest} />
      ))}
    </RowList>
  );
}

/**
 * One review item: a single pull request, or a stack with its
 * combined progress and its pull requests in order, bottom first. A stack
 * starts expanded; its header collapses it to the header and the combined
 * progress.
 */
export function ItemCard({
  item,
  mode,
  showRepo,
  details,
  markViewed,
}: {
  item: DashboardItem;
  mode: string;
  showRepo: boolean;
  details: DetailsOf;
  markViewed: MarkViewed;
}) {
  const [open, setOpen] = useState(true);
  const caps = item.repo.capabilities;
  const rowOf = (pr: DashboardPR) => ({ id: `${item.repo.key}#${pr.number}`, label: `#${pr.number} ${pr.title}` });
  const row = (pr: DashboardPR, repo?: { name: string; url: string }) =>
    mode === domain.DashboardMode.ModeMyPRs ? (
      <MyPRRow pr={pr} caps={caps} repo={repo} details={details(item, pr)} />
    ) : (
      <ReviewingRow
        pr={pr}
        caps={caps}
        repo={repo}
        details={details(item, pr)}
        action={
          <MarkViewedButton item={item} numbers={[pr.number]} files={pr.review?.totals.markableFiles ?? 0} markViewed={markViewed} />
        }
      />
    );
  if (!item.stack) {
    const pr = item.prs[0];
    if (!pr) return null;
    return (
      <Card className="gap-0 py-0">
        <ListRow {...rowOf(pr)} level={1} className="rounded-xl">
          {row(pr, showRepo ? { name: item.repo.fullPath, url: item.repo.url } : undefined)}
        </ListRow>
      </Card>
    );
  }

  const s = item.stack;
  const count = plural(item.prs.length, "pull request");
  const name = s.native && s.number > 0 ? `Stack #${s.number} of ${count}` : `Stack of ${count}`;
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="group/stack">
      <Card className="@container gap-0 py-0" role="rowgroup" aria-label={`${name}, bottom first`}>
        <ListRow
          id={`stack ${item.key}`}
          label={name}
          level={1}
          expanded={open}
          className="rounded-t-xl bg-muted/40 group-data-[state=closed]/stack:rounded-b-xl group-data-[state=open]/stack:border-b"
          cellClassName="flex flex-col gap-2 px-3 py-2.5 @3xl:flex-row @3xl:items-center @3xl:justify-between"
        >
          <div className="flex min-w-0 items-center gap-2">
            <StackCard
              item={item}
              trigger={
                <StackTrigger className="flex min-w-0 items-center gap-2 rounded-sm text-left focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none">
                  <ChevronRight
                    className="size-4 shrink-0 text-muted-foreground transition-transform group-data-[state=open]/stack:rotate-90"
                    aria-hidden
                  />
                  <Layers className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                  <span className="flex min-w-0 flex-col">
                    <span className="text-sm font-medium">
                      {name}
                    </span>
                    <span className="truncate text-xs text-muted-foreground">
                      onto {s.baseBranch}
                      {s.native ? "" : ", inferred from the branches"}
                    </span>
                  </span>
                </StackTrigger>
              }
            />
            {showRepo && item.prs[0] ? (
              details(item, item.prs[0]).repo(
                <MaybeLink url={item.repo.url} className="shrink-0 text-xs text-muted-foreground">
                  {item.repo.fullPath}
                </MaybeLink>,
              )
            ) : null}
            {s.url ? (
              <BrowserLink url={s.url} aria-keyshortcuts="O" title="Press O while the focus is on the stack" className="ml-1 shrink-0 text-xs">
                Open stack
                <ExternalLink className="size-3" aria-hidden />
              </BrowserLink>
            ) : null}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2">
            <StackProgress item={item} />
            {/* The stack's totals leave out the dimmed pull requests, and so does its button. */}
            <MarkViewedButton
              item={item}
              numbers={item.prs.filter((pr) => !pr.dimmed).map((pr) => pr.number)}
              files={item.review?.markableFiles ?? 0}
              markViewed={markViewed}
            />
          </div>
        </ListRow>
        <CollapsibleContent className="flex flex-col divide-y">
          {item.prs.map((pr) => (
            <ListRow key={pr.id || pr.number} {...rowOf(pr)} level={2} className="last:rounded-b-xl">
              {row(pr)}
            </ListRow>
          ))}
        </CollapsibleContent>
      </Card>
    </Collapsible>
  );
}

/** The button that expands and collapses a stack, which Enter presses while the stack's header has the focus. */
function StackTrigger(props: ComponentProps<typeof CollapsibleTrigger>) {
  return <CollapsibleTrigger tabIndex={useRowTabIndex()} aria-keyshortcuts="Enter" {...props} />;
}

/** The stack's combined progress: lines reviewed, or merge readiness. */
function StackProgress({ item }: { item: DashboardItem }) {
  if (item.review) {
    const t = item.review;
    return (
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <ProgressRing segments={reviewSegments(t, "lines", "Lines reviewed in the stack")} label="Lines reviewed in the stack" size={32} thickness={3} />
        <span title={linesSplit(t)}>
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
