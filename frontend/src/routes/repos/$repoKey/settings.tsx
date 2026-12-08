import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/repos/$repoKey/settings")({
  component: RepoSettings,
});

/**
 * Placeholder for a repo's settings. The repo key looks like
 * "github:github.com/owner/name"; the router encodes and decodes it.
 */
function RepoSettings() {
  const { repoKey } = Route.useParams();

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-2">
      <h1 className="text-2xl font-semibold tracking-tight">Repo settings</h1>
      <p className="text-sm text-muted-foreground">
        Settings for <code>{repoKey}</code> (its ignore globs) come in a later step.
      </p>
    </div>
  );
}
