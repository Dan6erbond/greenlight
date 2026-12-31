import { cn } from "cn";
import type { ComponentProps } from "react";

/**
 * A figure in a row that opens a popover or sheet with the details behind it.
 * The dotted underline tells it apart from links to the browser.
 */
export function DetailButton({ className, ...props }: ComponentProps<"button">) {
  return (
    <button
      type="button"
      className={cn(
        "inline-flex min-h-6 items-center gap-1 rounded-sm text-left underline decoration-current/40 decoration-dotted underline-offset-4 hover:decoration-current focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none",
        className,
      )}
      {...props}
    />
  );
}
