import { useMutation, useMutationState } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import { formatCount, plural } from "@/components/review/format";
import type { MarkViewed } from "@/components/review/mark-viewed-button";
import {
  errorMessage,
  type MarkViewedProgress,
  type MarkViewedRequest,
  type MarkViewedResult,
  markViewedMutation,
  onMarkViewed,
  parseRepoKey,
  repoKeyOf,
} from "@/lib/api";

/**
 * Marking files as viewed from the items of a dashboard (dashboardId) or a
 * repo page (0): starts it, follows its progress and reports the outcome in
 * a toast.
 */
export function useMarkViewed(dashboardId: number): MarkViewed {
  const { mutate } = useMutation({
    ...markViewedMutation,
    onSuccess: async (res, ...rest) => {
      await markViewedMutation.onSuccess?.(res, ...rest);
      report(res);
    },
    onError: reportError,
  });
  const running = useMutationState({
    filters: { mutationKey: markViewedMutation.mutationKey, status: "pending" },
    select: (m) => m.state.variables as MarkViewedRequest,
  });
  const [progress, setProgress] = useState<MarkViewedProgress>();
  useEffect(() => onMarkViewed(setProgress), []);

  return useMemo(
    () => ({
      mark: (item, numbers) => {
        const repo = parseRepoKey(item.repo.key);
        if (repo) mutate({ id: crypto.randomUUID(), dashboardId, repo, numbers });
      },
      running: (item, numbers) => {
        const req = running.find((r) => repoKeyOf(r.repo) === item.repo.key && r.numbers?.some((n) => numbers.includes(n)));
        if (!req) return undefined;
        return progress?.id === req.id ? progress : { done: 0, total: 0 };
      },
    }),
    [dashboardId, mutate, running, progress],
  );
}

function reportError(e: Error) {
  toast.error("The files could not be marked as viewed", { description: errorMessage(e) });
}

function report(res: MarkViewedResult) {
  const [first] = res.failures;
  const details: string[] = [];
  if (first) {
    const more = res.failures.length - 1;
    details.push(`#${first.number} ${first.path}: ${first.message}${more > 0 ? ` ${plural(more, "more file")} failed too.` : ""}`);
  }
  if (res.refreshProblem) details.push(`The pull requests could not be read again: ${res.refreshProblem} Refresh to see their current state.`);
  const description = details.length > 0 ? details.join(" ") : undefined;
  if (res.marked === 0 && first) {
    toast.error("No file could be marked as viewed", { description });
  } else if (first) {
    toast.warning(`${formatCount(res.marked)} of ${plural(res.marked + res.failures.length, "file")} marked as viewed`, { description });
  } else if (description) {
    toast.warning(`${plural(res.marked, "file")} marked as viewed`, { description });
  } else {
    toast.success(res.marked === 0 ? "No file was left to mark as viewed" : `${plural(res.marked, "file")} marked as viewed`);
  }
}
