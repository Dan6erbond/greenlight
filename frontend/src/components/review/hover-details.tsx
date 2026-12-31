import { type ReactElement, type ReactNode, useId } from "react";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { useRowTabIndex } from "./list-navigation";

/**
 * A card that opens while the pointer rests on `trigger` or the keyboard
 * focuses it, and describes it to screen readers while open. Clicking the
 * trigger still does what it did. The content mounts, and so loads, only
 * while the card is open.
 */
export function HoverDetails({ trigger, children }: { trigger: ReactElement; children: ReactNode }) {
  const id = useId();
  return (
    <HoverCard openDelay={500}>
      <HoverCardTrigger
        asChild
        aria-describedby={id}
        tabIndex={useRowTabIndex() ?? 0}
        // A click leaves the focus here, and the window hands it back when the
        // user returns from the browser; only the keyboard's focus opens the card.
        onFocus={(e) => {
          if (!e.currentTarget.matches(":focus-visible")) e.preventDefault();
        }}
      >
        {trigger}
      </HoverCardTrigger>
      <HoverCardContent
        id={id}
        role="tooltip"
        align="start"
        collisionPadding={8}
        className="flex w-80 max-w-(--radix-hover-card-content-available-width) flex-col gap-2 [overflow-wrap:anywhere]"
      >
        {children}
      </HoverCardContent>
    </HoverCard>
  );
}
