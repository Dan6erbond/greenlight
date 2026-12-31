import { type ReactElement, type ReactNode, useId } from "react";
import { Popover, PopoverContent, PopoverHeader, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";

/** A popover that `trigger` opens. Its content mounts, and so loads, only while it is open. */
export function DetailPopover({ trigger, title, children }: { trigger: ReactElement; title: string; children: ReactNode }) {
  const id = useId();
  return (
    <Popover>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        align="start"
        collisionPadding={8}
        className="max-h-(--radix-popover-content-available-height) w-96 max-w-(--radix-popover-content-available-width) overflow-y-auto"
        aria-labelledby={id}
      >
        <PopoverHeader>
          <PopoverTitle id={id}>{title}</PopoverTitle>
        </PopoverHeader>
        {children}
      </PopoverContent>
    </Popover>
  );
}
