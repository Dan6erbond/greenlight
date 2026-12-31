import { restrictToHorizontalAxis } from "@dnd-kit/modifiers";
import { useQuery } from "@tanstack/react-query";
import { useSelector } from "@tanstack/react-store";
import { GripVertical, X } from "lucide-react";
import { Fragment, useEffect, useRef } from "react";
import { useGroupRef } from "react-resizable-panels";
import { useResizeObserver } from "usehooks-ts";
import { useListNavigation } from "@/components/review/list-navigation";
import { Button } from "@/components/ui/button";
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import { Sortable, SortableContent, SortableItem, SortableItemHandle } from "@/components/ui/sortable";
import { panesOf, useFocusedPage, usePageInfo, useSaveSplit } from "@/hooks/use-pages";
import { type Page, pageKeyOf, type SplitPane, splitLayoutQuery } from "@/lib/api";
import { cn } from "@/lib/utils";
import { focusPane, paneRevealed, revealPane, shellStore } from "@/stores/shell";
import { DashboardPage } from "./dashboard-page";
import { RepoPage } from "./repo-page";
import { ParamPrefix, paramPrefixOf, useDropClosedPaneParams } from "./view-params";

/** The narrowest a pane gets, in pixels. Narrower, the panes stack. */
const minPaneWidth = 320;

/**
 * The width the last split view had. The next main page starts with it, so
 * its panes are there when the router restores their scroll positions.
 */
let lastWidth: number | undefined;

/**
 * The page of the route and the pages split beside it, in the order and
 * widths saved for that main page. The panes resize at the handles between
 * them and reorder by the grip in their title bars. When the window is too
 * narrow to show them side by side, they stack in one scrolling column. A
 * page that was never split is a single pane without a title bar.
 */
export function SplitView({ main }: { main: Page }) {
  const mainKey = pageKeyOf(main);
  const layout = useQuery(splitLayoutQuery(main));
  const save = useSaveSplit();
  const root = useRef<HTMLDivElement>(null);
  const group = useGroupRef();
  const { width = lastWidth } = useResizeObserver({ ref: root as React.RefObject<HTMLDivElement> });
  useEffect(() => {
    lastWidth = width;
  }, [width]);

  const panes = panesOf(main, layout.data);
  const total = panes.reduce((sum, p) => sum + p.size, 0);
  const sizes = Object.fromEntries(panes.map((p) => [pageKeyOf(p.page), (p.size / total) * 100]));
  const setPanes = (next: SplitPane[]) => save({ main, panes: next });
  const focusedKey = pageKeyOf(useFocusedPage(main, panes));
  const pageInfo = usePageInfo();
  useListNavigation(() => document.getElementById(paneId(focusedKey)));
  useDropClosedPaneParams(layout.isPending ? null : panes.map((p) => pageKeyOf(p.page)).filter((k) => k !== mainKey));

  // The focus belongs to the split it was set in.
  useEffect(() => () => focusPane(null), [mainKey]);

  // The group remembers the sizes a set of panes had before, so when that set
  // is open again it is handed the saved ones. Panes it has not registered yet
  // take their size from defaultLayout.
  const sizesKey = JSON.stringify(sizes);
  useEffect(() => {
    const saved = JSON.parse(sizesKey) as Record<string, number>;
    const shown = group.current?.getLayout();
    if (shown && Object.keys(saved).every((k) => k in shown) && Object.keys(shown).length === Object.keys(saved).length) {
      group.current?.setLayout(saved);
    }
  }, [group, sizesKey]);

  // The panes mount once their arrangement is known, so none starts to sync
  // only to be mounted again elsewhere.
  const ready = width !== undefined && !layout.isPending;
  const stacked = panes.length > 1 && (width ?? 0) < panes.length * minPaneWidth;
  const close = (i: number) => {
    // The keyboard goes to a neighbour, or it would fall back to the document.
    const next = panes[i + 1] ?? panes[i - 1];
    if (next && pageKeyOf(panes[i]!.page) === focusedKey) revealPane(pageKeyOf(next.page));
    setPanes(panes.filter((_, j) => j !== i));
  };
  const pane = (p: SplitPane, i: number) => (
    <Pane
      page={p.page}
      focused={pageKeyOf(p.page) === focusedKey}
      isMain={pageKeyOf(p.page) === mainKey}
      split={panes.length > 1}
      stacked={stacked}
      onClose={() => close(i)}
    />
  );
  return (
    <div ref={root} data-slot="split-view" className="h-full">
      {ready ? (
        <Sortable
          value={panes}
          getItemValue={(p) => pageKeyOf(p.page)}
          getItemLabel={(p) => pageInfo(p.page).name}
          onValueChange={setPanes}
          orientation={stacked ? "vertical" : "horizontal"}
          modifiers={stacked ? undefined : [restrictToHorizontalAxis]}
          flatCursor
        >
          <SortableContent withoutSlot>
            {/* Stacked, the same group becomes one scrolling column of panels as
                tall as their pages, so crossing the threshold keeps the panes
                mounted. The library sets its layout inline, hence the "!". */}
            <ResizablePanelGroup
              groupRef={group}
              defaultLayout={sizes}
              disabled={stacked}
              onLayoutChanged={(layout, { isUserInteraction, requestedLayout = layout }) => {
                if (isUserInteraction) {
                  setPanes(panes.map((p) => ({ ...p, size: requestedLayout[pageKeyOf(p.page)] ?? p.size })));
                }
              }}
              data-scroll-restoration-id={stacked ? "stack" : undefined}
              className={stacked ? "relative flex-col! *:data-panel:max-h-none! *:data-panel:flex-none!" : undefined}
              style={{ overflow: stacked ? "auto" : "hidden" }}
            >
              {panes.map((p, i) => (
                <Fragment key={pageKeyOf(p.page)}>
                  {/* The key names both neighbours, so a handle is registered anew when they change. */}
                  {i > 0 && !stacked ? (
                    <ResizableHandle
                      key={`${pageKeyOf(panes[i - 1]!.page)} ${pageKeyOf(p.page)}`}
                      withHandle
                      aria-label="Resize the panes"
                    />
                  ) : null}
                  {/* The pane scrolls itself, and shows outside its panel while it is dragged. */}
                  <ResizablePanel
                    id={pageKeyOf(p.page)}
                    minSize={minPaneWidth}
                    className={stacked && i > 0 ? "border-t" : undefined}
                    style={{ overflow: "visible" }}
                  >
                    {pane(p, i)}
                  </ResizablePanel>
                </Fragment>
              ))}
            </ResizablePanelGroup>
          </SortableContent>
        </Sortable>
      ) : null}
    </div>
  );
}

