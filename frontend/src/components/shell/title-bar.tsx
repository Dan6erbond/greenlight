import { useFormatForDisplay } from "@tanstack/react-hotkeys";
import { useEffect, useState } from "react";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { onMaximisedChange, type Platform, windowControls } from "@/lib/api";
import { cn } from "@/lib/utils";

/**
 * Marks an element as part of the window's title bar. Wails turns
 * --wails-non-client-region into native hit testing on Windows (dragging,
 * double-click to maximise, the system menu on right click, snap layouts on
 * the maximise button), and --wails-draggable into dragging elsewhere.
 */
export const captionRegion = {
  "--wails-non-client-region": "caption",
  "--wails-draggable": "drag",
} as React.CSSProperties;

/**
 * The title bar strip above the content: the sidebar toggle, an empty drag
 * area and, on Windows, the minimise, maximise and close buttons. On macOS
 * the native traffic lights sit in the sidebar instead.
 */
export function TitleBar({ platform }: { platform: Platform }) {
  const formatHotkey = useFormatForDisplay();
  return (
    <header className="flex h-10 shrink-0 items-center">
      {/* Native hit testing works on rectangles, so only the empty area is
          the drag region; the toggle and the caption buttons sit beside it. */}
      <div className="flex h-full items-center px-1.5">
        <SidebarTrigger className="size-8" aria-label={`Toggle sidebar (${formatHotkey("Mod+B")})`} />
      </div>
      <div className="h-full min-w-0 flex-1" style={captionRegion} />
      {platform === "windows" ? <CaptionButtons /> : null}
    </header>
  );
}

/**
 * Windows-style caption buttons: 46 by 40 pixels, flush with the top right
 * corner, drawn with the system's own icon font (Segoe Fluent Icons on
 * Windows 11, Segoe MDL2 Assets on Windows 10).
 */
function CaptionButtons() {
  const [maximised, setMaximised] = useState(false);
  useEffect(() => onMaximisedChange(setMaximised), []);

  return (
    <div className="flex h-full self-start">
      <CaptionButton
        region="minimize"
        label="Minimise"
        glyph={""}
        onClick={() => void windowControls.minimise()}
      />
      <CaptionButton
        region="maximize"
        label={maximised ? "Restore" : "Maximise"}
        glyph={maximised ? "" : ""}
        onClick={() => void windowControls.toggleMaximise()}
      />
      <CaptionButton
        region="close"
        label="Close"
        glyph={""}
        onClick={() => void windowControls.close()}
        className="hover:bg-titlebar-close hover:text-titlebar-close-foreground active:bg-titlebar-close/90 active:text-titlebar-close-foreground"
      />
    </div>
  );
}

function CaptionButton({
  region,
  label,
  glyph,
  onClick,
  className,
}: {
  region: "minimize" | "maximize" | "close";
  label: string;
  glyph: string;
  onClick: () => void;
  className?: string;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      tabIndex={-1}
      onClick={onClick}
      style={{ "--wails-non-client-region": region, "--wails-draggable": "no-drag" } as React.CSSProperties}
      className={cn(
        "flex h-full w-[46px] items-center justify-center text-[10px] text-foreground/90 transition-colors duration-75",
        "font-['Segoe_Fluent_Icons','Segoe_MDL2_Assets'] hover:bg-foreground/[0.06] active:bg-foreground/[0.04] active:text-foreground/60",
        className,
      )}
    >
      <span aria-hidden>{glyph}</span>
    </button>
  );
}
