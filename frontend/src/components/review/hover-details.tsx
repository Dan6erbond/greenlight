import { type ReactElement, type ReactNode, useId } from "react";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";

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
      <HoverCardTrigger asChild aria-describedby={id} tabIndex={0}>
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
