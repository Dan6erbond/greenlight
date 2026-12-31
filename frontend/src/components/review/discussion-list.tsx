import { CircleCheck, ExternalLink, MessageSquare } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useNow } from "@/hooks/use-now";
import type { Discussion } from "@/lib/api";
import { CommentBody } from "./comment-body";
import { ago, formatCount } from "./format";
import { BrowserLink } from "./pr-row";

/** Review threads with their comments, the open ones first. */
export function DiscussionList({ discussions }: { discussions: Discussion[] }) {
  if (discussions.length === 0) return <p className="text-muted-foreground">There are no review threads.</p>;
  const groups = [
    { title: "Open", threads: discussions.filter((d) => !d.resolved) },
    { title: "Resolved", threads: discussions.filter((d) => d.resolved) },
  ];
  return (
    <div className="@container flex flex-col gap-6">
      {groups.map((g) =>
        g.threads.length > 0 ? (
          <section key={g.title} className="flex flex-col gap-3" aria-label={`${g.title} threads`}>
            <h3 className="text-xs font-medium text-muted-foreground">
              {g.title} ({formatCount(g.threads.length)})
            </h3>
            <ul className="flex flex-col gap-3">
              {g.threads.map((d) => (
                <Thread key={d.id} discussion={d} />
              ))}
            </ul>
          </section>
        ) : null,
      )}
    </div>
  );
}

function Thread({ discussion: d }: { discussion: Discussion }) {
  const now = useNow();
  const Icon = d.resolved ? CircleCheck : MessageSquare;
  return (
    <li className="flex flex-col gap-3 rounded-lg border p-3">
      <div className="flex flex-col gap-1 @md:flex-row @md:items-start @md:justify-between @md:gap-3">
        <span className="flex min-w-0 items-start gap-1.5 text-xs">
          <Icon className={d.resolved ? "mt-0.5 size-3.5 shrink-0 text-success" : "mt-0.5 size-3.5 shrink-0"} aria-hidden />
          <span className="min-w-0 [overflow-wrap:anywhere] select-text">
            {d.path ? `${d.path}${d.line ? `, line ${d.line}` : ""}` : "On the pull request"}
          </span>
          {d.outdated ? <Badge variant="outline">Outdated</Badge> : null}
        </span>
        <BrowserLink url={d.url} className="shrink-0 text-xs">
          Open the thread
          <ExternalLink className="size-3" aria-hidden />
        </BrowserLink>
      </div>
      <ol className="flex flex-col gap-3">
        {(d.comments ?? []).map((c) => (
          <li key={c.url} className="flex min-w-0 flex-col gap-1">
            <span className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
              <span className="font-medium text-foreground select-text">{c.author || "Deleted user"}</span>
              <BrowserLink url={c.url}>{ago(c.createdAt, now)}</BrowserLink>
            </span>
            <CommentBody html={c.html} baseUrl={c.url} />
          </li>
        ))}
      </ol>
      {d.truncated ? <p className="text-xs text-muted-foreground">The thread has more comments than shown here.</p> : null}
    </li>
  );
}
