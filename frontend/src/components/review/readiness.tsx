import { CircleCheck, Circle } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { core, type DashboardPR, domain, type ReadinessCheck } from "@/lib/api";
import { percent, plural } from "./format";
import { useRowTabIndex } from "./list-navigation";
import { BrowserLink } from "./pr-row";
import { ProgressRing, progressSegments } from "./progress";

type Mine = NonNullable<DashboardPR["mine"]>;

/**
 * The merge-readiness circle of one of your pull requests. Clicking or
 * tapping it, or pressing Enter or Space on it, opens the checks as a task
 * list with the numbers behind each and what an open check waits on; focus
 * moves into the list and Escape closes it.
 */
export function ReadinessRing({ pr, mine }: { pr: DashboardPR; mine: Mine }) {
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          tabIndex={useRowTabIndex()}
          // Not stretched to the row's height, so the popover opens right at the circle.
          className="flex shrink-0 self-center rounded-full focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
          aria-label={`Merge readiness ${percent(mine.readiness)}%, show the checks`}
        >
          <ProgressRing segments={progressSegments(mine.readiness, "Merge readiness")} label="Merge readiness" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80" aria-label="Merge checks">
        <ReadinessDetails pr={pr} mine={mine} />
      </PopoverContent>
    </Popover>
  );
}

/** How many other pull requests the forge wants merged first. */
export function blockerCount(mine: Mine): number {
  return (mine.blockedBy?.length ?? 0) + mine.hiddenBlockers;
}

function ReadinessDetails({ pr, mine }: { pr: DashboardPR; mine: Mine }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="font-medium">
        {mine.readyToMerge
          ? "Ready to merge"
          : mine.ready && blockerCount(mine) > 0
            ? "Ready, once what blocks it is merged"
            : mine.blockedByBelow
              ? "Ready, once the pull request below is merged"
              : `Merge readiness ${percent(mine.readiness)}%`}
      </p>
      <ul className="flex flex-col gap-2" aria-label="Merge checks">
        {mine.checks?.map((c) => {
          const { label, waitsOn } = describeCheck(c, pr, mine);
          return (
            <li key={c.kind} className="flex items-start gap-2">
              {c.passed ? (
                <CircleCheck className="mt-0.5 size-4 shrink-0 text-success" aria-label="Done" />
              ) : (
                <Circle className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-label="Open" />
              )}
              <span className="flex flex-col">
                <span>{label}</span>
                {!c.passed && waitsOn ? <span className="text-xs text-muted-foreground">{waitsOn}</span> : null}
              </span>
            </li>
          );
        })}
      </ul>
      {blockerCount(mine) > 0 ? (
        <div>
          <p className="text-muted-foreground">Can only be merged after:</p>
          <ul aria-label="Blocked by">
            {mine.blockedBy?.map((b) => (
              <li key={b.url}>
                <BrowserLink url={b.url} className="[overflow-wrap:anywhere]">
                  {b.title}
                </BrowserLink>
              </li>
            ))}
            {mine.hiddenBlockers > 0 ? <li>{plural(mine.hiddenBlockers, "pull request")} your account cannot see</li> : null}
          </ul>
        </div>
      ) : null}
      {pr.draft && mine.ready ? (
        <p className="text-xs text-muted-foreground">Every check passes, but a draft can only be merged once it is marked as ready.</p>
      ) : null}
      {mine.blockedByBelow ? (
        <p className="text-xs text-muted-foreground">
          Every check passes, but this pull request builds on the one below it in the stack, which is still open.
        </p>
      ) : null}
    </div>
  );
}

/** One check in words, and whom it waits on while it is open. */
function describeCheck(c: ReadinessCheck, pr: DashboardPR, mine: Mine): { label: string; waitsOn?: string } {
  switch (c.kind) {
    case core.ReadinessCheckKind.CheckApprovals: {
      const a = mine.approval;
      const setting = a.fromSetting ? " (repo setting)" : "";
      if (a.changesRequested) return { label: "A reviewer requested changes", waitsOn: "Waits on you to address them." };
      switch (a.requirement.kind) {
        case domain.ApprovalRequirementKind.ApprovalsCount:
          return {
            label: `${c.done} of ${plural(a.requirement.required, "approval")}${setting}`,
            waitsOn: a.given >= a.requirement.required ? "The forge's approval rules are not met yet." : "Waits on reviewers.",
          };
        case domain.ApprovalRequirementKind.ApprovalsVerdict:
          return {
            label: a.met
              ? `Approvals required by the repo are met (${plural(a.given, "approval")})`
              : `Approvals required by the repo are missing (${plural(a.given, "approval")} so far)`,
            waitsOn: "Waits on reviewers.",
          };
        default:
          return { label: `No approval required${setting}${a.given > 0 ? `, ${plural(a.given, "approval")}` : ""}` };
      }
    }
    case core.ReadinessCheckKind.CheckThreads: {
      const awaiting = mine.threadsAwaitingMe?.length ?? 0;
      return {
        label: c.total === 0 ? "No review threads" : `${c.done} of ${plural(c.total, "thread")} resolved`,
        waitsOn:
          awaiting > 0
            ? `${plural(awaiting, "thread awaits", "threads await")} your answer.`
            : "Waits on reviewers to resolve their threads.",
      };
    }
    case core.ReadinessCheckKind.CheckCI:
      switch (pr.checkStatus.state) {
        case domain.CheckState.ChecksFailing:
          return { label: "Checks fail", waitsOn: "Waits on you to fix them." };
        case domain.CheckState.ChecksPending:
          return { label: "Checks are running", waitsOn: "Waits on the checks to finish." };
        case domain.CheckState.ChecksManual:
          return { label: "Checks wait for a manual job", waitsOn: "Waits on someone to start it." };
        case domain.CheckState.ChecksPassing:
          return { label: "Checks pass" };
        default:
          return { label: "No checks run on this pull request" };
      }
    case core.ReadinessCheckKind.CheckConflicts:
      if (c.passed) return { label: "No merge conflicts" };
      return mine.mergeState === domain.MergeState.MergeConflicts
        ? { label: "Merge conflicts with the base branch", waitsOn: "Waits on you to resolve them." }
        : { label: "Mergeability not known yet", waitsOn: "Waits on the forge to check it." };
    default:
      return { label: c.kind };
  }
}

/** The reasons your action is needed, in words. */
export function actionLabel(reason: string, mine: Mine): string {
  switch (reason) {
    case core.ActionReason.ReasonChangesRequested:
      return "Address the requested changes";
    case core.ActionReason.ReasonCIFailing:
      return "Fix the failing checks";
    case core.ActionReason.ReasonConflicts:
      return "Resolve the merge conflicts";
    case core.ActionReason.ReasonThreadAwaitsYou:
      return `Answer ${plural(mine.threadsAwaitingMe?.length ?? 0, "thread")}`;
    default:
      return reason;
  }
}
