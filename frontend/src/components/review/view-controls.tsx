import { Check, FilePen, Inbox } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Toggle } from "@/components/ui/toggle";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { domain } from "@/lib/api";
import { reviewFilters, sortsByMode } from "./options";

/**
 * The filter ("Reviewing" only), sort and drafts toggle of a list of review
 * items. It shows the values it is given and reports changes; where they
 * are kept (URL, settings) is the caller's business.
 */
export function ViewControls({
  mode,
  filter,
  sort,
  showDrafts,
  onFilterChange,
  onSortChange,
  onShowDraftsChange,
}: {
  mode: string;
  filter: string;
  sort: string;
  showDrafts: boolean;
  onFilterChange: (filter: domain.Filter) => void;
  onSortChange: (sort: domain.Sort) => void;
  onShowDraftsChange: (show: boolean) => void;
}) {
  const reviewing = mode === domain.DashboardMode.ModeReviewing;
  const sorts = sortsByMode[mode] ?? [];
  return (
    // Laid out against its own width (a container), so it fits a narrow panel as well as a page.
    <div className="@container">
    <div className="flex flex-col gap-2 @2xl:flex-row @2xl:items-center">
      {reviewing ? (
        <ToggleGroup
          type="single"
          variant="outline"
          spacing={1}
          value={filter}
          onValueChange={(f) => {
            if (f) onFilterChange(f as domain.Filter);
          }}
          aria-label="Filter"
          className="w-full flex-wrap @2xl:w-auto"
        >
          {reviewFilters.map((f) => (
            <ToggleGroupItem key={f.value} value={f.value} className="h-10 flex-1 basis-auto @2xl:flex-none" title={f.description}>
              {f.label}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      ) : null}
      <div className="flex flex-wrap items-center gap-2 @2xl:ml-auto">
        {sorts.length > 1 ? (
          <Select value={sort} onValueChange={(s) => onSortChange(s as domain.Sort)}>
            <SelectTrigger className="h-10 min-w-40" aria-label="Sort">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {sorts.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : sorts[0] ? (
          <span className="text-sm text-muted-foreground">Sorted by {sorts[0].label.toLowerCase()}</span>
        ) : null}
        <Toggle
          variant="outline"
          className="h-10"
          pressed={showDrafts}
          onPressedChange={onShowDraftsChange}
          aria-label="Show drafts"
        >
          {/* A check while drafts are shown, so the state reads without relying on colour. */}
          {showDrafts ? <Check aria-hidden /> : <FilePen aria-hidden />}
          Drafts
        </Toggle>
      </div>
    </div>
    </div>
  );
}

/**
 * What to do when a list of review items is empty: names why, in the terms
 * of the mode and filter, and offers the filter or drafts switch that would
 * show more. scope names the repos the list covers, as it reads after "in"
 * ("these repos" by default, "this repo" on a repo page).
 */
export function EmptyItems({
  mode,
  filter,
  scope = "these repos",
  showDrafts,
  onFilterChange,
  onShowDraftsChange,
}: {
  mode: string;
  filter: string;
  scope?: string;
  showDrafts: boolean;
  onFilterChange: (filter: domain.Filter) => void;
  onShowDraftsChange: (show: boolean) => void;
}) {
  const reviewing = mode === domain.DashboardMode.ModeReviewing;
  const draftsHint = showDrafts ? "" : " Drafts are hidden; the Drafts toggle shows them.";
  let title: string;
  let description: string;
  if (!reviewing) {
    title = "None of your pull requests is open";
    description = `You have no open pull requests in ${scope}.${draftsHint}`;
  } else if (filter === domain.Filter.FilterNeedsMyReview) {
    title = "Nothing needs your review";
    description = `No open pull request in ${scope} asks for your review or is assigned to you. "Not mine" shows everything you could review.${draftsHint}`;
  } else if (filter === domain.Filter.FilterNotMine) {
    title = "Nothing to review";
    description = `There are no open pull requests by other people in ${scope}.${draftsHint}`;
  } else {
    title = "No open pull requests";
    description = `There are no open pull requests in ${scope}.${draftsHint}`;
  }
  const offerNotMine = reviewing && filter === domain.Filter.FilterNeedsMyReview;
  return (
    <Empty className="border">
      <EmptyHeader>
        <EmptyMedia variant="icon">
          <Inbox aria-hidden />
        </EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{description}</EmptyDescription>
      </EmptyHeader>
      {offerNotMine || !showDrafts ? (
        <EmptyContent className="flex-row flex-wrap justify-center">
          {offerNotMine ? (
            <Button variant="outline" className="h-10" onClick={() => onFilterChange(domain.Filter.FilterNotMine)}>
              Show "Not mine"
            </Button>
          ) : null}
          {!showDrafts ? (
            <Button variant="outline" className="h-10" onClick={() => onShowDraftsChange(true)}>
              Show drafts
            </Button>
          ) : null}
        </EmptyContent>
      ) : null}
    </Empty>
  );
}