/**
 * One pane: a page in its own scroll area and, in a split, its title bar with
 * the grip to move it and, beside the main page, the button to close it. It
 * becomes the focused pane when it is clicked or tabbed into.
 */
function Pane({
  page,
  focused,
  isMain,
  split,
  stacked,
  onClose,
}: {
  page: Page;
  focused: boolean;
  isMain: boolean;
  split: boolean;
  stacked: boolean;
  onClose: () => void;
}) {
  const key = pageKeyOf(page);
  const { name, icon: Icon } = usePageInfo()(page);
  const ref = useRef<HTMLElement>(null);

  const reveal = useSelector(shellStore, (s) => s.revealPane === key);
  useEffect(() => {
    const el = ref.current;
    if (!reveal || !el) return;
    if (!el.contains(document.activeElement)) el.focus({ preventScroll: true });
    el.scrollIntoView({ block: "start" });
    paneRevealed();
  }, [reveal]);

  return (
    <SortableItem value={key} asChild>
      <section
        ref={ref}
        id={paneId(key)}
        aria-label={name}
        tabIndex={-1}
        onPointerDownCapture={() => focusPane(key)}
        onKeyUpCapture={(e) => {
          if (e.key === "Tab") focusPane(key);
        }}
        className={cn("flex flex-col bg-layer outline-none data-dragging:relative data-dragging:z-10", !stacked && "h-full")}
      >
        {split ? (
          <header
            data-focused={focused || undefined}
            // Stacked panes scroll under the bar, which the see-through layer would show.
            className={cn(
              "group/bar sticky top-0 z-10 flex h-10 shrink-0 items-center border-b text-muted-foreground select-none data-focused:text-foreground",
              stacked ? "bg-background" : "bg-layer",
            )}
          >
            <div className="flex h-full min-w-0 flex-1 items-center group-data-focused/bar:bg-accent">
              <SortableItemHandle asChild>
                <Button variant="ghost" size="icon" className="size-10 shrink-0 rounded-none" aria-label={`Move ${name}`}>
                  <GripVertical aria-hidden />
                </Button>
              </SortableItemHandle>
              <Icon className="mr-2 size-4 shrink-0" aria-hidden />
              <span className="min-w-0 flex-1 truncate text-sm font-medium">{name}</span>
              {isMain ? null : (
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-10 shrink-0 rounded-none"
                  aria-label={`Close ${name}`}
                  title="Close"
                  onClick={onClose}
                >
                  <X aria-hidden />
                </Button>
              )}
            </div>
          </header>
        ) : null}
        <div
          data-scroll-restoration-id={stacked ? undefined : `pane:${key}`}
          className={cn("@container relative", !stacked && "min-h-0 flex-1 overflow-auto")}
        >
          <div className="p-4 @lg:p-6">
            <ParamPrefix value={isMain ? "" : paramPrefixOf(key)}>
              {page.repo ? <RepoPage repo={page.repo} /> : <DashboardPage id={page.dashboardId} />}
            </ParamPrefix>
          </div>
        </div>
      </section>
    </SortableItem>
  );
}

function paneId(key: string): string {
  return `pane:${key}`;
}

/** Moves the keyboard to the focused pane; false when no pane was focused. */
export function focusPaneElement(): boolean {
  const key = shellStore.state.focusedPane;
  const el = key === null ? null : document.getElementById(paneId(key));
  el?.focus({ preventScroll: true });
  return el !== null;
}
