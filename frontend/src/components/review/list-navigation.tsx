import { useHotkeys } from "@tanstack/react-hotkeys";
import { cn } from "cn";
import { RovingFocus } from "radix-ui/internal";
import { createContext, type ReactNode, type RefObject, useContext, useLayoutEffect, useRef } from "react";

/**
 * Moving through a list of review items by keyboard. The list is a treegrid
 * (rows that hold buttons, and stacks that expand) with one tab stop, kept by
 * Radix' roving focus: Tab enters at the row last used, goes on to the buttons
 * of that row, and then leaves the list.
 */

const listSelector = '[role="treegrid"]';
const rowSelector = '[role="row"]';

/** -1 inside the rows Tab skips; undefined in the current row and outside lists. */
const RowTabIndex = createContext<number | undefined>(undefined);

/** The tabIndex of a control inside a row, so that Tab only reaches those of the current row. */
export function useRowTabIndex(): number | undefined {
  return useContext(RowTabIndex);
}

/** The list around the rows (ListRow). `items` is what the rows are made of. */
export function RowList({
  ref: list,
  items,
  label,
  className,
  children,
}: {
  ref: RefObject<HTMLDivElement | null>;
  items: unknown;
  label: string;
  className?: string;
  children: ReactNode;
}) {
  const current = useRef<string | null>(null);
  const hasFocus = useRef(false);
  const order = useRef<string[]>([]);

  // React keeps the focus when a refresh reorders the rows. When it removed
  // the focused one (or moved it into a stack), the focus is on the document:
  // it goes to the same pull request, or else to the nearest row left.
  useLayoutEffect(() => {
    const rows = new Map(
      Array.from(list.current?.querySelectorAll<HTMLElement>(rowSelector) ?? [], (row) => [row.dataset.rowId ?? "", row]),
    );
    const before = order.current;
    order.current = [...rows.keys()];
    if (!hasFocus.current || current.current === null || document.activeElement !== document.body) return;
    const at = before.indexOf(current.current);
    const next = [current.current, ...before.slice(at + 1), ...before.slice(0, Math.max(at, 0)).reverse()].find((id) => rows.has(id));
    if (next !== undefined) rows.get(next)?.focus({ preventScroll: true });
  }, [list, items]);

  return (
    <RovingFocus.Root
      ref={list}
      role="treegrid"
      aria-label={label}
      orientation="vertical"
      className={className}
      onCurrentTabStopIdChange={(id) => {
        current.current = id;
      }}
      onKeyDownCapture={(e) => {
        // Radix would jump to the first or last row; these keys scroll.
        if (["PageUp", "PageDown", "Home", "End"].includes(e.key)) e.stopPropagation();
      }}
      onFocus={() => {
        hasFocus.current = true;
      }}
      onBlur={(e) => {
        // The element stays active when the whole window loses the focus.
        if (document.activeElement !== e.target) hasFocus.current = false;
      }}
    >
      {children}
    </RovingFocus.Root>
  );
}

/** One row of a RowList. `className` styles the row, `cellClassName` lays out its content. */
export function ListRow({
  id,
  label,
  level,
  expanded,
  className,
  cellClassName,
  children,
}: {
  id: string;
  label: string;
  level: 1 | 2;
  expanded?: boolean;
  className?: string;
  cellClassName?: string;
  children: ReactNode;
}) {
  return (
    <RovingFocus.Item asChild tabStopId={id}>
      {({ isCurrentTabStop }) => (
        <div
          role="row"
          data-row-id={id}
          aria-label={label}
          aria-level={level}
          aria-expanded={expanded}
          // The margin keeps a row that scrolls into view clear of a stacked pane's title bar.
          className={cn("scroll-mt-12 scroll-mb-2 outline-none focus-visible:inset-ring-2 focus-visible:inset-ring-ring", className)}
        >
          <RowTabIndex value={isCurrentTabStop ? undefined : -1}>
            <div role="gridcell" className={cellClassName}>
              {children}
            </div>
          </RowTabIndex>
        </div>
      )}
    </RovingFocus.Item>
  );
}

/**
 * The row a key moves to. From a row, or a button in it, that is its
 * neighbour. From elsewhere, moving down starts at the first row in view in
 * `pane`: the arrow key only while nothing else on the page has the focus, as
 * it scrolls or belongs to a control there, and J from anywhere but a dialog.
 */
function targetRow(pane: HTMLElement | null, key: "J" | "K" | "ArrowDown" | "ArrowUp"): HTMLElement | undefined {
  const step = key === "J" || key === "ArrowDown" ? 1 : -1;
  const active = document.activeElement;
  const row = active?.closest<HTMLElement>(rowSelector);
  if (row) {
    const rows = [...(row.closest(listSelector)?.querySelectorAll<HTMLElement>(rowSelector) ?? [])];
    return rows[rows.indexOf(row) + step];
  }
  if (!pane || !active || step < 0) return undefined;
  const idle = active === document.body || active === pane || active.matches(listSelector);
  if (!idle && (key !== "J" || active.closest('[role="dialog"], [role="alertdialog"]'))) return undefined;
  const top = pane.querySelector(":scope > header")?.getBoundingClientRect().bottom ?? pane.getBoundingClientRect().top;
  const rows = [...pane.querySelectorAll<HTMLElement>(`${listSelector} ${rowSelector}`)];
  return rows.find((r) => r.getBoundingClientRect().top >= top) ?? rows.at(-1);
}

/**
 * The keys that move through the list of the focused pane. Radix moves by
 * arrow key while a row itself has the focus; here are J and K, the arrow
 * keys from a button inside a row, and the way into the list.
 */
export function useListNavigation(focusedPane: () => HTMLElement | null): void {
  useHotkeys(
    (["J", "K", "ArrowDown", "ArrowUp"] as const).map((key) => ({
      hotkey: key,
      callback: () => targetRow(focusedPane(), key)?.focus(),
      options: {
        enabled: () => targetRow(focusedPane(), key) !== undefined,
        // A treegrid counts as using the arrow keys itself; targetRow leaves out the other controls.
        ...(key.startsWith("Arrow") ? { ignoreInputs: false } : {}),
      },
    })),
    { ignoreDefaultPrevented: true },
  );
}
