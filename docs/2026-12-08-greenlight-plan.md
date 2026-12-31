# Greenlight: plan

**Goal**: Greenlight is a desktop app (Wails, Go and React) that turns open GitHub pull requests and GitLab merge requests into motivating dashboards. A dashboard pins repos and works in one of two modes. "Reviewing" shows others' pull requests with progress for files viewed and lines reviewed. "My PRs" shows your own pull requests with their merge readiness. Both show progress at three levels: dashboard total, stack and single pull request.

**State**: on `main` and pushed: everything through file categories, plus the batches of 2026-12-30: the single function for files that count as viewed, the corrected progress circle, marking files as viewed on GitHub, the "Newest" sort, the scroll and "Drafts" fixes, the app menu with Quit, start at login and the new taskbar badge. Tests, the TypeScript check and `wails3 build` pass, and a copy of your real database migrated without losses. The three forms share their fields through TanStack Form. The split view was reviewed and merged on 2026-12-31. The detail popovers and sheets followed the same day. The separate windows ("Open in new window") were merged after that.

**Next**: the check against GitHub, once you have decided how it is done.

**Needs you**: decide whether "Needs my review" leaves out your own pull requests, and whether an agent may check one GitHub repo read-only. Try these in the new build, because they only work in the real app: "Open in split view" and "Open in new window" from the right-click menus; extra windows after a restart, on a second display, and while clicking the tray icon as they reopen; the approvals, checks, discussions and files details on a GitHub pull request, the badge on the taskbar, start at login, "Quit Greenlight" with close-to-tray on, and "Mark N files viewed" on one of your own GitHub pull requests.

Status legend: 🔴 needs you, 🟠 blocked on someone else, 🟡 open or in progress, ✅ done, ➖ moot.

## Important points

### GitLab has no API for "Viewed" files
GitLab stores the per-file "Viewed" checkbox only in the browser's local storage. Greenlight therefore infers it: a file counts as viewed when it is unchanged between the merge request version you last reviewed and the latest version. This is close to GitHub's behaviour, which also resets "Viewed" when a file changes, but it will not reflect boxes you tick in GitLab's web UI without leaving a review.

**Known limit after a rebase**: if the author rebases and also moves an added line elsewhere in the same file, without changing the order of the added lines, the file still counts as viewed. Being stricter would mark many files as not viewed after ordinary rebases.

### Stacks use GitHub's native API first
GitHub's GraphQL schema has `PullRequest.stack`, which returns a `PullRequestStack` with its number, base branch, size and ordered entries (generally available since October 6, 2026). Greenlight uses that first. Stacks GitHub does not know about (Graphite, hand-made branch chains, and all of GitLab) are inferred: a pull request whose base branch is another open pull request's head branch belongs to the same stack. A pull request in a native stack is never inferred a second time.

### Ignore defaults are seeded into the config file
On first run, Greenlight writes its shipped default ignore globs into its settings, where you can see and edit them in the app. The trade-off is that defaults added in a later version do not reach an existing config on their own. The app settings will offer a "restore shipped defaults" action that merges in any missing ones.

### Rate limits shape the data layer
GitHub's GraphQL budget is 5,000 points per hour, and its secondary limits punish bursts of concurrent requests. Greenlight therefore renders from a local cache, detects changes cheaply before fetching details, fetches details in bulk, and refreshes in the background only while its window is visible. The details are in "API usage and caching".

### The domain model is forge-neutral
GitHub and GitLab are the first providers, not the model. Gitea, Forgejo and others must fit without changing the core service or the frontend. The domain therefore speaks in Greenlight's own concepts (provider, server, account, repo, review item, stack, approval requirement, thread, check status), a provider kind is an open identifier rather than a closed list of two, and each provider declares its capabilities (for example whether it knows per-file "Viewed" states, native stacks or a required approval count), so the core service and the frontend adapt to what a forge can tell them instead of checking which forge it is.

