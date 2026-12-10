import { cn } from "cn";
import {
  CircularProgress,
  CircularProgressIndicator,
  CircularProgressRange,
  CircularProgressTrack,
  CircularProgressValueText,
} from "@/components/ui/circular-progress";
import { Progress } from "@/components/ui/progress";
import { percent } from "./format";

/** The colour of a progress segment, from the theme's tokens. */
export type SegmentTone = "progress" | "success" | "warning" | "danger" | "info";

/**
 * One filled part of a progress display. `value` is its share of the whole,
 * from 0 to 1; `label` names it (for a tooltip and screen readers). A display
 * is a list of segments so that parts can later get their own colours, for
 * example remaining lines by file category; today each display gets one.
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
  progress: "*:data-[slot=progress-indicator]:bg-brand",
  success: "*:data-[slot=progress-indicator]:bg-success",
  warning: "*:data-[slot=progress-indicator]:bg-warning",
  danger: "*:data-[slot=progress-indicator]:bg-danger",
  info: "*:data-[slot=progress-indicator]:bg-info",
};

function total(segments: ProgressSegment[]): number {
  return Math.min(1, segments.reduce((sum, s) => sum + s.value, 0));
}

/**
 * DiceUI's progress circle with the share done in its centre. `label` names
 * what the circle measures for screen readers.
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
  // One segment today; several would each draw their own range, offset by
  // the ones before.
  const tone = segments[0]?.tone ?? "progress";
  return (
    <CircularProgress
      value={value}
      min={0}
      max={100}
      size={size}
      thickness={thickness}
      aria-label={label}
      getValueText={(v) => `${v}%`}
      className={cn("shrink-0", className)}
    >
      <CircularProgressIndicator>
        <CircularProgressTrack className="text-progress-track" />
        <CircularProgressRange className={ringTones[tone]} />
      </CircularProgressIndicator>
      <CircularProgressValueText className={cn("tabular-nums", size >= 64 ? "text-base" : "text-[0.65rem]")}>
        {value}%
      </CircularProgressValueText>
    </CircularProgress>
  );
}

/** shadcn's progress bar with the same segments, for the smaller "12 of 30 files" bar. */
export function ProgressBar({
  segments,
  label,
  className,
}: {
  segments: ProgressSegment[];
  label: string;
  className?: string;
}) {
  const tone = segments[0]?.tone ?? "progress";
  return (
    <Progress
      value={percent(total(segments))}
      aria-label={label}
      className={cn("h-1.5 bg-progress-track", barTones[tone], className)}
    />
  );
}
