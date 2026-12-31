import { cn } from "cn";
import { Check, CircleDot, MessageSquare, X } from "lucide-react";
import { useNow } from "@/hooks/use-now";
import { type ApprovalRules, type ApprovalStatus, domain } from "@/lib/api";
import { ago, formatCount, isKnownTime, plural } from "./format";

export const reviewerIcons: Record<string, { icon: typeof Check; className: string; label: string }> = {
  [domain.ReviewerState.ReviewerApproved]: { icon: Check, className: "text-success", label: "approved" },
  [domain.ReviewerState.ReviewerChangesRequested]: { icon: X, className: "text-danger", label: "requested changes" },
  [domain.ReviewerState.ReviewerCommented]: { icon: MessageSquare, className: "text-muted-foreground", label: "commented" },
  [domain.ReviewerState.ReviewerPending]: { icon: CircleDot, className: "text-muted-foreground", label: "has not reviewed yet" },
};

/** Each reviewer with their verdict and when they last acted. */
export function ReviewerList({ reviewers }: { reviewers: domain.Reviewer[] }) {
  const now = useNow();
  if (reviewers.length === 0) return <p className="text-muted-foreground">Nobody was asked for a review or gave one yet.</p>;
  return (
    <ul className="flex flex-col gap-1.5" aria-label="Reviewers">
      {reviewers.map((r) => {
        const s = reviewerIcons[r.state];
        return (
          <li key={r.login} className="flex items-start gap-2">
            {s ? <s.icon className={cn("mt-0.5 size-4 shrink-0", s.className)} aria-hidden /> : null}
            <span className="flex min-w-0 flex-col">
              <span className="[overflow-wrap:anywhere] select-text">{r.name || r.login}</span>
              <span className="text-xs text-muted-foreground">
                {s?.label}
                {isKnownTime(r.lastActivityAt) ? `, last active ${ago(r.lastActivityAt, now)}` : ""}
              </span>
            </span>
          </li>
        );
      })}
    </ul>
  );
}

const conditions: Record<string, string> = {
  [domain.ApprovalCondition.ApprovalCodeOwners]: "A code owner of the changed files has to approve.",
  [domain.ApprovalCondition.ApprovalLastPush]: "Someone other than the last person to push has to approve.",
  [domain.ApprovalCondition.ApprovalStaleDismissed]: "New commits dismiss the approvals given before them.",
};

/** The approval rules, with who can still fulfil an open one. Nothing when there are none. */
export function ApprovalRuleList({ rules }: { rules: ApprovalRules }) {
  if (rules.rules.length + rules.conditions.length === 0) return null;
  return (
    <section className="flex flex-col gap-1.5 border-t pt-2.5" aria-label="Approval rules">
      <h3 className="text-xs font-medium text-muted-foreground">Approval rules</h3>
      <ul className="flex flex-col gap-1.5">
        {rules.rules.map((r, i) => (
          // Rules have no key of their own, and names may repeat.
          <li key={i} className="flex items-start gap-2">
            {r.met ? (
              <Check className="mt-0.5 size-4 shrink-0 text-success" aria-label="Met" />
            ) : (
              <CircleDot className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-label="Not met yet" />
            )}
            <span className="flex min-w-0 flex-col [overflow-wrap:anywhere]">
              <span>{r.name}</span>
              <span className="text-xs text-muted-foreground">
                {r.required === 0 ? "Optional" : `${formatCount(r.approvedBy?.length ?? 0)} of ${plural(r.required, "approval")}`}
                {r.approvedBy?.length ? `, by ${r.approvedBy.join(", ")}` : ""}
              </span>
              {!r.met && r.eligible?.length ? <span className="text-xs text-muted-foreground">Can approve: {people(r.eligible)}</span> : null}
            </span>
          </li>
        ))}
        {rules.conditions.map((c) => (
          <li key={c} className="text-muted-foreground">
            {conditions[c]}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Where the number of required approvals comes from, when it is not the forge. */
export function RequirementNote({ approval }: { approval: ApprovalStatus }) {
  return approval.fromSetting ? (
    <p className="text-xs text-muted-foreground">The number of required approvals comes from this repo's settings in Greenlight.</p>
  ) : null;
}

/** The first names of a long list, and how many more there are. */
function people(logins: string[]): string {
  const shown = 8;
  const more = logins.length - shown;
  return logins.slice(0, shown).join(", ") + (more > 0 ? ` and ${formatCount(more)} more` : "");
}
