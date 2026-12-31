import type { ReactElement } from "react";
import type { DashboardItem } from "@/lib/api";
import { HoverDetails } from "./hover-details";
import { approvalText, checksText } from "./pr-row";

/** The hover card on a stack: its pull requests, bottom first, with the state of each. */
export function StackCard({ item, trigger }: { item: DashboardItem; trigger: ReactElement }) {
  return (
    <HoverDetails trigger={trigger}>
      <p className="font-medium">Bottom first, onto {item.stack?.baseBranch}</p>
      <ol className="flex list-decimal flex-col gap-1.5 pl-5">
        {item.prs.map((pr) => {
          const approval = (pr.review ?? pr.mine)?.approval;
          const state = [
            pr.draft ? "Draft" : "",
            pr.mine?.readyToMerge ? "Ready to merge" : "",
            checksText(pr.checkStatus),
            approval ? approvalText(approval).text : "",
          ];
          return (
            <li key={pr.number}>
              <span className="text-muted-foreground tabular-nums">#{pr.number}</span> {pr.title}
              <span className="block text-xs text-muted-foreground">{state.filter(Boolean).join(", ")}</span>
            </li>
          );
        })}
      </ol>
    </HoverDetails>
  );
}
