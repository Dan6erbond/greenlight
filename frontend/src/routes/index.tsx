import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { CircleSlash, RefreshCw, TriangleAlert } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { type Account, type AccountProblem, accountsQuery, domain, errorMessage } from "@/lib/api";

export const Route = createFileRoute("/")({
  component: DashboardsStart,
});

const providerLabel: Record<domain.ProviderKind, string> = {
  [domain.ProviderKind.ProviderGitHub]: "GitHub",
  [domain.ProviderKind.ProviderGitLab]: "GitLab",
  // The Go zero value; the backend never sends it.
  [domain.ProviderKind.$zero]: "Unknown provider",
};

const problemLabel: Record<domain.AccountProblemKind, string> = {
  [domain.AccountProblemKind.ProblemCLINotInstalled]: "CLI not installed",
  [domain.AccountProblemKind.ProblemNotLoggedIn]: "Not logged in or token invalid",
  [domain.AccountProblemKind.ProblemCLIFailed]: "CLI failed",
  // The Go zero value; the backend never sends it.
  [domain.AccountProblemKind.$zero]: "Unknown problem",
};

/**
 * The dashboards start screen. Until dashboards exist it lists the accounts
 * Greenlight found in the gh and glab CLIs.
 */
function DashboardsStart() {
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 sm:gap-6">
      <div>
        <h1 className="text-xl font-semibold tracking-tight sm:text-2xl">Dashboards</h1>
        <p className="text-sm text-muted-foreground">
          Dashboards come in a later step. For now, these are the accounts Greenlight can use.
        </p>
      </div>
      <AccountsCard />
    </div>
  );
}

/**
 * The accounts card adapts to its own width through container queries, not
 * to the window, so it also fits a narrow column later.
 */
function AccountsCard() {
  const accounts = useQuery(accountsQuery);

  return (
    <div className="@container">
      <Card>
        <CardHeader className="flex flex-col gap-3 @sm:flex-row @sm:items-start @sm:justify-between @sm:gap-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <CardTitle>Accounts</CardTitle>
            <CardDescription>Found through the logged-in gh and glab command line tools.</CardDescription>
          </div>
          <Button
            variant="outline"
            className="h-10 w-full shrink-0 @sm:w-auto"
            onClick={() => accounts.refetch()}
            disabled={accounts.isFetching}
          >
            <RefreshCw className={accounts.isFetching ? "animate-spin" : undefined} aria-hidden />
            Refresh
          </Button>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          {accounts.isPending ? (
            <div className="flex flex-col gap-3" aria-label="Loading accounts">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-2/3" />
            </div>
          ) : accounts.isError ? (
            <div role="alert" className="flex items-start gap-2 text-sm text-destructive">
              <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
              <span>Could not list the accounts: {errorMessage(accounts.error)}</span>
            </div>
          ) : (
            <>
              {accounts.data.accounts.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  No accounts found. Log in with <code>gh auth login</code> or <code>glab auth login</code> and
                  refresh.
                </p>
              ) : (
                <ul className="divide-y">
                  {accounts.data.accounts.map((acc) => (
                    <AccountRow key={`${acc.provider}:${acc.host}/${acc.login}`} account={acc} />
                  ))}
                </ul>
              )}
              {accounts.data.problems.length > 0 ? <ProblemList problems={accounts.data.problems} /> : null}
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function AccountRow({ account }: { account: Account }) {
  return (
    <li className="flex flex-col gap-1.5 py-2.5 @sm:flex-row @sm:items-center @sm:justify-between @sm:gap-4">
      <div className="flex min-w-0 flex-col">
        <span className="truncate font-medium">{account.login}</span>
        <span className="truncate text-xs text-muted-foreground">{account.host}</span>
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        <Badge variant="secondary">{providerLabel[account.provider]}</Badge>
        {account.active ? <Badge>Active</Badge> : null}
      </div>
    </li>
  );
}

/** The reasons discovery found fewer accounts than it might have. */
function ProblemList({ problems }: { problems: AccountProblem[] }) {
  return (
    <section aria-labelledby="account-problems" className="flex flex-col gap-2">
      <h3 id="account-problems" className="text-sm font-medium">
        Problems
      </h3>
      <ul className="flex flex-col gap-2">
        {problems.map((p) => (
          <li
            key={`${p.provider}:${p.host}:${p.kind}:${p.message}`}
            className="flex items-start gap-2 rounded-lg bg-muted/50 p-3 text-sm"
          >
            {p.kind === domain.AccountProblemKind.ProblemCLINotInstalled ? (
              <CircleSlash className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
            ) : (
              <TriangleAlert className="mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden />
            )}
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-medium">{problemLabel[p.kind]}</span>
                <Badge variant="secondary">{providerLabel[p.provider]}</Badge>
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
