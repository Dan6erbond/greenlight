import { useQuery } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { CheckRunList } from "@/components/review/check-runs";
import { checksQuery, type PullRequestKey } from "@/lib/api";
import { DetailPopover } from "./detail-popover";
import { DetailQuery } from "./detail-query";

/** The pipelines or workflow runs of the latest commit with their jobs. */
export function ChecksPopover({ target, trigger }: { target: PullRequestKey; trigger: ReactElement }) {
  return (
    <DetailPopover trigger={trigger} title="Checks">
      <Checks target={target} />
    </DetailPopover>
  );
}

function Checks({ target }: { target: PullRequestKey }) {
  return <DetailQuery query={useQuery(checksQuery(target))}>{(checks) => <CheckRunList checks={checks} />}</DetailQuery>;
}
