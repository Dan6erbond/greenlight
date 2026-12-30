import { cn } from "cn";
import { Progress as ProgressPrimitive } from "radix-ui";
import type { ReactNode } from "react";
import {
  CircularProgress,
  CircularProgressIndicator,
  CircularProgressRange,
  CircularProgressTrack,
  CircularProgressValueText,
} from "@/components/ui/circular-progress";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { type CategoryColor, categoryBg, categoryText } from "@/lib/category-colors";
import { percent } from "./format";

/**
 * The colour of a progress segment, from the theme's tokens: a status
 * colour, a file category's palette tone, the neutral one of deleted files,
 * or "track", which leaves the
 * unfilled track showing (for a part that only needs its tooltip).
 */
export type SegmentTone = "progress" | "success" | "warning" | "danger" | "info" | "deleted" | "track" | `category-${CategoryColor}`;

/**
 * One part of a progress display. `value` is its share of the whole, from 0
 * to 1; `id` tells it apart from the others of its display; `label` names it for screen readers and `tooltip` (default: the label
 * with its share) is shown on hover. A display is a list of segments so that
 * parts can have their own colours, for example the lines that count as
 * viewed per file category; each segment is drawn after the ones before it.
 * A `pending` segment is what is still left: it has a tooltip but does not
 * count towards the share done, so it takes the "track" tone.
 */
export interface ProgressSegment {
  id: string;
  value: number;
  tone: SegmentTone;
  label: string;
  tooltip?: string;
  pending?: boolean;
}

/** A display with one segment: `ratio` done, in the progress colour (success once complete). */
export function progressSegments(ratio: number, label: string): ProgressSegment[] {
  return [{ id: "done", value: ratio, tone: ratio >= 1 ? "success" : "progress", label }];
}

const ringTones: Record<string, string> = {
  progress: "text-brand",
  success: "text-success",
  warning: "text-warning",
  danger: "text-danger",
  info: "text-info",
  deleted: "text-progress-deleted",
  track: "text-transparent",
  ...Object.fromEntries(Object.entries(categoryText).map(([c, cls]) => [`category-${c}`, cls])),
};

const barTones: Record<string, string> = {
  progress: "bg-brand",
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-danger",
  info: "bg-info",
  deleted: "bg-progress-deleted",
  track: "bg-transparent",
  ...Object.fromEntries(Object.entries(categoryBg).map(([c, cls]) => [`category-${c}`, cls])),
};

/**
 * The share done: the segments that are not pending. Rounded, so that shares
 * that add up to the whole make exactly 1.
 */
function total(segments: ProgressSegment[]): number {
  const sum = segments.reduce((sum, s) => sum + (s.pending ? 0 : s.value), 0);
  return Math.min(1, Math.round(sum * 1e9) / 1e9);
}

/**
 * A segment's shape with its tooltip, which closes as soon as the pointer
 * leaves, so that moving on to the next segment shows that one's.
 */
function WithTooltip({ segment, children }: { segment: ProgressSegment; children: ReactNode }) {
  return (
    <Tooltip disableHoverableContent>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent>{segment.tooltip ?? `${segment.label}: ${percent(segment.value)}%`}</TooltipContent>
    </Tooltip>
  );
}

/**
 * The segments with where each starts (the sum of the ones before it), cut
 * so that together they never pass the whole, and empty ones left out.
 */
function placed(segments: ProgressSegment[]): (ProgressSegment & { start: number })[] {
  const out: (ProgressSegment & { start: number })[] = [];
  let start = 0;
  for (const s of segments) {
    const value = Math.max(0, Math.min(s.value, 1 - start));
    if (value > 0) out.push({ ...s, value, start });
    start += value;
  }
  return out;
}

/** What a screen reader hears: the total, and with several segments each one's share. */
function valueText(segments: ProgressSegment[]): string {
  const all = `${percent(total(segments))}%`;
  if (segments.length < 2) return all;
  return `${all}: ${segments.map((s) => `${s.label} ${percent(s.value)}%`).join(", ")}`;
}

/**
 * DiceUI's progress circle with the share done in its centre. Each segment
 * draws its own arc, starting where the one before it ends, with its label
 * as a tooltip. `label` names what the circle measures for screen readers.
 */
export function ProgressRing({
  segments,
  label,
  size = 44,
  thickness = 4,
  className,
}: {
  segments: ProgressSegment[];
  label: string;
  size?: number;
  thickness?: number;
  className?: string;
}) {
  const value = percent(total(segments));
  const parts = placed(segments);
  const drawn = parts.filter((s) => s.tone !== "track").length;
  const circumference = 2 * Math.PI * Math.max(0, (size - thickness) / 2);
  return (
    <CircularProgress
      value={value}
      min={0}
      max={100}
      size={size}
      thickness={thickness}
      aria-label={label}
      getValueText={() => valueText(segments)}
      className={cn("shrink-0", className)}
    >
      <CircularProgressIndicator>
        <CircularProgressTrack className="text-progress-track" />
        {parts.map((s) => (
          <WithTooltip key={s.id} segment={s}>
            <CircularProgressRange
              className={ringTones[s.tone]}
              // One arc per segment: as long as its share, turned to where the
              // previous segments end. Round caps only for a single arc, where
              // they cannot overlap a neighbour.
              strokeDasharray={`${s.value * circumference} ${circumference}`}
              strokeDashoffset={0}
              strokeLinecap={drawn > 1 ? "butt" : "round"}
              style={{ transform: `rotate(${s.start * 360}deg)` }}
            />
          </WithTooltip>
        ))}
      </CircularProgressIndicator>
      <CircularProgressValueText className={cn("pointer-events-none tabular-nums", size >= 64 ? "text-base" : "text-[0.65rem]")}>
        {value}%
      </CircularProgressValueText>
    </CircularProgress>
  );
}

/**
 * Radix's progress bar (shadcn's look) with the same segments side by side,
 * each with its label as a tooltip, for the smaller "12 of 30 files" bar.
 */
export function ProgressBar({
  segments,
  label,
  className,
}: {
  segments: ProgressSegment[];
  label: string;
  className?: string;
}) {
  const value = percent(total(segments));
  return (
    <ProgressPrimitive.Root
      data-slot="progress"
      value={value}
      getValueLabel={() => valueText(segments)}
      aria-label={label}
      className={cn("relative h-1.5 w-full overflow-hidden rounded-full bg-progress-track", className)}
    >
      {placed(segments).map((s) => (
        <WithTooltip key={s.id} segment={s}>
          <ProgressPrimitive.Indicator
            data-slot="progress-indicator"
            className={cn("absolute inset-y-0 transition-all", barTones[s.tone])}
            style={{ left: `${s.start * 100}%`, width: `${s.value * 100}%` }}
          />
        </WithTooltip>
      ))}
    </ProgressPrimitive.Root>
  );
}
