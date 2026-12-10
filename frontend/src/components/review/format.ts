import { formatDistanceStrict, formatDuration } from "date-fns";

/**
 * Plain-language numbers and times for the dashboard views. Times come from
 * the view model as absolute ISO timestamps; `now` is the ticking clock from
 * useNow.
 */

const numbers = new Intl.NumberFormat();

/** 1240 as "1,240" in the user's locale. */
export function formatCount(n: number): string {
  return numbers.format(n);
}

/** "1 pull request", "3 pull requests". */
export function plural(n: number, one: string, many: string = `${one}s`): string {
  return `${formatCount(n)} ${n === 1 ? one : many}`;
}

/** Go's zero time (0001-01-01) marks a time that is not known. */
export function isKnownTime(iso: string | null | undefined): iso is string {
  return !!iso && new Date(iso).getFullYear() > 1;
}

/** "3 hours", "2 days": how long ago iso was, without "ago". */
export function since(iso: string, now: number): string {
  return formatDistanceStrict(new Date(iso), now);
}

/** "3 hours ago"; "just now" within the first minute. */
export function ago(iso: string, now: number): string {
  if (now - new Date(iso).getTime() < 60_000) return "just now";
  return formatDistanceStrict(new Date(iso), now, { addSuffix: true });
}

/** A reading time in minutes as "45 minutes" or "4 hours 10 minutes". */
export function formatMinutes(minutes: number): string {
  if (minutes <= 0) return "no time";
  return formatDuration({ hours: Math.floor(minutes / 60), minutes: minutes % 60 });
}

/** A ratio from 0 to 1 as a whole percentage, never showing 100 before it is done. */
export function percent(ratio: number): number {
  const p = Math.round(ratio * 100);
  return p === 100 && ratio < 1 ? 99 : p;
}

/** A clock time such as "14:05" for a reset or backoff time. */
export function clockTime(iso: string): string {
  return new Date(iso).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}
