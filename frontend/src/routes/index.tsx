import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { CircleSlash, PowerOff, RefreshCw, Server as ServerIcon, TriangleAlert } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  type Account,
  type Capabilities,
  domain,
  errorMessage,
  type Problem,
  type ProviderStatus,
  providersQuery,
  type Server,
} from "@/lib/api";

export const Route = createFileRoute("/")({
  component: DashboardsStart,
});

/**
 * Labels for the sources Greenlight knows. Sources are open identifiers, so
 * an unknown one (from a provider added later) is shown as it is.
 */
const sourceLabel: Record<string, string> = {
  [domain.SourceKind.SourceGitHubCLI]: "gh CLI",
  [domain.SourceKind.SourceGitLabCLI]: "glab CLI",
  [domain.SourceKind.SourceManual]: "Added in Greenlight",
};

const problemLabel: Record<string, string> = {
  [domain.ProblemKind.ProblemSourceMissing]: "Not installed",
  [domain.ProblemKind.ProblemNotLoggedIn]: "Not logged in or token invalid",
  [domain.ProblemKind.ProblemSourceFailed]: "Could not be read",
};

const viewedLabel: Record<string, string> = {
  [domain.ViewedFilesSupport.ViewedFilesNative]: "Viewed files",
  [domain.ViewedFilesSupport.ViewedFilesInferred]: "Viewed files (inferred)",
};

/**
 * The dashboards start screen. Until dashboards exist it lists the providers,
 * the servers they reach and the accounts on each server.
 */
function DashboardsStart() {
  const providers = useQuery(providersQuery);

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 sm:gap-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">Dashboards</h1>
          <p className="text-sm text-muted-foreground">
            Dashboards come in a later step. For now, these are the servers and accounts Greenlight can use.
          </p>
        </div>
        <Button
          variant="outline"
          className="h-10 w-full shrink-0 sm:w-auto"
          onClick={() => providers.refetch()}
          disabled={providers.isFetching}
        >
          <RefreshCw className={providers.isFetching ? "animate-spin" : undefined} aria-hidden />
          Refresh
        </Button>
      </div>
      {providers.isPending ? (
        <div className="flex flex-col gap-4" aria-label="Loading providers">
          <Skeleton className="h-40 w-full rounded-xl" />
          <Skeleton className="h-40 w-full rounded-xl" />
        </div>
      ) : providers.isError ? (
        <div role="alert" className="flex items-start gap-2 text-sm text-destructive">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
          <span>Could not list the providers: {errorMessage(providers.error)}</span>
        </div>
      ) : (
        providers.data.map((p) => <ProviderCard key={p.kind} provider={p} />)
      )}
    </div>
  );
}

/**
 * One provider with its servers and problems. The card adapts to its own
 * width through container queries, not to the window, so it also fits a
 * narrow column later.
 */
function ProviderCard({ provider }: { provider: ProviderStatus }) {
  const accountCount = provider.servers.reduce((n, s) => n + s.accounts.length, 0);
  return (
    <div className="@container">
      <Card className={provider.enabled ? undefined : "opacity-70"}>
        <CardHeader className="flex flex-col gap-2 @sm:flex-row @sm:items-start @sm:justify-between @sm:gap-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <CardTitle>{provider.name}</CardTitle>
            <CardDescription>
              {provider.enabled
                ? `${plural(provider.servers.length, "server")}, ${plural(accountCount, "account")}`
                : "Turned off in the settings."}
            </CardDescription>
          </div>
          {provider.enabled ? null : (
            <Badge variant="outline">
              <PowerOff aria-hidden />
              Off
            </Badge>
          )}
        </CardHeader>
        {provider.enabled ? (
          <CardContent className="flex flex-col gap-4">
            {provider.servers.length === 0 ? (
              <p className="text-sm text-muted-foreground">No servers with a working login found.</p>
            ) : (
              <ul className="flex flex-col gap-3">
                {provider.servers.map((s) => (
                  <ServerItem key={s.host} server={s} />
                ))}
              </ul>
            )}
            {provider.problems.length > 0 ? <ProblemList kind={provider.kind} problems={provider.problems} /> : null}
          </CardContent>
        ) : null}
      </Card>
    </div>
  );
}

/** What a server can report, as small badges. */
function CapabilityBadges({ capabilities }: { capabilities: Capabilities }) {
  const labels = [
    viewedLabel[capabilities.viewedFiles],
    capabilities.nativeStacks ? "Native stacks" : null,
    capabilities.approvalCount ? "Approval count" : capabilities.approvalVerdict ? "Approval verdict" : null,
    capabilities.threadResolution ? "Resolvable threads" : null,
    capabilities.commitsBehind ? "Commits behind" : null,
  ].filter((l): l is string => Boolean(l));
  return (
    <ul className="flex flex-wrap gap-1.5" aria-label="What this server reports">
      {labels.map((l) => (
        <li key={l}>
          <Badge variant="secondary">{l}</Badge>
        </li>
      ))}
    </ul>
  );
}

function ServerItem({ server }: { server: Server }) {
  return (
    <li className="rounded-lg border p-3">
      <div className="flex flex-col gap-1 @sm:flex-row @sm:items-center @sm:justify-between @sm:gap-4">
        <div className="flex min-w-0 items-center gap-2">
          <ServerIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          <span className="truncate font-medium">{server.host}</span>
        </div>
        <span className="truncate text-xs text-muted-foreground">From {sourceList(server.sources)}</span>
      </div>
      <div className="mt-2">
        <CapabilityBadges capabilities={server.capabilities} />
      </div>
      <ul className="mt-2 divide-y">
        {server.accounts.map((acc) => (
          <AccountRow key={acc.login} account={acc} showSources={server.sources.length > 1} />
        ))}
      </ul>
    </li>
  );
}

/**
 * One login. When several sources know the server, the row says which of them
 * know this login; the first one hands out its token.
 */
function AccountRow({ account, showSources }: { account: Account; showSources: boolean }) {
  return (
    <li className="flex min-h-10 items-center justify-between gap-4 py-1.5">
      <div className="flex min-w-0 flex-col">
        <span className="truncate text-sm">{account.login}</span>
        {showSources ? (
          <span className="truncate text-xs text-muted-foreground">From {sourceList(account.sources)}</span>
        ) : null}
      </div>
      {account.active ? <Badge>Active</Badge> : null}
    </li>
  );
}

/** The reasons discovery found fewer servers or accounts than it might have. */
function ProblemList({ kind, problems }: { kind: string; problems: Problem[] }) {
  const headingId = `problems-${kind}`;
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-2">
      <h3 id={headingId} className="text-sm font-medium">
        Problems
      </h3>
      <ul className="flex flex-col gap-2">
        {problems.map((p) => (
          <li
            key={`${p.source}:${p.host}:${p.kind}:${p.message}`}
            className="flex items-start gap-2 rounded-lg bg-muted/50 p-3 text-sm"
          >
            {p.kind === domain.ProblemKind.ProblemSourceMissing ? (
              <CircleSlash className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
            ) : (
              <TriangleAlert className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
            )}
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-medium">{problemLabel[p.kind] ?? "Problem"}</span>
                <Badge variant="secondary">{sourceLabel[p.source] ?? p.source}</Badge>
                {p.host ? <span className="truncate text-xs text-muted-foreground">{p.host}</span> : null}
              </div>
              <p className="break-words text-muted-foreground">{p.message}</p>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The sources that know a server or account, highest precedence first. */
function sourceList(sources: string[]): string {
  return sources.map((s) => sourceLabel[s] ?? s).join(", ");
}

function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}
