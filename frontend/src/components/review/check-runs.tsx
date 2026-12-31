import { cn } from "cn";
import { Ban, CircleAlert, CircleCheck, CircleDashed, CircleMinus, CirclePlay, Clock, ExternalLink, LoaderCircle } from "lucide-react";
import { useNow } from "@/hooks/use-now";
import { type CheckRuns, domain, type Job } from "@/lib/api";
import { isKnownTime, since } from "./format";
import { MaybeLink } from "./pr-row";

const states: Record<string, { icon: typeof CircleCheck; className: string; label: string }> = {
  [domain.JobState.JobFailed]: { icon: CircleAlert, className: "text-danger", label: "failed" },
  [domain.JobState.JobCanceled]: { icon: Ban, className: "text-danger", label: "canceled" },
  [domain.JobState.JobRunning]: { icon: LoaderCircle, className: "text-warning", label: "running" },
  [domain.JobState.JobPending]: { icon: Clock, className: "text-warning", label: "pending" },
  [domain.JobState.JobManual]: { icon: CirclePlay, className: "text-muted-foreground", label: "waits to be started" },
  [domain.JobState.JobSucceeded]: { icon: CircleCheck, className: "text-success", label: "passed" },
  [domain.JobState.JobNeutral]: { icon: CircleDashed, className: "text-muted-foreground", label: "neutral" },
  [domain.JobState.JobSkipped]: { icon: CircleMinus, className: "text-muted-foreground", label: "skipped" },
};
// The order of the jobs: what needs attention first.
const order = Object.keys(states);

/** Pipelines or workflow runs with their jobs, those that need attention first. */
export function CheckRunList({ checks }: { checks: CheckRuns }) {
  if (checks.runs.length === 0 && !checks.unreadable) return <p className="text-muted-foreground">No checks ran on the latest commit.</p>;
  return (
    <div className="flex flex-col gap-3">
      {checks.runs.map((run, i) => (
        // Two runs can share a name and have no address.
        <section key={i} className="flex flex-col gap-1" aria-label={run.name}>
          <h3 className="flex items-start gap-2 font-medium">
            {run.state ? <StateIcon state={run.state} /> : null}
            <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3">
              <MaybeLink url={run.url} className="min-w-0 [overflow-wrap:anywhere]">
                {run.name}
                {run.url ? <ExternalLink className="size-3 shrink-0" aria-hidden /> : null}
              </MaybeLink>
              <Duration start={run.startedAt} end={run.finishedAt} />
            </span>
          </h3>
          {run.state === domain.JobState.JobManual ? (
            <p className="text-xs text-muted-foreground">Nothing is running. The pipeline waits for someone to start a manual job.</p>
          ) : null}
          <ul className="flex flex-col">
            {(run.jobs ?? [])
              .toSorted((a, b) => rank(a) - rank(b))
              .map((job, j) => (
                <li key={j} className="flex items-start gap-2">
                  <StateIcon state={job.state} mayFail={job.mayFail} />
                  <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3">
                    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5">
                      <MaybeLink url={job.url} className="min-w-0 [overflow-wrap:anywhere]">
                        {job.name}
                      </MaybeLink>
                      <span className="text-xs text-muted-foreground">
                        {[job.stage, job.description, job.state === domain.JobState.JobFailed && job.mayFail ? "may fail" : ""].filter(Boolean).join(", ")}
                      </span>
                    </span>
                    <Duration start={job.startedAt} end={job.finishedAt} />
                  </span>
                </li>
              ))}
          </ul>
        </section>
      ))}
      {checks.unreadable ? <p className="text-xs text-muted-foreground">Your account may not read some of the checks.</p> : null}
      {checks.truncated ? <p className="text-xs text-muted-foreground">There are more jobs than shown here.</p> : null}
    </div>
  );
}

/** Jobs that may fail do not need attention when they do. */
function rank(j: Job): number {
  return order.indexOf(j.mayFail && j.state === domain.JobState.JobFailed ? domain.JobState.JobManual : j.state);
}

function StateIcon({ state, mayFail }: { state: domain.JobState; mayFail?: boolean }) {
  const s = states[state];
  if (!s) return null;
  const className = mayFail && state === domain.JobState.JobFailed ? "text-warning" : s.className;
  return <s.icon className={cn("mt-1 size-4 shrink-0", className)} aria-label={s.label} />;
}

function Duration({ start, end }: { start: string | null; end: string | null }) {
  const now = useNow();
  if (!isKnownTime(start)) return null;
  return (
    <span className="text-xs font-normal whitespace-nowrap text-muted-foreground tabular-nums">
      {isKnownTime(end) ? since(start, new Date(end).getTime()) : `for ${since(start, now)}`}
    </span>
  );
}
