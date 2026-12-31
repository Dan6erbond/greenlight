import { CheckCheck, GitCommitHorizontal, MessageSquare, ScanEye, Undo2, X } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useNow } from "@/hooks/use-now";
import { type Activity, domain } from "@/lib/api";
import { ago } from "./format";
import { MaybeLink } from "./pr-row";

const kinds: Record<string, { icon: typeof X; text: string }> = {
  [domain.ActivityKind.ActivityPushed]: { icon: GitCommitHorizontal, text: "pushed commits" },
  [domain.ActivityKind.ActivityCommented]: { icon: MessageSquare, text: "commented" },
  [domain.ActivityKind.ActivityReviewed]: { icon: ScanEye, text: "reviewed" },
  [domain.ActivityKind.ActivityApproved]: { icon: CheckCheck, text: "approved" },
  [domain.ActivityKind.ActivityUnapproved]: { icon: Undo2, text: "withdrew the approval" },
  [domain.ActivityKind.ActivityChangesRequested]: { icon: X, text: "requested changes" },
};

/** Labels and milestone where set, and what happened lately, latest first. */
export function ActivityList({ activity: a }: { activity: Activity }) {
  const now = useNow();
  return (
    <>
      {a.labels.length > 0 ? (
        <ul className="flex flex-wrap gap-1" aria-label="Labels">
          {a.labels.map((l) => (
            <li key={l} className="max-w-full">
              <Badge variant="outline" className="h-auto max-w-full shrink [overflow-wrap:anywhere] whitespace-normal">
                {l}
              </Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {a.milestone ? (
        <p className="flex flex-wrap items-center gap-x-1.5">
          <span className="text-muted-foreground">Milestone</span>
          <MaybeLink url={a.milestone.url}>{a.milestone.title}</MaybeLink>
          {a.milestone.dueOn ? (
            <span className="text-xs text-muted-foreground">
              {/* A date without a time is midnight UTC, so it is shown in UTC. */}
              due {new Date(a.milestone.dueOn).toLocaleDateString(undefined, { timeZone: "UTC" })}
            </span>
          ) : null}
        </p>
      ) : null}
      {a.events.length > 0 ? (
        <ol className="flex flex-col" aria-label="Recent activity">
          {a.events.map((e, i) => {
            const k = kinds[e.kind];
            if (!k) return null;
            return (
              <li key={i} className="flex items-start gap-2">
                <k.icon className="mt-1 size-4 shrink-0 text-muted-foreground" aria-hidden />
                <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3">
                  <MaybeLink url={e.url} className="min-w-0 [overflow-wrap:anywhere]">
                    {e.author || "Someone"} {k.text}
                  </MaybeLink>
                  <span className="text-xs text-muted-foreground">{ago(e.at, now)}</span>
                </span>
              </li>
            );
          })}
        </ol>
      ) : (
        <p className="text-muted-foreground">No pushes, comments or reviews lately.</p>
      )}
    </>
  );
}
