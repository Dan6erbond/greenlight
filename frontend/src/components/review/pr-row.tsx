import { cn } from "cn";
import {
  Check,
  CircleAlert,
  CircleCheck,
  CirclePlay,
  Clock,
  ExternalLink,
  GitBranch,
  GitMerge,
  LoaderCircle,
  MessageSquare,
  MessageSquareReply,
  RotateCcw,
  X,
} from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { useNow } from "@/hooks/use-now";
import {
  type ApprovalStatus,
  type Capabilities,
  type DashboardPR,
  domain,
  openInBrowser,
  type ThreadView,
} from "@/lib/api";
import { reviewerIcons } from "./approval-details";
import { DetailButton } from "./detail-button";
import { ago, formatCount, isKnownTime, plural, since } from "./format";
import { useRowTabIndex } from "./list-navigation";
import { filesViewed, linesSplit, reviewSegments } from "./lines-progress";
import { ProgressBar, ProgressRing } from "./progress";
import { actionLabel, blockerCount, ReadinessRing } from "./readiness";
import type { Opener, RowDetails } from "./row-details";

/** The colour of a status badge, from the theme's status tokens. */
export type Tone = "success" | "warning" | "danger" | "info" | "neutral";

const toneClasses: Record<Tone, string> = {
  success: "border-transparent bg-success/15 text-success",
  warning: "border-transparent bg-warning/15 text-warning",
  danger: "border-transparent bg-danger/15 text-danger",
  info: "border-transparent bg-info/15 text-info",
  neutral: "",
};

export function StatusBadge({ tone, children, title }: { tone: Tone; children: ReactNode; title?: string }) {
  return (
    // Some hold a button, whose focus ring and underline reach past the badge.
    <Badge variant="outline" className={cn("overflow-visible", toneClasses[tone])} title={title}>
      {children}
    </Badge>
  );
}

/**
 * A link that opens in the system's browser. It is a button, not an anchor,
 * so the window shows no web-page affordances such as a URL preview.
 */
export function BrowserLink({ url, children, className, ...props }: { url: string } & ComponentProps<"button">) {
  return (
    <button
      tabIndex={useRowTabIndex()}
      {...props}
      type="button"
      className={cn(
        "inline-flex min-h-6 items-center gap-1 rounded-sm text-left underline-offset-2 hover:underline focus-visible:underline focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none",
        className,
      )}
      onClick={() => void openInBrowser(url)}
    >
      {children}
    </button>
  );
}

/**
 * Text that opens `url` in the browser when there is one, and plain
 * (selectable) text otherwise.
 */
export function MaybeLink({ url, children, className, ...props }: { url?: string } & ComponentProps<"button"> & ComponentProps<"span">) {
  return url ? (
    <BrowserLink url={url} className={className} {...props}>
      {children}
    </BrowserLink>
  ) : (
    <span className={cn("select-text", className)} {...props}>
      {children}
    </span>
  );
}

/** A repo to name beside a pull request, with its web page when known. */
export type RepoLabel = { name: string; url?: string };

/** A small icon-and-text fact in a row's meta line. */
function Fact({ icon: Icon, children, className }: { icon: typeof Clock; children: ReactNode; className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1", className)}>
      <Icon className="size-3.5 shrink-0" aria-hidden />
      {children}
    </span>
  );
}

const checkFacts: Record<string, { icon: typeof Clock; className: string; text: string }> = {
  [domain.CheckState.ChecksPassing]: { icon: CircleCheck, className: "text-success", text: "Checks pass" },
  [domain.CheckState.ChecksFailing]: { icon: CircleAlert, className: "text-danger", text: "Checks fail" },
  [domain.CheckState.ChecksPending]: { icon: LoaderCircle, className: "text-warning", text: "Checks running" },
  [domain.CheckState.ChecksManual]: { icon: CirclePlay, className: "text-warning", text: "Checks wait for a manual job" },
};

/** The CI state of a pull request in words; undefined without checks. */
export function checksText(status: DashboardPR["checkStatus"]): string | undefined {
  return checkFacts[status.state]?.text;
}

/** The CI state of a pull request, which `open` makes open the runs and jobs behind it. */
export function ChecksFact({ status, open }: { status: DashboardPR["checkStatus"]; open: Opener }) {
  const fact = checkFacts[status.state];
  if (!fact) return null;
  return (
    <Fact icon={fact.icon} className={fact.className}>
      {open(<DetailButton shortcut="C">{fact.text}</DetailButton>)}
    </Fact>
  );
}

