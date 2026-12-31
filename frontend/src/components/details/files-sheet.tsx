import { useQuery } from "@tanstack/react-query";
import { ExternalLink } from "lucide-react";
import type { ReactElement } from "react";
import { FileList } from "@/components/review/file-list";
import { plural } from "@/components/review/format";
import { BrowserLink } from "@/components/review/pr-row";
import { type DashboardPR, filesSinceReviewQuery, type PullRequestKey, pullRequestFilesQuery } from "@/lib/api";
import { DetailQuery } from "./detail-query";
import { DetailSheet } from "./detail-sheet";

/** The pull request's changed files. */
export function FilesSheet({ target, pr, trigger }: { target: PullRequestKey; pr: DashboardPR; trigger: ReactElement }) {
  return (
    <DetailSheet trigger={trigger} title={`Files of #${pr.number}`} description={pr.title}>
      <Files target={target} />
    </DetailSheet>
  );
}

function Files({ target }: { target: PullRequestKey }) {
  return <DetailQuery query={useQuery(pullRequestFilesQuery(target))}>{(d) => <FileList files={d.files} />}</DetailQuery>;
}

/** The files that changed since your last review, with the lines changed since. */
export function FilesSinceReviewSheet({ target, pr, trigger }: { target: PullRequestKey; pr: DashboardPR; trigger: ReactElement }) {
  return (
    <DetailSheet trigger={trigger} title={`Changes in #${pr.number} since your review`} description={pr.title}>
      <FilesSinceReview target={target} pr={pr} />
    </DetailSheet>
  );
}

function FilesSinceReview({ target, pr }: { target: PullRequestKey; pr: DashboardPR }) {
  const query = useQuery(filesSinceReviewQuery(target, pr));
  const url = pr.review?.lastReview?.changesSinceUrl;
  return (
    <DetailQuery query={query}>
      {(d) => (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
            <p>
              {plural(
                d.files.reduce((n, f) => n + f.additions + f.deletions, 0),
                "line",
              )}{" "}
              changed in {plural(d.files.length, "file")}
            </p>
            {url ? (
              <BrowserLink url={url}>
                Open the changes
                <ExternalLink className="size-3.5" aria-hidden />
              </BrowserLink>
            ) : null}
          </div>
          {d.truncated ? (
            <p className="text-warning">The forge lists only the first changed files of a comparison, so some may be missing.</p>
          ) : null}
          <FileList files={d.files} wholeFiles={d.wholeFiles} />
        </div>
      )}
    </DetailQuery>
  );
}
