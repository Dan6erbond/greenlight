import { useDebouncedValue } from "@tanstack/react-pacer";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Archive, Check, Lock, TriangleAlert } from "lucide-react";
import { useDeferredValue, useMemo, useState } from "react";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  type Account,
  errorMessage,
  type PinnedRepo,
  type ProviderStatus,
  providersQuery,
  type Repo,
  repoKeyOf,
  repoSearchQuery,
} from "@/lib/api";

/**
 * The layout of a labelled field against the width of the surrounding
 * container (the sheet's form body, the add-repo dialog): label above the
 * control when narrow, a label column beside it once there is room.
 */
export const fieldRow = "grid grid-cols-1 gap-2 @lg:grid-cols-[8rem_minmax(0,1fr)] @lg:gap-x-4";
export const fieldLabel = "self-start @lg:pt-2.5";
export const fieldBody = "flex min-w-0 flex-col gap-2";

/** An account with the name of its provider, for the account picker. */
type PickableAccount = Account & { providerName: string };

function accountKey(a: { provider: string; host: string; login: string }): string {
  return `${a.provider}:${a.host}/${a.login}`.toLowerCase();
}

function accountsOf(providers: ProviderStatus[] | undefined): PickableAccount[] {
  return (providers ?? []).flatMap((p) =>
    p.enabled ? p.servers.flatMap((s) => s.accounts.map((a) => ({ ...a, providerName: p.name }))) : [],
  );
}

/** A search result as the repo it pins: read through the account that found it. */
export function pinnedRepoOf(repo: Repo): PinnedRepo {
  return {
    providerKind: repo.ref.provider,
    serverHost: repo.ref.host,
    accountLogin: repo.ref.account,
    repoFullPath: repo.ref.fullPath,
  };
}

/**
 * Finds repos through one account, for the dashboard sheet and the
 * sidebar's "Add repository" dialog. Without a query it lists the account's
 * own repos, most recently active first. The repos whose keys are in
 * `selected` carry a check and `selectedLabel` for screen readers; picking
 * a repo calls `onSelect`, and what that does is the caller's business.
 * `preferredAccount` is the account it starts with (for example the one
 * the first pinned repo is read through); otherwise the active account.
 * Escape in the search clears it first; a surrounding sheet or dialog
 * leaves that Escape alone while there is text (see the dashboard sheet).
 */
