import { useQuery } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { DiscussionList } from "@/components/review/discussion-list";
import { type DashboardPR, discussionsQuery, type PullRequestKey } from "@/lib/api";
import { DetailQuery } from "./detail-query";
import { DetailSheet } from "./detail-sheet";

/** The review threads of a pull request with their comments. */
export function DiscussionsSheet({ target, pr, trigger }: { target: PullRequestKey; pr: DashboardPR; trigger: ReactElement }) {
  return (
    <DetailSheet trigger={trigger} title={`Discussions of #${pr.number}`} description={pr.title}>
      <Discussions target={target} />
    </DetailSheet>
  );
}

function Discussions({ target }: { target: PullRequestKey }) {
  return <DetailQuery query={useQuery(discussionsQuery(target))}>{(d) => <DiscussionList discussions={d} />}</DetailQuery>;
}