### Decisions made while building the core service
- **Pull requests in a stack that don't match the filter are dimmed, not hidden.** Confirmed. Hiding the middle of a stack would make the chain look broken. Dimmed pull requests count toward no totals, header numbers or sort keys.
- **The approvals check follows the forge, with a per-repo override.** Confirmed, replacing the earlier "at least one approval" rule, which would have kept pull requests in repos without required reviews (such as your AI projects) from ever being ready. Providers report an approval requirement: none required, required with a known count, or required with only a met or not-met verdict (GitHub's `reviewDecision`, which is visible without admin rights). The repo settings add "Required approvals": automatic (follow the forge) or a fixed number, zero included. A reviewer who requested changes still fails the check.
- **Ready-to-merge pull requests sort right after the ones that need your action**, before those waiting on others.
- **New "My PRs" dashboards show drafts by default**, because your own drafts are your work in progress. "Reviewing" dashboards hide them by default.

## Agreed design

<details open>
<summary>Stack, configuration and authentication</summary>

- **Technology**: Wails v3, React with TypeScript and Vite, Tailwind, shadcn/ui, DiceUI for the dashboard components (progress circle and similar) and Lucide icons. The TanStack libraries each have one job:
  - **Router**: the views, with the dashboard's filter and sort as typed search parameters, so every view state is linkable and survives a reload.
  - **Query**: all data from the Go backend, including refetch on focus and the background interval.
  - **Form**: the dashboard sheet (name, mode, the repo list as an array field, filter, excluded authors), repo settings and app settings, validated with Zod.
  - **Store**: the little client state that is neither server data nor URL state: the sync and rate-limit status pushed from Go through Wails events, and which stacks are expanded.
  - **Pacer**: debouncing the repo search input.
- **Responsive from the ground up**: every view works from a phone width up to a wide desktop window, so a mobile version stays possible later. Page layouts use Tailwind's viewport breakpoints. Self-contained components (pull request rows, stack cards, dashboard cards, the header totals) use container queries (`@container` with `@sm:`, `@md:` and similar variants), so they adapt to the space they get, not to the window. Touch targets are at least 40 pixels, and nothing depends on hover alone: the merge-readiness tooltip also opens on tap.
- **Portability seams for a later mobile version and CLI-free accounts**: Wails has no storage or SQLite bindings on any platform; storage is plain Go. The Go code therefore depends on three small interfaces, with the desktop implementations behind them:
  - **App data folder**: Wails' `application.Path(application.PathDataHome)`, which is `%LOCALAPPDATA%` on Windows, `~/Library/Application Support` on macOS, the XDG data folder on Linux and the app sandbox on mobile. The database lives in a `greenlight` folder there. An environment variable (`GREENLIGHT_DATA_DIR`) overrides it for development and tests.
  - **Providers, servers and accounts**: GitHub and GitLab are built-in providers, each enabled by default and switchable off in the settings. A provider discovers the servers it can reach (github.com, a GitHub Enterprise host, gitlab.com, an internal GitLab), and each server has its accounts. A server comes from a source: the built-in sources read the `gh` and `glab` configuration and return every server found there with a working login; a later manual source lets you add a server with a personal access token or an OAuth device-flow token kept in the OS keychain. The API code only ever sees a server's base URL and a token, so it is "pure HTTP" whatever the source.
- **Globs and attributes come from libraries, not hand-written code**: ignore globs are matched with go-git's gitignore matcher (`plumbing/format/gitignore`), which implements `.gitignore` semantics including anchoring and `!` negation, and the repo's `.gitattributes` is parsed with go-git's `plumbing/format/gitattributes` to find `linguist-generated` paths.
- **Desktop shell**: a frameless window with a shadcn Sidebar reaching to the top edge. The sidebar lists the dashboards (mode icon, plus remaining lines for "Reviewing" or the number needing you for "My PRs"), a "New dashboard" entry, and Settings and accounts in the footer. It collapses to icons with Ctrl+B and becomes a sheet at narrow widths. On Windows the app draws its own minimise, maximise and close buttons; on macOS the native traffic lights sit inset in the sidebar. The top strip is a Wails draggable region.
- **No placeholders or filler in the UI**: no lorem ipsum, "coming soon" stubs, example values in inputs or decorative text. Where a field has a real caveat, a short description under it explains it. For example, the ignore-glob inputs say that patterns follow `.gitignore` rules, that `**` only works as a whole path segment, that character classes negate with `^` rather than `!`, and that braces are not supported.
- **Unreachable repos can be fixed in place**: a pinned repo stores provider kind, host, account login and path, not the source, so it survives switching between the CLI and a token login. When a pinned repo cannot be reached, the dashboard shows it as its own row with the reason (the server is not found or has no logged-in account, the repo does not exist or you lost access) and a "Fix" action that opens a small dialog to pick another server, account or path, keeping the repo's place and settings. A self-hosted forge that moves to a new host is handled once for everything: the settings offer "Change host" for a server, which moves every pinned repo and repo setting of that server in one step.
- **Libraries before hand-written code**: when a well-known library covers about 90% of a need and the rest is not mandatory, use it and accept its behaviour, in Go and in the frontend alike (go-git's gitignore matcher for globs, usehooks-ts for React hooks). A hand-written utility needs a reason why no library fits.
- **Theme lives in CSS only**: shadcn's theming with CSS variables and its dark mode (the `dark` class, set from the OS preference). Components use only semantic tokens (`bg-background`, `text-muted-foreground`, `border-border` and so on). Greenlight's own meanings get their own tokens in the theme, defined for light and dark: status colours (success, warning, danger, info), the progress ring, the readiness checks, CI states and the Mica-aware surfaces. No raw palette classes (`bg-green-500`) or hex values in components.
- **Theme switcher**: the profile menu in the sidebar footer has a toggle group with System (the default), Light and Dark, shown as icons with accessible labels so it fits the dropdown's width without overflowing. The choice is stored in the app settings in the database and also sets the window's own theme, so the title-bar area and the Mica backdrop match.
- **Right-click menus are native**: decided. Pull requests, stacks and dashboards get the operating system's own context menus through Wails, because they match the system's look and can extend past the window edge. shadcn's `ContextMenu` is kept in reserve for long-press on a later mobile version.
- **Native feel**: the app should feel like a desktop app, not a web page in a window:
  - **System look**: the platform's own font (Segoe UI Variable on Windows, SF Pro on macOS, the system UI font on Linux), light and dark following the OS, a Mica backdrop on Windows 11 and a translucent sidebar (vibrancy) on macOS, both supported by Wails v3.
  - **Desktop behaviour**: an arrow cursor on buttons and rows instead of the web's pointing hand; app chrome (sidebar, headers, buttons, badges) is not text-selectable, while titles, branch names and comments are; the browser's own context menu, reload, print, find and zoom shortcuts are disabled; native right-click menus on pull requests and stacks (open in browser, open "changes since last review", copy link, copy branch name) through Wails' context menus.
  - **Keyboard first**: Ctrl+K command palette, Ctrl+B sidebar, Ctrl+R refresh, Ctrl+, settings, Ctrl+1 to Ctrl+9 switch dashboards, arrow keys or J and K to move through the list, Enter to expand a stack, O to open in the browser; visible focus rings; a native application menu on macOS (App, Edit, View, Window) carrying the same shortcuts.
  - **Lives on the desktop**: a single instance (starting it again focuses the open window); the window size, position and sidebar state are remembered; a system tray icon with the remaining lines and a taskbar or dock badge with the number of pull requests that need you; optional native notifications when your review is requested or someone requests changes on your pull request (off by default, switched on in the settings).
  - **Calm and fast**: dashboards render from the cache at once, skeletons appear only on the very first load, refreshes update in place without layout jumps, animations are short and respect "reduce motion", and a first-run screen guides you to create your first dashboard.
- **Command palette**: a shadcn Command dialog on Ctrl+K (Cmd+K on macOS) to search and open dashboards, and to reach settings, accounts and providers as those screens arrive.
- **Backend access goes through one module**: components never call the Wails bindings directly, only the query and mutation functions in `frontend/src/lib/api.ts`. A later mobile or web shell can then swap the bindings for HTTP calls in one place.
- **Storage**: one SQLite database (`greenlight.db` in the app data folder, pure-Go `modernc.org/sqlite` driver, the same one Wails' own SQLite service uses) holds everything: providers and their servers, dashboards, repo settings, app settings, and the cache. The cache tables can be cleared on their own. Schema changes are goose migrations embedded in the binary, and queries are written in SQL and turned into typed Go code by sqlc. Settings can be exported to and imported from a YAML file for backups and moving to another machine. This replaces the earlier Viper and `config.yaml` design.
- **Only Go touches the database**: the frontend calls typed service methods, never SQL. Wails' SQLite service would hand raw SQL to the frontend, which would put the rules (validation, defaults, the view-model calculations) in two places, break the frontend on every schema change, let any script in the page (for example through a pull request title rendered by mistake as HTML) run arbitrary queries, and leave a later mobile or web shell exposing SQL. When the frontend needs new data, a service method is added; sqlc keeps that cheap.
- **Accounts**: Greenlight reuses the logged-in CLIs. GitHub accounts and tokens come from `gh` (`gh auth token --user <login> --hostname <host>`), GitLab ones from `glab`'s config and keyring. Every account the CLIs know is usable, so work and personal accounts can be mixed. The Go code calls the APIs directly with those tokens rather than running a CLI per request.

</details>

<details open>
<summary>Go provider interface</summary>

A provider resolves everything from accounts to pull requests and stacks, and fetches through the cache and sync layer. The core service, not the provider, applies modes, filters, ignore globs, sorting and progress totals, so both providers stay thin and behave the same.

```go
type Provider interface {
    Kind() ProviderKind // github or gitlab
    Accounts(ctx context.Context) ([]Account, error)
    SearchRepos(ctx context.Context, acc Account, query string) ([]Repo, error)
    ReviewItems(ctx context.Context, acc Account, repos []RepoRef) ([]ReviewItem, error) // bulk across repos
    GeneratedPaths(ctx context.Context, acc Account, repo RepoRef) ([]string, error)      // linguist-generated globs from .gitattributes
}

// A ReviewItem is either a single pull request or a stack of them.
type ReviewItem struct {
    Stack *Stack        // nil for a single pull request
    PRs   []PullRequest // one entry for a single pull request, in stack order for a stack
}

type PullRequest struct {
    Number, Title, URL, Author string
    Draft                      bool
    CreatedAt, UpdatedAt       time.Time
    HeadSHA                    string
    ReviewRequested, Assigned  bool // relative to the account
    AuthoredByMe               bool
    Files                      []ChangedFile // path, additions, deletions, viewed
    LastReview                 *LastReview   // your last review: time, reviewed commit, "changes since" URL, lines changed since
    Reviewers                  []Reviewer    // name, state (pending, approved, changes requested, commented), last activity
    Threads                    []Thread      // resolved, started by you, last comment author and time
    CI                         CIStatus      // passing, failing, pending, none, with a link to the failing job
    Approvals, ApprovalsNeeded int
    Mergeable                  MergeState    // clean, conflicts, unknown
    BehindBy                   int           // commits behind the base branch
}
```

The exact fields are settled in the foundation batch; this sketch fixes the shape. Both providers can fill every field: on GitHub through `reviewRequests`, `latestOpinionatedReviews`, `reviewThreads` (with `isResolved`), `statusCheckRollup`, `mergeable` and `Ref.compare` (`behindBy`), all verified in the live schema; on GitLab through reviewer states (including "requested changes"), resolvable discussions, approvals, pipelines and the merge status.

</details>

<details open>
<summary>Dashboards and modes</summary>

- **Dashboards (start screen)**: one card per dashboard showing its mode and its headline. A "Reviewing" dashboard shows its remaining lines, files and time estimate. A "My PRs" dashboard shows how many pull requests need you and how many wait on reviewers.
- **Creating and editing a dashboard**: one sheet for both, with the name, the mode, pinned repos (choose provider and account, then search repos), the default filter and excluded authors (bots such as Dependabot and Renovate). The mode can be changed later.
- **Links**: every pull request, stack, repo, review, thread, failing CI job and "changes since" opens in the browser. On GitHub, "changes since last review" is `/pull/N/changes/<reviewed-sha>..<head-sha>`. On GitLab, it compares the version you last reviewed with the latest version (`/-/merge_requests/N/diffs?diff_id=<latest>&start_sha=<reviewed>`).
- **Refresh**: a manual refresh button plus background refresh as described in "API usage and caching".
- **Left out on purpose**: daily progress and review streaks.

</details>

<details open>
<summary>"Reviewing" mode</summary>

- **Header**: the dashboard total: remaining lines, remaining files and the time estimate.
- **Stack cards**: combined progress, then each pull request of the stack with its own progress.
- **Each pull request**: a DiceUI progress circle for lines reviewed, a smaller "12 of 30 files" bar, its totals (files changed, plus and minus lines), how long it has been waiting (since your review was last requested, or since it was opened when no request exists), CI status, approvals, "Last review at", a "Changes since last review" link, and when you reviewed before, a re-review badge ("+85 lines since your review").
- **Your threads**: the open threads you started, and among them the ones where the author answered but did not resolve. Those are flagged as an action item for you, because the author is waiting for your reply.
- **Filters**: "Needs my review" (review requested or assigned), "Not mine" (not authored by you) and "All open". Each dashboard stores its default, because your AI projects open pull requests under your own account. Drafts are hidden by default, with a toggle.
- **Sorting**: the default is "Quick wins": author replies and re-reviews first, then least left to review. "Waiting longest" is the alternative.
- **Time estimate**: remaining lines divided by the reading pace from the app settings (default 300 lines per hour).

</details>

<details open>
<summary>"My PRs" mode</summary>

- **Header**: "3 PRs need you, 5 are waiting on reviewers".
- **Progress circle**: merge readiness, built from four checks: approvals against the required number, review threads resolved against the total, CI passing, and no merge conflicts. Hovering it shows a tooltip with the four checks as a task list with Lucide check and open-circle icons and the numbers behind each.
- **Each pull request**: reviewers and their states (approved, changes requested, pending), open and resolved threads, CI status with a link to the failing job, conflicts and commits behind the base branch.
- **Waiting since last reviewer activity**: shown prominently on each pull request, so you can tell when to nudge someone.
- **Stacks**: combined readiness, each pull request with its own, and a note when a pull request is blocked only because the one below it is not merged yet.
- **Sorting**: the default is "Needs my action": changes requested, failing CI, conflicts and threads waiting for your answer first, then pull requests waiting on others, longest wait first.

</details>

<details open>
<summary>Ignored files</summary>

A file is left out of the counts when it matches one of three sources:

- **Shipped defaults**: lockfiles, `*.min.js`, `*.snap`, `*.gen.go`, `__generated__/` and similar, seeded into the config on first run and editable in the app settings.
- **Repo settings**: custom globs per repo, stored under that repo in the config, so they apply on every dashboard that pins the repo.
- **The repo's `.gitattributes`**: paths marked `linguist-generated`.

Each pull request notes how many files were excluded, so the totals never silently disagree with the web UI. Changing globs recomputes from the cache without refetching.

</details>

## API usage and caching

### Render from a local cache first
The cache tables in the database store the normalized pull request data per provider, host, repo and number, together with each pull request's `updatedAt`, head commit and the ETags of list requests. On start, the app shows the cached dashboards at once and refreshes behind them, marking each dashboard with its last sync time.

### Detect changes cheaply, then fetch details in bulk
- **GitHub change detection**: list the open pull requests per repo through REST with `If-None-Match`. An unchanged list answers `304 Not Modified`, which does not count against the rate limit.
- **GitHub details**: one GraphQL query per refresh fetches all changed pull requests across all pinned repos, using aliases and `nodes(ids:)` to batch them, and asks for `rateLimit { cost remaining resetAt }` so the app tracks its budget. Unchanged pull requests are not refetched.
- **Your "Viewed" ticks do not change `updatedAt`**, so files viewed would go stale. A lighter query that fetches only `files { path viewerViewedState }` for the "Reviewing" dashboard's pull requests runs on manual refresh and when the window regains focus, batched the same way.
- **`.gitattributes`** is refetched only when the default branch's head commit changes.
- **GitLab**: the merge request list per project, compared by `updated_at`, then GraphQL for the changed merge requests' details, with REST only where GraphQL lacks data (diff versions for the viewed inference).

### ETags survive restarts through the SQLite cache
An `http_cache` table stores, per account and request URL, the last `ETag` and the response it belonged to. Every list request sends that `ETag` as `If-None-Match`. A `304` reuses the stored response; a `200` replaces it. The account is part of the key because GitHub's `ETag`s vary with the token. Because the table lives in the cache database, the first refresh after a restart is as cheap as any other.

### Refresh through TanStack Query
- Each dashboard has two queries: the full data, and the light viewed-state query for "Reviewing" dashboards. Each calls a Go binding, and Go decides how little it needs to fetch.
- `staleTime` of one minute plus `refetchOnWindowFocus` gives "refresh on focus only if older than a minute".
- `refetchInterval` (5 minutes by default, configurable, at least 2 minutes) with `refetchIntervalInBackground: false` gives "only while visible", with a small random offset per dashboard so pinned repos don't refresh in lockstep.
- TanStack Query detects focus through the page's `visibilitychange` event, which in a desktop window only fires on minimize and restore, not when you switch to another app and back. The app therefore registers its own focus listener with Query's `focusManager`, fed by the window's `focus` and `blur` events.

### Refresh politely
- Requests per host run one or two at a time, never in parallel bursts.
- The app honours `Retry-After` and the rate limit headers, backs off when the remaining budget is low, and shows the budget and any backoff in the status bar.

## How the build is coordinated

I (the main session) coordinate and do not write feature code myself. Each batch goes to a builder subagent with a brief that contains only what it needs: this plan's relevant sections, the interfaces it must use and the files it owns. When a batch is done, a separate reviewer subagent reads the diff without the builder's reasoning, a fixer subagent addresses the confirmed findings, and I check the result (it builds, it runs) before committing it and starting the next batch. Batches that do not touch the same files run in parallel. To spare the machine, agents check their work in one long-running `wails3 dev` session with hot reload instead of repeated full builds, and run `wails3 build` once at the end of a batch.

## Tasks

### ✅ ~~Foundation: scaffold, domain types, configuration and account discovery~~
**Status**: done
**Reason**: committed after review and fixes.

<details>
<summary>Scope</summary>

 the Wails project with React, TypeScript, Tailwind, shadcn/ui, DiceUI, Lucide, TanStack Router and Query, and an empty app shell with the routes; the Go domain types and the provider interface; the Viper configuration with dashboards (including the mode), repo settings, app settings and the seeded ignore defaults; discovery of `gh` and `glab` accounts and tokens.
**Done when**: `wails3 build` succeeds, the app opens and lists the accounts it found, and the configuration file is created with the defaults and read back. The Viper configuration was later replaced by the SQLite storage.

</details>

### ✅ ~~Move to Wails v3~~
**Status**: done
**Reason**: committed after review and fixes.

<details>
<summary>Notes</summary>

 decided on 2026-12-08. Wails v3 is stable since 3.1.0; only v3 offers iOS and Android. The move touches `main.go`, `app.go`, `wails.json` and the generated bindings behind `frontend/src/lib/api.ts`.

</details>

### ✅ ~~SQLite storage for settings~~
**Status**: done
**Reason**: merged after review and fixes.

<details>
<summary>Scope</summary>

**Scope**: the database in the app data folder with goose migrations and sqlc queries; tables for providers and servers, dashboards, repo settings (ignore globs, "Required approvals") and app settings, with the seeded ignore defaults; YAML export and import; the config service rewritten on top of it; Viper and `config.yaml` removed. The cache tables come with the cache and sync layer.

</details>

### ✅ ~~Provider and server model, forge-neutral domain, approvals and glob libraries~~
**Status**: done
**Reason**: merged after review and fixes.

<details>
<summary>Scope</summary>

**Scope**: the provider, server and account model from "Portability seams" with the built-in `gh` and `glab` sources; the forge-neutral domain with provider capabilities from "The domain model is forge-neutral"; the approval requirement with the per-repo override in the core service; go-git's gitignore matcher instead of the hand-written anchoring; go-git's gitattributes parser for `linguist-generated`.

</details>

### ✅ ~~Use the stored provider switches in discovery~~
**Status**: done
**Reason**: built with the cache and sync layer; the switches apply at startup and after each change.

<details>
<summary>Scope</summary>

**Scope**: the discovery registry takes its enabled flags from the settings database at startup and whenever a provider is switched on or off; the frontend already refreshes discovery after a switch.

</details>

### 🟡 Accounts without the CLIs
**Status**: open
**Scope**: later: a credential source that stores personal access tokens or OAuth device-flow tokens in the OS keychain, and an "add account" flow in the settings.

### ✅ ~~Cache and sync layer~~
**Status**: done
**Reason**: committed after review; the reviewer found nothing blocking, and its fixes are the tasks that follow.

<details>
<summary>Scope</summary>

**Scope**: the SQLite cache, the per-host request scheduler with limited concurrency, ETag and `updatedAt` change detection, rate-limit tracking and backoff, and the visibility-aware background refresh. Lives in `internal/fetch/` and `internal/store/cache.go`.

</details>

### ✅ ~~Fixes from the cache review~~
**Status**: done
**Reason**: merged into `main` with a test for each fix.

<details>
<summary>What was fixed</summary>

- **Rate-limit holds per resource**: a low budget holds back only that resource (graphql, search or core); 429, secondary limits and GitLab's per-account budget still hold the whole account.
- **Credentials on redirects**: the shared client drops `Authorization`, `Private-Token`, `Job-Token` and similar headers when a redirect changes host; clients authenticate with `Authorization: Bearer`.
- **Scheduler slots**: bodies up to 4 MB are read in the transport, so the slot is free when the request returns; larger bodies still stream.
- **Fresh cache hits**: a test pins the `max-age=60` behaviour, and the `Deps` docs say a manual refresh uses `fetch.Revalidate`.
- **Clean-ups**: cache markers and `Set-Cookie` are no longer stored; rate-limit events only fire when a hold starts or ends; `Store.ClearAccountCache` is ready for a remove-account flow; fetch logs through the app's logger.

</details>

### ✅ ~~Native desktop shell~~
**Status**: done
**Reason**: built, reviewed and fixed on `main`. Your manual check on 2026-12-10 confirmed the tray menu, close-to-tray, the dashboard right-click menu, reopening a maximised window from the tray, and the theme toggle group in the profile menu. Nobody has checked yet whether a second launch brings the window to the front; you will file it as a bug if it misbehaves.

<details>
<summary>Scope and deviations</summary>

**Scope**: frameless Mica window with a drawn title bar (snap layouts work), single instance, tray with close-to-tray, taskbar badge API, native dashboard context menu, shadcn Sidebar with dashboards only, profile menu with accounts, theme toggle and Settings, translucent menus, Ctrl+K palette, shortcuts, settings page with Appearance, Accounts and Data, tokens-only theming.

**Deviations**: the window is always created with an explicit light or dark theme (System resolves to the current Windows setting) and Greenlight follows Windows theme changes itself, because Wails' own listener would fight the stored choice; the runtime theme switch uses Wails' `pkg/w32.SetTheme` on Windows; "New dashboard" is a small name-and-mode dialog until the full sheet; the dashboard page is interim; the sidebar open state lives in shadcn's cookie and window size is not remembered; minimum width is 480 pixels; no macOS menu bar. The profile menu keeps the toggle group look, built from menu radio items so the keyboard reaches it. Agents that need to drive the running app add `--remote-debugging-port=<port>` to Wails' `AdditionalBrowserArgs` in a temporary, uncommitted line, because the environment variable does not reach the app under `wails3 dev` on this machine; Greenlight has no debug-port code of its own.

</details>

### ✅ ~~Core service: modes, filters, ignore globs, totals, sorting and time estimate~~
**Status**: done
**Reason**: committed after review and fixes.

<details>
<summary>Scope</summary>

 the service the frontend calls through Wails bindings. It applies the dashboard mode, filters, excluded authors and ignore globs; computes lines-reviewed progress and merge readiness at pull request, stack and dashboard level; flags author replies and re-reviews; sorts and estimates the time left. It is tested with fake providers.

</details>

### ✅ ~~GitHub provider~~
**Status**: done
**Reason**: built, reviewed and fixed on `main`; a read-only live test against your public repos passed.

<details>
<summary>What it does and what it costs</summary>

**Library**: `hasura/go-graphql-client` with hand-written queries, because commits behind for many pull requests in one query needs aliases built at run time, which `githubv4` and `genqlient` can't do.

**Flow**: list open pull requests over REST (free 304 when unchanged), compare with the snapshot cache, refresh CI, mergeability, commits behind and stacks for unchanged pull requests in one aliased GraphQL query of 50, fetch details for changed ones in batches of 20, save, prune, mark synced.

**Cost**: about 1 GraphQL point per changed pull request on a first sync; about 1 point for a refresh with nothing changed.

**Decisions from review and live checks**: native stacks come from `stackEntry` (confirmed live); the default branch is never a stack parent; "lines changed since your review" counts only the pull request's own files and shows as unknown when the comparison fails; GitHub's REST compare only accepts three dots, so after a rebase the count can differ from the two-dot link; Enterprise Server gets one schema probe per server and a `/files/a..b` link; a batch is split only on temporary failures; a rejected token fails the rest of the sync; your own pull requests skip the last-review lookup.

**Not verified**: whether a reply-only review in a thread carries a commit that skews "your last review"; it needs a repo where you replied in a thread.

</details>

### ✅ ~~GitLab provider~~
**Status**: done
**Reason**: built, reviewed and fixed on `main`; a read-only live test against an internal project on an internal GitLab (GitLab 19.2.11-ee) passed.

<details>
<summary>What it does and what it costs</summary>

**Library**: the official `gitlab.com/gitlab-org/api/client-go`, with its own retries and limiter off so the shared fetch client stays in charge; hand-written GraphQL queries within GitLab's complexity limit of 250.

**Flow**: one GraphQL listing for about four projects (GitLab counts 304s, so no per-project REST lists), patch pipelines, conflicts, divergence and resolved-thread counts for unchanged merge requests, fetch details for changed ones within a complexity budget, infer viewed files from your last reviewed version.

**Cost**: 15 requests for a first sync of 22 merge requests in an internal project; 1 request for a refresh with nothing changed.

**Decisions**: "your last review" counts only review actions (approve, unapprove, request changes, "left review comments") and the diff comments that start a thread; plain replies and general comments don't count. A diff comment maps to its version by its commit. Line counts and viewed files only consider the merge request's own files, so a rebase doesn't inflate them. A pipeline waiting on a manual job counts as failing when required jobs failed. System notes and bot comments don't count as replies or reviewer activity. Commits behind are only counted for your own merge requests, and the last review only for others'. No schema probe: only GitLab 19.2 Enterprise Edition is supported for now.

**Known gaps**: a pipeline that turns from running to manual without changing the merge request's update time stays pending until the details are fetched for another reason.

</details>

### ✅ ~~Dashboard service, dashboard sheet, repo picker and settings~~
**Status**: done
**Reason**: built, reviewed and fixed on `main` on 2026-12-10; created, synced and reordered dashboards in the running app against GitHub and an internal GitLab (read-only).

<details>
<summary>What it does, decisions and deviations</summary>

**Backend**: `DashboardService` reads a dashboard from the cache (`DashboardFromCache`), syncs it (`SyncDashboard`, manual or automatic), refreshes "Viewed" states of a Reviewing dashboard on focus (`RefreshViewed`) and searches repos per account (`SearchRepos`). A failing repo carries its own problem (not found, token rejected, rate limited, account unavailable, failed) and keeps its cached pull requests. Only one sync round per dashboard runs at a time: a manual refresh during an automatic sync waits for it and then runs once, and the sync events cover the whole sequence.

**Frontend**: a create and edit sheet (TanStack Form) with name, mode, account, a debounced repo search and reorderable pinned repos; closing it with unsaved edits asks "Discard changes?", and Escape in the search first clears the search. Dashboards in the sidebar reorder through a grip handle. Reordering uses DiceUI's Sortable (built on dnd-kit), which covers mouse, touch, keyboard and screen-reader announcements. A repo settings page edits ignore globs and required approvals; a "Dashboards" card in Settings holds reading pace, refresh interval and the app-wide ignore globs with "Restore shipped defaults". The sync runs on mount, on focus when older than a minute, and on the interval while the window is visible (focused or not).

**Deviations**: the sheet has no default filter, drafts or excluded-authors fields yet (moved to the views batch); the start screen's dashboard cards show mode and repo count, not headline numbers (views batch); stacks read from the cache alone are grouped without the default branch until the next sync; the footer's Cancel closes the sheet without asking, because it is an explicit discard.

**Not verified in the running app**: the native "Edit dashboard…" menu entry, dragging with the mouse, and a rejected token or rate-limit hold (covered by Go tests).

</details>

### ✅ ~~Dashboard views for both modes~~
**Status**: done
**Reason**: built, reviewed twice, fixed and merged on 2026-12-10; checked live against an internal GitLab in the browser pane against the server build.

<details>
<summary>What it does, decisions and deviations</summary>

**Views**: presentational components under `frontend/src/components/review/` (totals header with progress ring, pull request rows, collapsible stack cards, merge-readiness popover, view controls, sync status), reused later by repo pages. Progress takes a list of segments and draws each with its own tone and tooltip, ready for file categories. Start screen cards show headline numbers from the cache only; the taskbar badge counts each pull request that needs you once.

**Your feedback, done**: Duplicate (right-click menu, palette, the Edit split button's menu); softer active sidebar entry; container-query layout in the sheet and view controls; toggles with a distinct active state and a check icon on Drafts; collapsible stacks; filter, sort and drafts in nuqs search params and saved as the dashboard's defaults on each change (the sheet gained "Default sort"); "My PRs" sorts "Recently updated", "Newest" and "Closest to merge" besides "Needs my action"; author, repo and branches link to the forge (links are built when the view is built, from patterns in each provider package, so cached pull requests get them too; a fork's source branch stays unlinked).

**Deviations**: the API budget button only shows for hosts that send rate-limit headers (an internal GitLab sends none, so it stays hidden there); filter choices on the page become the dashboard's stored defaults rather than a separate per-session state.

**Not verified**: the toggles in light mode, the multi-segment progress with real data (nothing passes two segments yet), clicking through the new links, GitHub views.

</details>
### ✅ ~~File categories with their own color in the progress bar~~
**Status**: done
**Reason**: built, reviewed (no bugs) and merged on 2026-12-10; checked live against an internal project in the browser pane.

<details>
<summary>What it does and decisions</summary>

Categories (name, globs, one of eight theme colors, "Count in the estimate") at app level in Settings, per dashboard in the sheet and per repo in the repo settings, edited with one shared container-query editor. Levels add up by name (case-insensitive); for a file the repo level wins, then the dashboard, then the app, and within a level the first listed. For a category's color and switch the most specific level that names it wins. The shipped yellow "Tests" category (`spec/**`, `**/*.spec.ts`, `**/*.test.*`, `**/*_test.go`, `**/__tests__/**`, `**/test/**`, `**/tests/**`, not in the estimate) is seeded once and covered by "Restore shipped defaults"; categories are in the export and import. The core reports lines and files per category on every pull request, stack and dashboard total; the estimate, the "lines left" headline and the "Quick wins" sort use only counted lines. Rings and bars (lines and files) draw one segment per category with a native tooltip ("Tests: 80 lines left"), and the header and rows show the split.

</details>

### ✅ ~~Category follow-ups from the review~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. Same-named categories with a different color or switch stay apart in the header, in a stable order, and segments use the shadcn tooltip. A category that reuses a broader one's name takes over its color and switch until changed.

<details>
<summary>The original task</summary>

**Notes**: two minor points from the file categories review, 2026-12-10, plus the unreviewed parts.
**Scope**: the dashboard header merges a category across repos into one entry with the first item's color and switch, so when repos disagree (one repo counts "Tests" in the estimate, another doesn't) the header ring colors and labels all of it alike; merge by name plus switch and color instead (`addCategory` in `internal/core/categories.go`). The header's category order follows the item sort; sort merged categories by a stable rank (app order, then name). The reviewer didn't reach the swatch picker and switch wiring in `frontend/src/components/settings/category-editor.tsx`, the repo settings page diff and the new tests; review those. Consider shadcn Tooltip instead of the native `title` tooltips on segments.

</details>

### ✅ ~~Repo pages in the sidebar~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-10; checked live against an internal GitLab in the browser pane against the server build.

<details>
<summary>What it does, decisions and deviations</summary>

**Sidebar**: a collapsible "Repositories" group (open state remembered) lists every repo pinned in a dashboard plus repos added directly through "+", sorted by path. Pinned repos show a pin naming their dashboards and can't be removed; directly added ones can, with Undo. Native right-click menus offer Open, Repo settings… and Remove from sidebar. The palette lists "Repo: <path>" and "Add repository".

**Repo page**: `/repos/$repoKey` renders the dashboard view components unchanged, with a "Reviewing" / "My PRs" toggle; mode, filter, sort and drafts live in nuqs search params and are saved per repo in a `repo_views` table (separate from repo settings, which are deleted when they equal the defaults). Directly added repos live in `sidebar_repos`; both tables are in the settings export and import. Repo pages exclude no authors.

**Syncing**: dashboards and repo pages share the cache. A per-repo lock, taken in sorted order, keeps two syncs from fetching the same repo at once; an automatic sync that had to wait reads the repos fetched meanwhile from the cache instead of fetching again (only the REST list is free on GitHub, the volatile GraphQL query costs points), while a manual refresh still fetches. A round locks a whole account batch, so a repo page can wait for a dashboard's batch. Sync problems are kept per repo and account, so they show on both pages. After a sync only the views that list a synced repo are rebuilt.

**Not verified**: the native right-click menus, GitHub repos, light mode, the focus "Viewed" refresh in the running app (Go tests cover it).

</details>
### ✅ ~~Several dashboards open at once: split view and separate windows~~
**Status**: done
**Notes**: both reviewed and merged on 2026-12-31. Real windows could not be tried by the agents, so the list under "Needs you" at the top covers them.

<details><summary>Scope, decisions and what is not verified</summary>

**Decisions made while building**: the main page can be moved but has no close button. Layouts are not part of the settings export, and an import keeps the existing ones for the pages that are still there. Removing a repo hides its pane, and adding it back or pressing "Undo" restores it.
**Not verified**: the native right-click menus, the real Import button, and panes with real pull requests on GitHub.
**Notes**: your request, 2026-12-10. Comes after repo pages, because a split pane shows a dashboard or a repo page with the same components.
**Scope**: the main dashboard route stays as it is. A context action "Open in split view" (in the sidebar's right-click menu, the page's chevron menu and the command palette) opens another dashboard or repo next to the current one in a draggable, resizable layout built on shadcn's Resizable component; panes can be closed and their sizes are remembered. Every open dashboard is highlighted in the sidebar, the focused one strongest. You want separate windows too (2026-12-11): add "Open in new window" next to "Open in split view", using Wails' support for several windows.
**Layout model (agreed 2026-12-11)**: the route keeps the main dashboard's or repo's key, and the split layout belongs to that main page: the other panes, their order and sizes are saved in the database per main page, the way Claude Desktop keeps its splits. Leaving for another dashboard and coming back restores the split, and so does restarting the app. Open windows and their pages are restored on restart as well.

**Decisions about the windows**: "Open in new window" brings an extra window that already shows the page to the front instead of opening a second one. Closing an extra window forgets it; quitting keeps the open ones for the next start, with page, position and maximised state. After a hidden start at login they wait until the main window is shown. Two windows on the same dashboard share its filter, sort and split, because those are saved per dashboard. A window lying across two displays with different scaling can come back slightly smaller or shifted. A settings form saves only the fields changed in it, so two windows don't undo each other; a list such as the ignore globs counts as one field.

</details>

### ✅ ~~One function decides which files count as viewed~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. It is `FileRules.ConsideredViewed` in `internal/core/considered.go`. A file with several reasons counts as ignored first, then deleted, then category. Ignored files stay out of the totals, because one large lockfile would otherwise fill the circle by itself.

<details>
<summary>The original task</summary>

**Notes**: your architecture point, 2026-12-16. Build this first; the progress circle fix, deleted files counting as progress and the mark-as-viewed button all use it.
**Scope**: a single Go function in `internal/core` is the one source of truth for the files that aren't viewed yet but count as viewed: deleted files, files matched by the ignore globs, and files in a category with the "counts as progress" switch on, from the app, dashboard and repo levels together. It returns each file with the reason it counts. The progress, the percentage, the time estimate's exclusions and the mark-as-viewed button all read from it; nothing else repeats these rules.

</details>

### ✅ ~~Progress circle fills as fast as possible~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. The switch is now called "Counts as progress", and the migration turned it on for every existing category. The percentage equals the filled part of the ring.

<details>
<summary>The original task</summary>

**Notes**: your correction, 2026-12-11: I built the opposite of what you meant. Do this first in the next batch, or as its own batch if you ask for just this.
**Scope**: the circle is there to feel progress quickly. A category with its switch on (rename it, e.g. "Counts as progress") has its files count as progress straight away, so test files raise the fill instead of sitting as an unfilled yellow segment; they still show in their color until viewed. Today `LinesProgress` in `internal/core/reviewing.go` is viewed lines over all lines, and the switch only takes lines out of the time estimate. The percentage must include files already viewed; check in the running app why it doesn't seem to (likely the re-review count after new pushes, or the label using the "since your review" range) and make the number match the fill. Keep the time estimate excluding those categories.

</details>

### ✅ ~~Deleted files count as progress~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. GitHub reports deleted files with the files; for GitLab, Greenlight asks its list of diffs when a file has no added lines. A renamed file without changes holds back no lines but still counts as one unviewed file.

<details>
<summary>The original task</summary>

**Notes**: your request, 2026-12-16. Belongs with the progress circle fix above and can go in the same batch.
**Scope**: today every file's lines are its additions plus its deletions (`internal/core/reviewing.go`), so a deleted file adds all its removed lines to the total, as GitLab's count does, but they only count as reviewed once the file is marked viewed. A deleted file needs no reading, so count its lines as progress straight away, like a category with "Counts as progress" on; keep them out of the time estimate. First check how GitHub and GitLab report a deleted file (status field, whether it can be marked viewed) and whether a renamed file with no changes shows up the same way.

</details>

### ✅ ~~Mark ignored and "counts as progress" files as viewed on the forge~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. The button "Mark N files viewed" is on pull requests and stacks, on GitHub only. Greenlight reads the files again right before marking, so a restored file is not marked unread. It has only run against a mocked GitHub so far; try it once on one of your own pull requests.

<details>
<summary>The original task</summary>

**Notes**: your request, 2026-12-16. This is Greenlight's first write to GitHub or GitLab; the README says it only reads, so update that sentence with it.
**Decision (2026-12-16)**: marking files viewed is an optional capability each provider declares. GitHub offers it through the `markFileAsViewed` GraphQL mutation. GitLab has no API for its "Viewed" checkboxes (they live in the browser), so it doesn't declare the capability and the button doesn't show on GitLab merge requests; Greenlight keeps no viewed marks of its own.
**Scope**: a button on each pull request and on each stack ("Mark ignored and test files viewed", wording to settle) that marks the files of the "considered viewed" list (one Go function, described in "One function decides which files count as viewed") as viewed on the forge. It shows how many files it will mark, refreshes the item afterwards, and reports files the forge refused. Agents can't test the GitHub write against real repos (live checks are read-only), so it needs a mocked API test and a check by you on one of your own pull requests.

</details>

### ✅ ~~Polish from your feedback of 2026-12-11~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. The popover opens 4 pixels below the circle, the dialog no longer overflows, and "Changes since your review" sits beside the line count.

<details>
<summary>The original task</summary>

**Scope**: the merge readiness popover sits too far from the progress circle; reduce its offset. The "Add a repository" dialog overflows horizontally; fix it with container queries and truncation. Move "Changes since your review" next to "1'967 lines since your review", since both describe the same thing.

</details>

### ✅ ~~Settings page scrolls twice, and the dashboard sheet opens scrolled down~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. Hidden inputs beside the switches had stretched the page, and the repo search list had scrolled its first result into view.

<details>
<summary>The original task</summary>

**Notes**: your bug report, 2026-12-14.
**Scope**: the Settings page shows two scrollbars because an empty section below the content makes the page taller than its scroll container; remove it so only one area scrolls. The edit dashboard sheet opens scrolled to the bottom instead of the top, where the focused name input is; it should open at the top (likely the autofocus scrolling a later field into view, or a scroll position kept from the last open).

</details>

### ✅ ~~"Newest" sort in the Reviewing mode~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30.

<details>
<summary>The original task</summary>

**Notes**: your request, 2026-12-15.
**Scope**: add a "Newest" sort to the Reviewing mode that orders pull requests by when they were opened, newest first, next to the existing sorts in `internal/core/sort.go` and the sort select. Stacks sort by their newest pull request.

</details>

### ✅ ~~Switching modes resets the "Drafts" toggle~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. Every mode switch had overwritten the choice with the new mode's defaults. Dashboards and repo pages now keep a filter, sort and drafts choice per mode.

<details>
<summary>The original task</summary>

**Notes**: your bug report, 2026-12-15.
**Scope**: turning "Drafts" on in Reviewing, switching to My PRs and back turns it off again. The toggle must survive the mode switch on dashboards and repo pages; check whether the mode switch drops the nuqs search param or whether the saved view default overwrites it, and keep each mode's own filter, sort and drafts choice.

</details>

### ✅ ~~Quit the app from inside it~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. An app menu left of the logo and the command palette both offer "Quit Greenlight". Quitting the native app with close-to-tray on is not verified yet.

<details>
<summary>The original task</summary>

**Scope**: an app menu left of the logo with "Quit Greenlight" (and room for later entries), plus a "Quit" entry in the command palette. Both call a backend method that really exits, not close-to-tray.

</details>

### ✅ ~~Start at login, managed from the app~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. The switch is in the "Startup" card in Settings. When Windows' own startup settings block Greenlight, the card says so. The real registration and the hidden start are not verified yet.

<details>
<summary>The original task</summary>

**Scope**: a "Start Greenlight at login" switch in Settings, on Wails' own `AutostartManager` (Wails 3.1.0, `pkg/application/autostart_manager.go`; on Windows it writes a value under the user's `Run` registry key). Read the current state from the manager rather than storing it, and start minimized to the tray when launched at login.

</details>

### ✅ ~~Taskbar and tray badge looks skewed~~
**Status**: done
**Reason**: built, reviewed, fixed and merged on 2026-12-30. Wails' badge drawing misplaces the digits when the display is scaled, so Greenlight draws the Windows badge itself. The rendered images are right at 100 % and 150 %; the real taskbar is not verified yet.

<details>
<summary>The original task</summary>

**Notes**: your screenshot, 2026-12-14: the red count badge on the taskbar icon is squashed and off-center. Do this in the next batch you start.
**Scope**: render the badge as a crisp circle at the icon's real pixel size (draw it at the target DPI instead of scaling a bitmap), centered digits, a "9+" form for large counts, and check it at 100 % and 150 % display scaling.

</details>

### ✅ ~~Shared form components with TanStack Form's form composition~~
**Status**: done
**Reason**: built, reviewed and merged on 2026-12-30. `frontend/src/components/form/app-form.ts` holds the one `createFormHook`; the app and repo settings share the ignore globs and categories as a field group, and the dashboard sheet is split into sections with `withForm`. Behavior is unchanged.

<details>
<summary>The original task</summary>

**Notes**: today the three forms (dashboard sheet, review settings, repo settings) each call plain `useForm`; there is no `createFormHook`, so nothing uses `fieldComponents`, `formComponents`, `withForm` or `withFieldGroup` yet.
**Scope**: create one `useAppForm` with `createFormHook`, register the shared field components (text, switch, select, tags, the category editor) as `fieldComponents`, the submit bar as `formComponents`, and turn the parts the three forms share (the category editor, the review settings) into `withFieldGroup` groups. Do it before the split view, which adds more forms.

</details>

### ✅ ~~Detail popovers and sheets on the dashboard items~~
**Status**: done
**Notes**: reviewed and merged on 2026-12-31. Conflicting files are left out, because neither GitHub nor GitLab documents an API for them. The GitHub requests were checked against GitHub's documentation and mocked responses only; the end-to-end check has to cover them.

<details><summary>Scope and decisions</summary>

**Scope**: popovers on click for "1 of 2 approvals" (who approved, who is still required, approval rules) and "Checks pass/fail" (the pipelines or workflow runs with their jobs, status, duration and links). Sheets for "2 open, 4 resolved" (the discussions with their comments, open ones first, links to the provider) and "3 of 30 files viewed" (the changed files with added and removed lines per file, their category color and viewed state). "1'967 lines since your review" opens the same files sheet for the commit range from your last reviewed commit to the head. Hover cards (shadcn HoverCard) for the author (name, avatar, their open PRs here), the repo (description, default branch, open PR count) and branches (latest commit, ahead and behind the target).
**Ideas, all agreed on 2026-12-11**: a hover card on the stack indicator showing the whole stack with each PR's state; a popover on the "updated" time with the recent activity (pushes, comments, approvals); a popover on labels and milestones; a popover on merge conflicts naming the conflicting files where the provider reports them; keyboard shortcuts to open the sheets from a focused item. Each needs a check of what the providers return and what it costs in rate limit before building.

**Decisions made while building**: extra data loads only when a popover, sheet or card opens, never in the regular sync, and an open one reloads after a sync. The checks text opens the popover, where the failing job comes first with its link. The discussions sheet shows only threads that can be resolved. Images in comments appear as links, so opening a comment loads nothing from outside. Avatars that a GitLab server only serves to a signed-in session fall back to initials.

</details>

### 🟡 End-to-end check against real repos
**Status**: in progress
**GitLab**: done on 2026-12-31. All 50 open merge requests of four busy projects on an internal GitLab were compared with GitLab's own answers. Filters, stack order, files, lines, percentages, approvals, threads, conflicts and commits behind match. Five differences were fixed and merged: a moved and rewritten file counted twice, activity within a minute of the last change could be missed, a draft was called "Ready to merge", the first sync showed "100%", and rows showed through the title bar of stacked panes. The remaining differences were fixed the same day in tasks of their own.
**Measured cost on GitLab**: 33 requests for a first sync of three projects with 46 merge requests, 5 for a refresh with nothing changed. After the fixes that followed, 30 and 1.
**GitHub**: open. The agents stay off GitHub because of your rate limit, so either you try it or you allow one read-only check on one repo.

### ✅ ~~A pipeline waiting for a manual job shows "Checks running"~~
**Status**: done
**Notes**: merged on 2026-12-31. Rows and popovers say "Checks wait for a manual job". It does not count as passed, and a failed required job still counts as failing. GitHub is unchanged.

<details><summary>Evidence from the check</summary>

**Evidence**: 12 of 50 merge requests on an internal GitLab showed "Checks running" although nothing ran, one of them for a month. The app has no state for a pipeline that waits for someone to start a job.

</details>

### ✅ ~~Lines since your review are wrong after a rebase on GitLab~~
**Status**: done
**Notes**: merged on 2026-12-31. After a rebase, the diffs GitLab stores with the reviewed and the latest version are compared file by file, and the result is kept for that pair. A new target branch leads to a fresh comparison. A file too large for GitLab to return its diff can still count whole. No open merge request had changed since your review, so this was checked on real version pairs, not on a real row.

<details><summary>Evidence from the check</summary>

**Evidence**: one rebased merge request showed 570 lines where the files differ by 3,529, because GitLab leaves diffs out of a large comparison. When the comparison passes GitLab's limit of 1,000 files, every file counts as not viewed. Comparing the diffs stored with the two merge request versions is the likely fix.

</details>

### ✅ ~~Merge requests blocked by another merge request don't say so~~
**Status**: done
**Notes**: merged on 2026-12-31. "My PRs" says "Blocked by 1 pull request" with a link in the readiness popover, and a blocked one is not called ready to merge. It needs GitLab Premium or Ultimate.

<details><summary>Evidence from the check</summary>

**Evidence**: two of 50 merge requests were blocked in GitLab by another merge request, and "My PRs" does not name that as the reason.

</details>

### ✅ ~~Keyboard navigation in the list is missing~~
**Status**: done
**Notes**: merged on 2026-12-31.

<details><summary>Behaviour and decisions</summary>

Arrow keys or J and K move from row to row, including stack headers and the rows inside them. Enter expands or collapses a stack, O opens the pull request in the browser. J starts at the first visible row of the focused pane from anywhere except dialogs and text fields; the down arrow only when nothing else has the focus. The list is one Tab stop: Tab goes through the current row's buttons and then leaves the list. The focus stays on its pull request through a background sync and comes back after the command palette closes. Radix' roving focus group keeps the single Tab stop.

</details>

### 🔴 Should "Needs my review" leave out your own pull requests?
**Status**: needs decision
**Evidence**: all three merge requests in that filter in the check, and nine of ten with drafts, were your own, because you assign them to yourself. The agreed rule is "review requested or assigned".
**Recommendation**: leave your own out, because "My PRs" already shows them. It is a one-line change.

### ✅ ~~Create the GitHub repository and push~~
**Status**: done
**Reason**: created on 2026-12-14 as the public repository https://github.com/Dan6erbond/greenlight with Dan6erbond's `gh` account, and `main` pushed. The history had been rewritten beforehand to drop the internal GitLab's names, and the backup of the old history was deleted after publishing. A README with your screenshot and the MIT license followed the same day.