/** Approvals against the requirement that applies, in words. */
export function approvalText(a: ApprovalStatus): { text: string; tone: Tone } {
  if (a.changesRequested) return { text: "Changes requested", tone: "danger" };
  switch (a.requirement.kind) {
    case domain.ApprovalRequirementKind.ApprovalsCount:
      return {
        text: `${a.given} of ${plural(a.requirement.required, "approval")}`,
        tone: a.met ? "success" : "neutral",
      };
    case domain.ApprovalRequirementKind.ApprovalsVerdict:
      return a.met
        ? { text: `Approved (${plural(a.given, "approval")})`, tone: "success" }
        : { text: a.given > 0 ? `${plural(a.given, "approval")}, more required` : "Approval required", tone: "neutral" };
    default:
      return { text: a.given > 0 ? plural(a.given, "approval") : "No approval required", tone: a.given > 0 ? "success" : "neutral" };
  }
}

function ApprovalFact({ approval, open }: { approval: ApprovalStatus; open: Opener }) {
  const { text, tone } = approvalText(approval);
  return (
    <Fact
      icon={approval.changesRequested ? X : Check}
      className={tone === "success" ? "text-success" : tone === "danger" ? "text-danger" : undefined}
    >
      {open(<DetailButton shortcut="A">{text}</DetailButton>)}
    </Fact>
  );
}

/** When the pull request last changed, opening its recent activity. */
function UpdatedFact({ pr, open }: { pr: DashboardPR; open: Opener }) {
  const now = useNow();
  return open(<DetailButton shortcut="U">Updated {ago(pr.updatedAt, now)}</DetailButton>);
}

/** "#12 Title", opening the pull request in the browser. */
function Title({ pr }: { pr: DashboardPR }) {
  return (
    <button
      type="button"
      tabIndex={useRowTabIndex()}
      aria-keyshortcuts="O"
      className="min-w-0 text-left text-sm font-medium underline-offset-2 hover:underline focus-visible:underline focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
      onClick={() => void openInBrowser(pr.url)}
      title="Open in the browser. Press O while the focus is on the pull request"
    >
      <span className="font-normal text-muted-foreground tabular-nums">#{pr.number}</span> {pr.title}
    </button>
  );
}

/**
 * Repo, author and branches, shown under the title; each has a hover card and
 * opens its page in the browser where the forge has one.
 */
function Origin({ pr, repo, details }: { pr: DashboardPR; repo?: RepoLabel; details: RowDetails }) {
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
      {repo ? details.repo(<MaybeLink url={repo.url}>{repo.name}</MaybeLink>) : null}
      {repo ? <span aria-hidden>·</span> : null}
      {details.author(<MaybeLink url={pr.authorUrl}>{pr.author}</MaybeLink>)}
      <span aria-hidden>·</span>
      <Fact icon={GitBranch} className="min-w-0">
        <span className="inline-flex min-w-0 flex-wrap items-center gap-x-1">
          {details.headBranch(
            <MaybeLink url={pr.headBranchUrl} className="min-w-0 truncate">
              {pr.headBranch}
            </MaybeLink>,
          )}
          <span>into</span>
          {details.baseBranch(
            <MaybeLink url={pr.baseBranchUrl} className="min-w-0 truncate">
              {pr.baseBranch}
            </MaybeLink>,
          )}
        </span>
      </Fact>
    </span>
  );
}

/** How long the pull request has waited, prominently on the row's right. */
function Waiting({ label, title }: { label: string; title: string }) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-foreground/80" title={title}>
      <Clock className="size-3.5" aria-hidden />
      {label}
    </span>
  );
}

/** Threads where someone waits for your answer, each linking to the thread. */
function AwaitingThreads({ threads, verb }: { threads: ThreadView[]; verb: string }) {
  const now = useNow();
  if (threads.length === 0) return null;
  return (
    <ul className="flex flex-col gap-0.5 text-xs" aria-label="Threads waiting for your answer">
      {threads.map((t) => (
        <li key={t.id} className="flex items-center gap-1.5 text-info">
          <MessageSquareReply className="size-3.5 shrink-0" aria-hidden />
          <BrowserLink url={t.url}>
            {t.lastCommentAuthor} {verb} {isKnownTime(t.lastCommentAt) ? ago(t.lastCommentAt, now) : ""}
          </BrowserLink>
        </li>
      ))}
    </ul>
  );
}

const ringSlot = "flex w-11 shrink-0 justify-center pt-0.5";

/**
 * One pull request on a "Reviewing" dashboard: lines reviewed as a circle,
 * files viewed as a bar, its size, how long it has waited for you, checks,
 * approvals, your last review with the "changes since" link and the
 * re-review badge, and the threads you started that the author answered.
 * `details` is what its figures open; `action` is a button for the row, shown
 * below its figures.
 */
