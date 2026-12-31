import { useMutation, useQuery } from "@tanstack/react-query";
import { useNavigate, useRouter } from "@tanstack/react-router";
import { useSelector } from "@tanstack/react-store";
import { useCallback, useEffect } from "react";
import { toast } from "sonner";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { usePageActions } from "@/hooks/use-pages";
import {
  addSidebarRepoMutation,
  errorMessage,
  onRepoMenu,
  parseRepoKey,
  type Repo,
  type RepoKey,
  repoKeyOf,
  repoPage,
  repoParamOf,
  removeSidebarRepoMutation,
  type SidebarRepo,
  sidebarReposQuery,
} from "@/lib/api";
import { setAddRepoOpen, shellStore } from "@/stores/shell";
import { escapeClearsSearch, pinnedRepoOf, RepoPicker } from "./repo-picker";

/**
 * The "Add repository" dialog, opened by the "+" on the sidebar's
 * Repositories group and from the command palette: the repo search of the
 * dashboard sheet. Picking a repo adds it to the sidebar (unless a dashboard
 * pins it or it was added before, which the check marks) and opens its page.
 */
export function AddRepoDialog() {
  const open = useSelector(shellStore, (s) => s.addRepoOpen);
  const sidebar = useQuery(sidebarReposQuery);
  const navigate = useNavigate();
  const add = useMutation(addSidebarRepoMutation);
  const listed = new Set((sidebar.data ?? []).map((r) => repoKeyOf(r.repo)));

  const pick = (repo: Repo) => {
    const pinned = pinnedRepoOf(repo);
    const openPage = () => {
      setAddRepoOpen(false);
      void navigate({ to: "/repos/$repoKey", params: { repoKey: repoParamOf(pinned) } });
    };
    if (listed.has(repoKeyOf(pinned))) {
      openPage();
      return;
    }
    add.mutate(pinned, {
      onSuccess: openPage,
      onError: (e) => toast.error("The repo could not be added", { description: errorMessage(e) }),
    });
  };

  return (
    <Dialog open={open} onOpenChange={setAddRepoOpen}>
      <DialogContent
        className="@container grid-cols-1 sm:max-w-xl"
        onEscapeKeyDown={(e) => {
          if (escapeClearsSearch(e)) e.preventDefault();
        }}
      >
        <DialogHeader>
          <DialogTitle>Add a repository</DialogTitle>
          <DialogDescription>
            Pick a repo to list it under Repositories and open its page. Repos that a dashboard pins are listed
            already.
          </DialogDescription>
        </DialogHeader>
        {open ? (
          <RepoPicker
            selected={listed}
            selectedLabel="in the sidebar"
            onSelect={pick}
            noAccountsHint="Log in with the gh or glab command-line tool, then open this dialog again."
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

/**
 * Takes a directly added repo off the sidebar, with an "Undo" in the toast
 * that adds it back through the same account. When its page is open, the app
 * goes back to the start first, so the page does not ask for a repo that is
 * no longer in the sidebar.
 */
export function useRemoveSidebarRepo(): (repo: SidebarRepo) => void {
  const router = useRouter();
  // mutate is stable across renders, so the callback is too.
  const { mutate: remove } = useMutation(removeSidebarRepoMutation);
  const { mutate: add } = useMutation(addSidebarRepoMutation);
  return useCallback(
    (entry: SidebarRepo) => {
      const key: RepoKey = entry.repo;
      // The URL may carry the repo in another casing, so the keys are compared.
      const page = router.state.matches.find((m) => m.routeId === "/repos/$repoKey/");
      const pageRepo = page ? parseRepoKey((page.params as { repoKey: string }).repoKey) : null;
      const leave =
        pageRepo && repoKeyOf(pageRepo) === repoKeyOf(key) ? router.navigate({ to: "/" }) : Promise.resolve();
      void leave.then(() =>
        remove(key, {
          onSuccess: () =>
            toast.success(`Removed ${entry.repo.repoFullPath} from the sidebar`, {
              action: { label: "Undo", onClick: () => add(entry.repo) },
            }),
          onError: (e) => toast.error("The repo could not be removed", { description: errorMessage(e) }),
        }),
      );
    },
    [router, remove, add],
  );
}

/** Whether a sidebar repo can be removed: added directly and pinned by no dashboard. */
export function removable(r: SidebarRepo): boolean {
  return r.direct && r.dashboards.length === 0;
}

/** Acts on the entries picked in a repo's native context menu in the sidebar. */
export function useRepoMenu(): void {
  const navigate = useNavigate();
  const { open, openInSplit, openInWindow } = usePageActions();
  const sidebar = useQuery(sidebarReposQuery);
  const removeRepo = useRemoveSidebarRepo();
  const entries = sidebar.data;
  useEffect(
    () =>
      onRepoMenu((event) => {
        const key = parseRepoKey(event.repo);
        if (!key) return;
        if (event.action === "open") {
          open(repoPage(key));
        } else if (event.action === "split") {
          void openInSplit(repoPage(key));
        } else if (event.action === "window") {
          openInWindow(repoPage(key));
        } else if (event.action === "settings") {
          void navigate({ to: "/repos/$repoKey/settings", params: { repoKey: event.repo } });
        } else if (event.action === "remove") {
          const entry = entries?.find((r) => repoKeyOf(r.repo) === repoKeyOf(key));
          if (entry && removable(entry)) removeRepo(entry);
        }
      }),
    [navigate, open, openInSplit, openInWindow, entries, removeRepo],
  );
}
