import { useHotkeys } from "@tanstack/react-hotkeys";
import { cn } from "cn";
import type { ComponentProps, RefObject } from "react";
import { useRowTabIndex } from "./list-navigation";

/** The keys that open a row's popovers and sheets while the focus is in the row. */
const keys = ["F", "R", "A", "C", "D", "U"] as const;
export type DetailKey = (typeof keys)[number];

/**
 * A figure in a row that opens a popover or sheet with the details behind it.
 * The dotted underline tells it apart from links to the browser. `shortcut`
 * is the key that opens it from anywhere in its row (see useRowKeys).
 */
export function DetailButton({ className, shortcut, title, ...props }: ComponentProps<"button"> & { shortcut?: DetailKey }) {
  return (
    <button
      type="button"
      tabIndex={useRowTabIndex()}
      className={cn(
        "inline-flex min-h-6 items-center gap-1 rounded-sm text-left underline decoration-current/40 decoration-dotted underline-offset-4 hover:decoration-current focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none",
        className,
      )}
      aria-keyshortcuts={shortcut}
      title={[title, shortcut ? `Press ${shortcut} while the focus is on the pull request` : ""].filter(Boolean).join(". ") || undefined}
      {...props}
    />
  );
}

/**
 * Presses the buttons of the row that has the focus within `list` by the keys
 * they name in aria-keyshortcuts: its details, O to open it in the browser and
 * Enter to expand or collapse a stack. Enter on a button is left to the button.
 */
export function useRowKeys(list: RefObject<HTMLElement | null>): void {
  useHotkeys(
    [...keys, "O" as const, "Enter" as const].map((key) => ({
      hotkey: key,
      callback: () => {
        const row = document.activeElement?.closest('[role="row"]');
        row?.querySelector<HTMLButtonElement>(`button[aria-keyshortcuts="${key}"]`)?.click();
      },
    })),
    { target: list },
  );
}
