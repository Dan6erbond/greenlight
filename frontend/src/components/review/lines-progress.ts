import type { ReviewTotals } from "@/lib/api";
import { asCategoryColor } from "@/lib/category-colors";
import { formatCount, plural } from "./format";
import type { ProgressSegment } from "./progress";

type Unit = "lines" | "files";

/**
 * The segments of a "lines reviewed" or "files viewed" display: the part
 * done in the progress colour, then what is left in each file category in
 * its colour, then the uncategorized rest on the bare track. Each has a
 * tooltip with its count ("Tests: 80 lines left"). Without categories it is
 * the one "done" segment.
 */
export function reviewSegments(t: ReviewTotals, unit: Unit, label: string): ProgressSegment[] {
  const lines = unit === "lines";
  const whole = lines ? t.lines : t.files;
  const done = lines ? t.linesProgress : t.filesProgress;
  const noun = lines ? "line" : "file";
  const first: ProgressSegment = {
    value: done,
    tone: done >= 1 ? "success" : "progress",
    label,
    tooltip: lines ? `${plural(t.viewedLines, "line")} reviewed` : `${plural(t.viewedFiles, "file")} viewed`,
  };
  const left = (c: { remainingLines: number; remainingFiles: number }) => (lines ? c.remainingLines : c.remainingFiles);
  const categories = (t.categories ?? []).filter((c) => left(c) > 0);
  if (categories.length === 0 || whole <= 0) return [first];
  const segments: ProgressSegment[] = [first];
  let categorized = 0;
  for (const c of categories) {
    categorized += left(c);
    segments.push({
      value: left(c) / whole,
      tone: `category-${asCategoryColor(c.color)}`,
      label: `${c.name} left`,
      tooltip: `${c.name}: ${plural(left(c), noun)} left`,
      pending: true,
    });
  }
  const rest = left(t) - categorized;
  if (rest > 0) {
    segments.push({
      value: rest / whole,
      tone: "track",
      label: "Other files left",
      tooltip: `Other files: ${plural(rest, noun)} left`,
      pending: true,
    });
  }
  return segments;
}

/**
 * The lines left with the split by category, for a tooltip: "120 lines
 * left, of which 80 in Tests". Categories left out of the estimate say so.
 */
export function linesLeftSplit(t: ReviewTotals): string {
  const all = `${plural(t.remainingLines, "line")} left`;
  const parts = (t.categories ?? [])
    .filter((c) => c.remainingLines > 0)
    .map((c) => `${formatCount(c.remainingLines)} in ${c.name}${c.countInEstimate ? "" : " (not in the estimate)"}`);
  if (parts.length === 0) return all;
  const last = parts.pop();
  return `${all}, of which ${parts.length > 0 ? `${parts.join(", ")} and ${last}` : last}`;
}
