import { useQuery } from "@tanstack/react-query";
import type { ReactElement } from "react";
import { ago, formatCount, plural } from "@/components/review/format";
import { HoverDetails } from "@/components/review/hover-details";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { useNow } from "@/hooks/use-now";
import { authorCardQuery, branchesQuery, type Commit, type DashboardPR, type PullRequestKey, repoCardQuery } from "@/lib/api";
import { DetailQuery } from "./detail-query";

interface CardProps {
  target: PullRequestKey;
  pr: DashboardPR;
  trigger: ReactElement;
}

/** The author's name, avatar and open pull requests in the repo. */
export function AuthorHoverCard({ target, pr, trigger }: CardProps) {
  return (
    <HoverDetails trigger={trigger}>
      <Author target={target} login={pr.author} />
    </HoverDetails>
  );
}

function Author({ target, login }: { target: PullRequestKey; login: string }) {
  const shown = 5;
  return (
    <DetailQuery query={useQuery(authorCardQuery(target, login))}>
      {(a) => (
        <>
          <div className="flex items-center gap-2">
            <Avatar size="lg">
              <AvatarImage src={a.avatarUrl} alt="" />
              <AvatarFallback>{login.slice(0, 2).toUpperCase()}</AvatarFallback>
            </Avatar>
            <div className="flex min-w-0 flex-col">
              <span className="font-medium">{a.name || login}</span>
              {a.name ? <span className="text-xs text-muted-foreground">{login}</span> : null}
            </div>
          </div>
          <p className="text-xs text-muted-foreground">{plural(a.openPrs.length, "open pull request")} in this repo</p>
          <ul className="flex flex-col gap-1 text-xs">
            {a.openPrs.slice(0, shown).map((title) => (
              <li key={title}>{title}</li>
            ))}
            {a.openPrs.length > shown ? <li className="text-muted-foreground">and {formatCount(a.openPrs.length - shown)} more</li> : null}
          </ul>
        </>
      )}
    </DetailQuery>
  );
}

/** The repo's description, default branch and number of open pull requests. */
export function RepoHoverCard({ target, trigger }: Omit<CardProps, "pr">) {
  return (
    <HoverDetails trigger={trigger}>
      <Repo target={target} />
    </HoverDetails>
  );
}

function Repo({ target }: { target: PullRequestKey }) {
  return (
    <DetailQuery query={useQuery(repoCardQuery(target))}>
      {(r) => (
        <>
          <p className="font-medium">{target.repo.repoFullPath}</p>
          {r.description ? <p>{r.description}</p> : null}
          <p className="text-xs text-muted-foreground">
            {plural(r.openPrs, "open pull request")}
            {r.defaultBranch ? `, default branch ${r.defaultBranch}` : ""}
          </p>
        </>
      )}
    </DetailQuery>
  );
}

/** The latest commit of the source or target branch, and how far the two are apart. */
export function BranchHoverCard({ target, pr, side, trigger }: CardProps & { side: "head" | "base" }) {
  return (
    <HoverDetails trigger={trigger}>
      <p className="font-medium">{side === "head" ? pr.headBranch : pr.baseBranch}</p>
      <Branch target={target} pr={pr} side={side} />
    </HoverDetails>
  );
}

function Branch({ target, pr, side }: { target: PullRequestKey; pr: DashboardPR; side: "head" | "base" }) {
  return (
    <DetailQuery query={useQuery(branchesQuery(target))}>
      {(b) => {
        const commit = b[side];
        return (
          <>
            {commit ? <LatestCommit commit={commit} /> : <p className="text-muted-foreground">The branch no longer exists.</p>}
            <p className="text-xs text-muted-foreground">
              {side === "head" ? "" : `${pr.headBranch} is `}
              {plural(b.ahead, "commit")} ahead and {formatCount(b.behind)} behind
              {side === "head" ? ` ${pr.baseBranch}` : ""}
            </p>
          </>
        );
      }}
    </DetailQuery>
  );
}

function LatestCommit({ commit: c }: { commit: Commit }) {
  const now = useNow();
  return (
    <div className="flex flex-col">
      <span>{c.title}</span>
      <span className="text-xs text-muted-foreground">
        <span className="font-mono">{c.sha.slice(0, 8)}</span> by {c.author}, {ago(c.at, now)}
      </span>
    </div>
  );
}
