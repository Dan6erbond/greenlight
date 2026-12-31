import { createFileRoute } from "@tanstack/react-router";
import { SplitView } from "@/components/pages/split-view";
import { parseRepoKey, repoPage } from "@/lib/api";

/**
 * A repo page as the main page, with the pages split beside it. The repo key
 * looks like "github:github.com/owner/name"; the router encodes and decodes it.
 */
export const Route = createFileRoute("/repos/$repoKey/")({
  component: RepoRoute,
});

function RepoRoute() {
  const { repoKey } = Route.useParams();
  const repo = parseRepoKey(repoKey);
  if (!repo) return <p className="text-muted-foreground">This page does not exist.</p>;
  return <SplitView main={repoPage(repo)} />;
}