export function RepoPicker({
  selected,
  selectedLabel,
  onSelect,
  preferredAccount,
  heading,
  noAccountsHint,
}: {
  selected: Set<string>;
  selectedLabel: string;
  onSelect: (repo: Repo) => void;
  preferredAccount?: PinnedRepo;
  /** A visible heading above the picker; leave it out when a dialog title names it. */
  heading?: string;
  /** What to do when no account is logged in, after "No logged-in accounts found." */
  noAccountsHint: string;
}) {
  const providers = useQuery(providersQuery);
  const accounts = useMemo(() => accountsOf(providers.data), [providers.data]);
  const [chosen, setChosen] = useState<string | null>(null);
  const preferred = preferredAccount
    ? accountKey({ provider: preferredAccount.providerKind, host: preferredAccount.serverHost, login: preferredAccount.accountLogin })
    : null;
  const fallback = accounts.find((a) => accountKey(a) === preferred) ?? accounts.find((a) => a.active) ?? accounts[0];
  const account = accounts.find((a) => accountKey(a) === chosen) ?? fallback;

  const [search, setSearch] = useState("");
  const [query] = useDebouncedValue(search.trim(), { wait: 300 });
  const results = useQuery({
    ...repoSearchQuery(account ?? { provider: "", host: "", login: "", sources: [], active: false }, query),
    enabled: account !== undefined,
    placeholderData: keepPreviousData,
  });

  const byProvider = new Map<string, PickableAccount[]>();
  for (const a of accounts) byProvider.set(a.providerName, [...(byProvider.get(a.providerName) ?? []), a]);

  return (
    <section className="flex flex-col gap-2" aria-labelledby={heading ? "add-repos" : undefined} aria-label={heading ? undefined : "Find repos"}>
      {heading ? (
        <h3 id="add-repos" className="text-sm font-medium">
          {heading}
        </h3>
      ) : null}
      {providers.isPending ? (
        <Skeleton className="h-10" />
      ) : accounts.length === 0 ? (
        <p className="text-sm text-muted-foreground">No logged-in accounts found. {noAccountsHint}</p>
      ) : (
        <>
          <div className={fieldRow}>
            <Label htmlFor="repo-account" className={`${fieldLabel} text-muted-foreground`}>
              Account
            </Label>
            <Select
              value={account ? accountKey(account) : undefined}
              onValueChange={(key) => {
                setChosen(key);
                // A new account starts a new search.
                setSearch("");
              }}
            >
              <SelectTrigger id="repo-account" className="h-10 w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {[...byProvider].map(([name, list]) => (
                  <SelectGroup key={name}>
                    <SelectLabel>{name}</SelectLabel>
                    {list.map((a) => (
                      <SelectItem key={accountKey(a)} value={accountKey(a)}>
                        {a.login} on {a.host}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                ))}
              </SelectContent>
            </Select>
          </div>
          <Command shouldFilter={false} className="rounded-lg border">
            <CommandInput
              value={search}
              onValueChange={setSearch}
              onKeyDown={(e) => {
                // The surrounding sheet or dialog leaves this Escape alone while there is text.
                if (e.key === "Escape" && search !== "") setSearch("");
              }}
              placeholder="Search repos by name or owner/name"
              aria-label="Search repos"
            />
            <CommandList className="max-h-72">
              {results.isPending ? (
                <div className="flex flex-col gap-2 p-2">
                  <Skeleton className="h-10" />
                  <Skeleton className="h-10" />
                  <Skeleton className="h-10" />
                </div>
              ) : results.isError ? (
                <p role="alert" className="flex items-start gap-2 p-3 text-sm text-danger">
                  <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
                  {errorMessage(results.error)}
                </p>
              ) : (
                <RepoResults
                  repos={results.data}
                  searched={query !== ""}
                  selected={selected}
                  selectedLabel={selectedLabel}
                  onSelect={onSelect}
                />
              )}
            </CommandList>
          </Command>
        </>
      )}
    </section>
  );
}

/**
 * The found repos as list items. cmdk scrolls its first item into view when
 * the list mounts with items already in it, which would scroll the
 * surrounding sheet down to the picker as it opens with cached results. The
 * items are therefore deferred to the render after the mount.
 */
function RepoResults({
  repos,
  searched,
  selected,
  selectedLabel,
  onSelect,
}: {
  repos: Repo[];
  searched: boolean;
  selected: Set<string>;
  selectedLabel: string;
  onSelect: (repo: Repo) => void;
}) {
  const shown = useDeferredValue<Repo[] | null>(repos, null);
  if (shown === null) return null;
  return (
    <>
      <CommandEmpty>{searched ? "No repos match." : "This account has no repos."}</CommandEmpty>
      <CommandGroup heading={searched ? "Results" : "Recently active"}>
        {shown.map((repo) => {
          const key = repoKeyOf(pinnedRepoOf(repo));
          const isSelected = selected.has(key);
          return (
            <CommandItem key={key} value={key} onSelect={() => onSelect(repo)} className="min-h-10">
              <Check className={isSelected ? "text-brand" : "invisible"} aria-hidden />
              <div className="flex min-w-0 flex-1 flex-col">
                <span className="truncate">
                  {repo.ref.fullPath}
                  {isSelected ? <span className="sr-only"> ({selectedLabel})</span> : null}
                </span>
                {repo.description ? (
                  <span className="truncate text-xs text-muted-foreground">{repo.description}</span>
                ) : null}
              </div>
              {repo.private ? <Lock className="text-muted-foreground" aria-label="Private" /> : null}
              {repo.archived ? <Archive className="text-muted-foreground" aria-label="Archived" /> : null}
            </CommandItem>
          );
        })}
      </CommandGroup>
    </>
  );
}

/**
 * Whether an Escape keydown came from a repo search that still has text, so
 * the surrounding sheet or dialog should not close on it (the search clears
 * itself first).
 */
export function escapeClearsSearch(e: KeyboardEvent): boolean {
  const t = e.target;
  return t instanceof HTMLInputElement && t.hasAttribute("cmdk-input") && t.value !== "";
}