export function ReviewingRow({
  pr,
  caps,
  repo,
  details,
  action,
}: {
  pr: DashboardPR;
  caps: Capabilities;
  repo?: RepoLabel;
  details: RowDetails;
  action?: ReactNode;
}) {
  const now = useNow();
  const r = pr.review;
  if (!r) return null;
  const t = r.totals;
  const sinceOpened = pr.waitingSince === pr.createdAt;
  const replied = (r.myOpenThreads ?? []).filter((th) => th.authorReplied);
  const otherOpen = (r.myOpenThreads?.length ?? 0) - replied.length;
  const viewedKnown = caps.viewedFiles !== domain.ViewedFilesSupport.ViewedFilesUnsupported;

  return (
    <div className={cn("@container flex gap-3 px-3 py-3", pr.dimmed && "opacity-55")}>
      <div className={ringSlot}>
        <ProgressRing segments={reviewSegments(t, "lines", "Lines reviewed")} label="Lines reviewed" />
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex flex-col gap-1 @lg:flex-row @lg:items-start @lg:justify-between @lg:gap-3">
          <div className="flex min-w-0 flex-col gap-0.5">
            <Title pr={pr} />
            <Origin pr={pr} repo={repo} details={details} />
          </div>
          {isKnownTime(pr.waitingSince) && !pr.dimmed ? (
            <Waiting
              label={`Waiting ${since(pr.waitingSince, now)}`}
              title={sinceOpened ? "Since the pull request was opened" : "Since your review was requested"}
            />
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {pr.draft ? <StatusBadge tone="neutral">Draft</StatusBadge> : null}
          {pr.dimmed ? (
            <StatusBadge tone="neutral" title="Shown so the stack stays whole; not counted in any total">
              Outside this view
            </StatusBadge>
          ) : null}
          {t.reReview ? (
            <StatusBadge tone="warning">
              <RotateCcw aria-hidden />
              {r.linesSinceReview == null
                ? "Changed since your review"
                : details.filesSinceReview(
                    <DetailButton shortcut="R">{plural(r.linesSinceReview, "line")} since your review</DetailButton>,
                  )}
            </StatusBadge>
          ) : null}
          {t.reReview && r.lastReview?.changesSinceUrl ? (
            <BrowserLink url={r.lastReview.changesSinceUrl} className="text-xs">
              Changes since your review
              <ExternalLink className="size-3" aria-hidden />
            </BrowserLink>
          ) : null}
          {r.authorRepliedThreads > 0 ? (
            <StatusBadge tone="info">
              <MessageSquareReply aria-hidden />
              {details.discussions(<DetailButton shortcut="D">{plural(r.authorRepliedThreads, "author reply", "author replies")}</DetailButton>)}
            </StatusBadge>
          ) : null}
          {r.reviewRequested ? <StatusBadge tone="neutral">Review requested</StatusBadge> : null}
          {r.assigned ? <StatusBadge tone="neutral">Assigned</StatusBadge> : null}
        </div>
        {viewedKnown && t.files > 0 ? (
          <div className="flex max-w-md items-center gap-2 text-xs text-muted-foreground">
            <ProgressBar segments={reviewSegments(t, "files", "Files viewed")} label="Files viewed" className="w-28 shrink-0" />
            {details.files(
              <DetailButton
                shortcut="F"
                title={caps.viewedFiles === domain.ViewedFilesSupport.ViewedFilesInferred ? "Inferred from the files unchanged since your last review" : undefined}
              >
                {filesViewed(t)}
              </DetailButton>,
            )}
          </div>
        ) : null}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span title={linesSplit(t)}>
            {t.remainingLines === 0 ? "Nothing left to review" : `${formatCount(t.remainingLines)} of ${formatCount(t.lines)} lines left`}
          </span>
          <span className="tabular-nums">
            <span className="text-success">+{formatCount(t.additions)}</span>{" "}
            <span className="text-danger">−{formatCount(t.deletions)}</span> in {plural(t.files, "file")}
          </span>
          {t.excludedFiles > 0 ? (
            <span title="Left out by the ignore globs or marked generated in .gitattributes">
              {plural(t.excludedFiles, "file")} ignored ({formatCount(t.excludedLines)} lines)
            </span>
          ) : null}
          <ChecksFact status={pr.checkStatus} open={details.checks} />
          <ApprovalFact approval={r.approval} open={details.approvals} />
          {r.lastReview && isKnownTime(r.lastReview.at) ? (
            <span>Your last review {ago(r.lastReview.at, now)}</span>
          ) : null}
          {otherOpen > 0 ? (
            <Fact icon={MessageSquare}>
              {details.discussions(<DetailButton shortcut="D">{plural(otherOpen, "open thread")} you started</DetailButton>)}
            </Fact>
          ) : null}
          <UpdatedFact pr={pr} open={details.activity} />
        </div>
        <AwaitingThreads threads={replied} verb="replied" />
        {action}
      </div>
    </div>
  );
}

/**
 * One of your pull requests on a "My PRs" dashboard: merge readiness as a
 * circle with the checks in its popover, what it needs from you, the
 * reviewers and their verdicts, threads, checks, conflicts, commits behind
 * where the forge reports them, and how long since a reviewer last acted.
 * `details` is what its figures open.
 */
export function MyPRRow({ pr, caps, repo, details }: { pr: DashboardPR; caps: Capabilities; repo?: RepoLabel; details: RowDetails }) {
  const now = useNow();
  const m = pr.mine;
  const noActivity = pr.waitingSince === pr.createdAt;

  return (
    <div className={cn("@container flex gap-3 px-3 py-3", pr.dimmed && "opacity-55")}>
      <div className={ringSlot}>{m ? <ReadinessRing pr={pr} mine={m} /> : null}</div>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex flex-col gap-1 @lg:flex-row @lg:items-start @lg:justify-between @lg:gap-3">
          <div className="flex min-w-0 flex-col gap-0.5">
            <Title pr={pr} />
            <Origin pr={pr} repo={repo} details={details} />
          </div>
          {m && isKnownTime(pr.waitingSince) ? (
            <Waiting
              label={noActivity ? `No reviewer activity in ${since(pr.waitingSince, now)}` : `Reviewers quiet for ${since(pr.waitingSince, now)}`}
              title={noActivity ? "Since the pull request was opened" : "Since the last review or comment by a reviewer"}
            />
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {pr.draft ? <StatusBadge tone="neutral">Draft</StatusBadge> : null}
          {pr.dimmed ? (
            <StatusBadge tone="neutral" title="Shown so the stack stays whole; not counted in any total">
              Outside this view
            </StatusBadge>
          ) : null}
          {m?.readyToMerge ? (
            <StatusBadge tone="success">
              <GitMerge aria-hidden />
              Ready to merge
            </StatusBadge>
          ) : null}
          {m && blockerCount(m) > 0 ? <StatusBadge tone="info">Blocked by {plural(blockerCount(m), "pull request")}</StatusBadge> : null}
          {m?.blockedByBelow && blockerCount(m) === 0 ? <StatusBadge tone="info">Waits for the pull request below</StatusBadge> : null}
          {m?.needsMyAction
            ? (m.actionReasons ?? []).map((reason) => (
                <StatusBadge key={reason} tone="danger">
                  {actionLabel(reason, m)}
                </StatusBadge>
              ))
            : null}
          {m?.waitingOnReviewers ? <StatusBadge tone="info">Waiting on reviewers</StatusBadge> : null}
        </div>
        {m ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            {(m.reviewers ?? []).length > 0 ? (
              <span className="inline-flex flex-wrap items-center gap-x-2" aria-label="Reviewers">
                {(m.reviewers ?? []).map((rv) => {
                  const s = reviewerIcons[rv.state] ?? reviewerIcons[domain.ReviewerState.ReviewerPending];
                  if (!s) return null;
                  return (
                    <span key={rv.login} className="inline-flex items-center gap-1" title={`${rv.name || rv.login} ${s.label}`}>
                      <s.icon className={cn("size-3.5", s.className)} aria-label={s.label} />
                      <span className="select-text">{rv.login}</span>
                    </span>
                  );
                })}
              </span>
            ) : (
              <span>No reviewers yet</span>
            )}
            <ApprovalFact approval={m.approval} open={details.approvals} />
            {caps.threadResolution && m.openThreads + m.resolvedThreads > 0 ? (
              <Fact icon={MessageSquare}>
                {details.discussions(
                  <DetailButton shortcut="D">
                    {formatCount(m.openThreads)} open, {formatCount(m.resolvedThreads)} resolved
                  </DetailButton>,
                )}
              </Fact>
            ) : null}
            <ChecksFact status={pr.checkStatus} open={details.checks} />
            {caps.commitsBehind && m.commitsBehind > 0 ? (
              <span>
                {plural(m.commitsBehind, "commit")} behind {pr.baseBranch}
              </span>
            ) : null}
            <UpdatedFact pr={pr} open={details.activity} />
          </div>
        ) : null}
        {m ? <AwaitingThreads threads={m.threadsAwaitingMe ?? []} verb="wrote" /> : null}
      </div>
    </div>
  );
}
