import { cn } from "cn";
import { Progress as ProgressPrimitive } from "radix-ui";
import {
  CircularProgress,
  CircularProgressIndicator,
  CircularProgressRange,
  CircularProgressTrack,
  CircularProgressValueText,
} from "@/components/ui/circular-progress";
import { percent } from "./format";

/** The colour of a progress segment, from the theme's tokens. */
export type SegmentTone = "progress" | "success" | "warning" | "danger" | "info";

/**
 * One filled part of a progress display. `value` is its share of the whole,
 * from 0 to 1; `label` names it (for a tooltip and screen readers). A display
 * is a list of segments so that parts can have their own colours, for
 * example remaining lines by file category; each segment is drawn after the
 * ones before it, with its label as a tooltip.
 */
export interface ProgressSegment {
  value: number;
  tone: SegmentTone;
  label: string;
}

/** A display with one segment: `ratio` done, in the progress colour (success once complete). */
export function progressSegments(ratio: number, label: string): ProgressSegment[] {
  return [{ value: ratio, tone: ratio >= 1 ? "success" : "progress", label }];
}

const ringTones: Record<SegmentTone, string> = {
  progress: "text-brand",
  success: "text-success",
  warning: "text-warning",
  danger: "text-danger",
  info: "text-info",
};

const barTones: Record<SegmentTone, string> = {
  progress: "bg-brand",
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-danger",
  info: "bg-info",
};

function total(segments: ProgressSegment[]): number {
  return Math.min(1, segments.reduce((sum, s) => sum + s.value, 0));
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
          <CircularProgressRange
            key={`${s.label}-${s.start}`}
            className={ringTones[s.tone]}
            // One arc per segment: as long as its share, turned to where the
            // previous segments end. Round caps only for a single arc, where
            // they cannot overlap a neighbour.
            strokeDasharray={`${s.value * circumference} ${circumference}`}
            strokeDashoffset={0}
            strokeLinecap={parts.length > 1 ? "butt" : "round"}
            style={{ transform: `rotate(${s.start * 360}deg)` }}
          >
            <title>{`${s.label}: ${percent(s.value)}%`}</title>
          </CircularProgressRange>
        ))}
      </CircularProgressIndicator>
      <CircularProgressValueText className={cn("tabular-nums", size >= 64 ? "text-base" : "text-[0.65rem]")}>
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
        <ProgressPrimitive.Indicator
          key={`${s.label}-${s.start}`}
          data-slot="progress-indicator"
          title={`${s.label}: ${percent(s.value)}%`}
          className={cn("absolute inset-y-0 transition-all", barTones[s.tone])}
          style={{ left: `${s.start * 100}%`, width: `${s.value * 100}%` }}
        />
      ))}
    </ProgressPrimitive.Root>
  );
}
