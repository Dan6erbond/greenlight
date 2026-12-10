import type { ReactNode } from "react";
import { Card } from "@/components/ui/card";
import type { MyPRsHeader, ReviewingHeader } from "@/lib/api";
import { formatCount, formatMinutes, percent, plural } from "./format";
import { linesLeftSplit, reviewSegments } from "./lines-progress";
import { ProgressRing, progressSegments } from "./progress";

/**
 * The totals above a list of review items (a dashboard, later a repo page):
 * the overall progress as a large circle and the headline numbers of the
 * mode. It takes the view's header of whichever mode is shown.
 */
export function TotalsHeader({ reviewing, myPrs }: { reviewing?: ReviewingHeader | null; myPrs?: MyPRsHeader | null }) {
  if (reviewing) return <ReviewingTotals h={reviewing} />;
  if (myPrs) return <MyPRsTotals h={myPrs} />;
  return null;
}

function Stat({ value, label, tone, title }: { value: ReactNode; label: string; tone?: string; title?: string }) {
  return (
    <div className="flex min-w-0 flex-col" title={title}>
      <span className={`text-xl font-semibold tabular-nums ${tone ?? ""}`}>{value}</span>
      <span className="text-xs text-muted-foreground">{label}</span>
    </div>
  );
}

function Frame({ ring, headline, children }: { ring: ReactNode; headline: string; children: ReactNode }) {
  return (
    <Card className="@container gap-0 py-4">
      <div className="flex flex-col gap-4 px-4 @md:flex-row @md:items-center">
        <div className="flex items-center gap-3">
          {ring}
          <p className="max-w-56 text-sm text-muted-foreground @md:hidden">{headline}</p>
        </div>
        <div className="flex min-w-0 flex-1 flex-col gap-3">
          <p className="hidden text-sm text-muted-foreground @md:block">{headline}</p>
          <div className="grid grid-cols-2 gap-x-4 gap-y-3 @lg:grid-cols-4">{children}</div>
        </div>
      </div>
    </Card>
  );
}

function ReviewingTotals({ h }: { h: ReviewingHeader }) {
  const t = h.totals;
  const headline =
    h.prCount === 0
      ? "Nothing to review in this view."
      : t.remainingLines === 0
        ? `All ${plural(t.lines, "line")} reviewed.`
        : h.remainingLines === 0
          ? `Everything in the estimate is reviewed; ${linesLeftSplit(t)}.`
          : `${percent(t.linesProgress)}% of ${plural(t.lines, "line")} reviewed, about ${formatMinutes(h.estimateMinutes)} left at ${formatCount(h.readingPace)} lines an hour.`;
  // The headline counts only the lines in the estimate; the tooltip has
  // every line left with the split by file category.
  const leftOut = t.remainingLines - h.remainingLines;
  return (
    <Frame ring={<ProgressRing segments={reviewSegments(t, "lines", "Lines reviewed in this view")} label="Lines reviewed in this view" size={72} thickness={6} />} headline={headline}>
      <Stat
        value={formatCount(h.remainingLines)}
        label={`lines left${leftOut > 0 ? ` (plus ${formatCount(leftOut)} not in the estimate)` : ""}, ${formatCount(h.remainingFiles)} files`}
        title={t.remainingLines > 0 ? linesLeftSplit(t) : undefined}
      />
      <Stat value={formatCount(h.prCount)} label={h.prCount === 1 ? "pull request" : "pull requests"} />
      <Stat
        value={formatCount(h.authorRepliedCount)}
        label={h.authorRepliedCount === 1 ? "with an author reply" : "with author replies"}
        tone={h.authorRepliedCount > 0 ? "text-info" : undefined}
      />
      <Stat
        value={formatCount(h.reReviewCount)}
        label="changed since your review"
        tone={h.reReviewCount > 0 ? "text-warning" : undefined}
      />
    </Frame>
  );
}

function MyPRsTotals({ h }: { h: MyPRsHeader }) {
  const headline =
    h.prCount === 0
      ? "None of your pull requests is open in this view."
      : `${plural(h.needYouCount, "pull request needs", "pull requests need")} you, ${formatCount(h.waitingOnReviewersCount)} ${
          h.waitingOnReviewersCount === 1 ? "is" : "are"
        } waiting on reviewers.`;
  return (
    <Frame ring={<ProgressRing segments={progressSegments(h.readiness, "Merge readiness of your pull requests")} label="Merge readiness of your pull requests" size={72} thickness={6} />} headline={headline}>
      <Stat value={formatCount(h.needYouCount)} label="need you" tone={h.needYouCount > 0 ? "text-danger" : undefined} />
      <Stat value={formatCount(h.waitingOnReviewersCount)} label="waiting on reviewers" />
      <Stat value={formatCount(h.readyCount)} label="ready" tone={h.readyCount > 0 ? "text-success" : undefined} />
      <Stat value={formatCount(h.prCount)} label={h.prCount === 1 ? "pull request" : "pull requests"} />
    </Frame>
  );
}
