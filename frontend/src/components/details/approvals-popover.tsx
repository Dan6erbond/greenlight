import { useQuery } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { ApprovalRuleList, RequirementNote, ReviewerList } from "@/components/review/approval-details";
import { approvalText } from "@/components/review/pr-row";
import { type ApprovalStatus, approvalRulesQuery, type DashboardPR, type PullRequestKey } from "@/lib/api";
import { DetailPopover } from "./detail-popover";
import { DetailQuery } from "./detail-query";

/** Who approved and who is still to review, from the cache, and the approval rules. */
export function ApprovalsPopover({
  target,
  pr,
  approval,
  trigger,
}: {
  target: PullRequestKey;
  pr: DashboardPR;
  approval: ApprovalStatus;
  trigger: ReactElement;
}) {
  return (
    <DetailPopover trigger={trigger} title={approvalText(approval).text}>
      <ReviewerList reviewers={(pr.review ?? pr.mine)?.reviewers ?? []} />
      <Rules target={target} />
      <RequirementNote approval={approval} />
    </DetailPopover>
  );
}

function Rules({ target }: { target: PullRequestKey }) {
  return <DetailQuery query={useQuery(approvalRulesQuery(target))}>{(rules) => <ApprovalRuleList rules={rules} />}</DetailQuery>;
}
