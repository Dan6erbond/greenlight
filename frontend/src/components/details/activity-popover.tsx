import { useQuery } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { ActivityList } from "@/components/review/activity-list";
import { activityQuery, type PullRequestKey } from "@/lib/api";
import { DetailPopover } from "./detail-popover";
import { DetailQuery } from "./detail-query";

/** What happened lately on a pull request, with its labels and milestone. */
export function ActivityPopover({ target, trigger }: { target: PullRequestKey; trigger: ReactElement }) {
  return (
    <DetailPopover trigger={trigger} title="Recent activity">
      <Activity target={target} />
    </DetailPopover>
  );
}

function Activity({ target }: { target: PullRequestKey }) {
  return <DetailQuery query={useQuery(activityQuery(target))}>{(a) => <ActivityList activity={a} />}</DetailQuery>;
}
