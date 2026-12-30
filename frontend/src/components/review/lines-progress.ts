import type { CategoryTotals, ReviewTotals } from "@/lib/api";
import { asCategoryColor } from "@/lib/category-colors";
import { formatCount, plural } from "./format";
import type { ProgressSegment } from "./progress";

/**
 * The segments of a "lines reviewed" or "files viewed" display. First what is
 * filled: the part viewed in the progress colour, then the files that count
 * as viewed without being so, each category in its colour and the deleted
 * files in a neutral one. Then what is left, on the bare track: the
 * categories that do not count as progress and the other files. Each has a
 * tooltip with its count ("Tests: 80 lines count as viewed").
 */
export function reviewSegments(t: ReviewTotals, unit: "lines" | "files", label: string): ProgressSegment[] {
  const lines = unit === "lines";
  const noun = lines ? "line" : "file";
  const whole = lines ? t.lines : t.files;
  // Nothing to view is complete.
  if (whole === 0) return [{ id: "viewed", value: 1, tone: "success", label, tooltip: `No ${noun}s to review` }];

  const complete = (lines ? t.remainingLines : t.remainingFiles) === 0;
  const segments: ProgressSegment[] = [];
  const add = (n: number, s: Omit<ProgressSegment, "value">) => {
    if (n > 0) segments.push({ ...s, value: n / whole });
  };
  const viewed = lines ? t.viewedLines : t.viewedFiles;
  add(viewed, { id: "viewed", tone: complete ? "success" : "progress", label, tooltip: `${plural(viewed, noun)} viewed` });

  const categories = t.categories ?? [];
  for (const c of categories) {
    const n = lines ? c.countedLines : c.countedFiles;
    add(n, {
      id: categoryId(c, "counted"),
      tone: `category-${asCategoryColor(c.color)}`,
      label: `${c.name}, counted as viewed`,
      tooltip: `${c.name}: ${plural(n, noun)} ${n === 1 ? "counts" : "count"} as viewed`,
    });
  }
  const deleted = lines ? t.deletedLines : t.deletedFiles;
  add(deleted, {
    id: "deleted",
    tone: "deleted",
    label: "Deleted files, counted as viewed",
    tooltip: `Deleted files: ${plural(deleted, noun)} ${deleted === 1 ? "counts" : "count"} as viewed`,
  });

  let other = lines ? t.remainingLines : t.remainingFiles;
  for (const c of categories) {
    const n = lines ? c.remainingLines : c.remainingFiles;
    other -= n;
    add(n, { id: categoryId(c, "left"), tone: "track", label: `${c.name} left`, tooltip: `${c.name}: ${plural(n, noun)} left`, pending: true });
  }
  add(other, { id: "other", tone: "track", label: "Other files left", tooltip: `Other files: ${plural(other, noun)} left`, pending: true });
  return segments;
}

/**
 * A segment id that keeps categories of the same name apart, which repos may
 * give another colour or switch.
 */
function categoryId(c: CategoryTotals, part: "counted" | "left"): string {
  return `category:${c.key}:${c.color}:${c.countsAsProgress}:${part}`;
}

/** "a, b and c", in English like the texts around it. */
const list = new Intl.ListFormat("en-GB", { type: "conjunction" });

/**
 * The lines left and the lines that count as viewed, split by category, for
 * a tooltip: "120 lines left, of which 5 in Docs. 80 lines in Tests count as
 * viewed." Undefined when no line is either.
 */
export function linesSplit(t: ReviewTotals): string | undefined {
  const out: string[] = [];
  const categories = t.categories ?? [];
  if (t.remainingLines > 0) {
    const parts = categories.filter((c) => c.remainingLines > 0).map((c) => `${formatCount(c.remainingLines)} in ${c.name}`);
    out.push(`${plural(t.remainingLines, "line")} left${parts.length > 0 ? `, of which ${list.format(parts)}` : ""}.`);
  }
  if (t.countedLines > 0) {
    const parts = categories.filter((c) => c.countedLines > 0).map((c) => `${plural(c.countedLines, "line")} in ${c.name}`);
    if (t.deletedLines > 0) parts.push(`${plural(t.deletedLines, "line")} in deleted files`);
    out.push(`${list.format(parts)} ${t.countedLines === 1 ? "counts" : "count"} as viewed.`);
  }
  return out.length > 0 ? out.join(" ") : undefined;
}

/** "3 of 129 files viewed, 40 more count as viewed": the files really viewed, then those only counted. */
export function filesViewed(t: ReviewTotals): string {
  const counted = t.countedFiles > 0 ? `, ${formatCount(t.countedFiles)} more ${t.countedFiles === 1 ? "counts" : "count"} as viewed` : "";
  return `${formatCount(t.viewedFiles)} of ${plural(t.files, "file")} viewed${counted}`;
}
