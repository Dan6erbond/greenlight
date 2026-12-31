package domain

import "strings"

// Capabilities declare what a forge can report and take. Every provider declares its
// default set, and each server carries its own copy, which a source (or later
// an API client, after probing the server) may narrow: GitHub Enterprise
// Server has no native stacks, GitLab Free has no approval rules. The core
// service and the frontend adapt to a server's capabilities rather than to
// the provider kind, so a new provider only has to describe itself honestly.
type Capabilities struct {
	// ViewedFiles says whether per-file "Viewed" states are stored by the
	// forge, inferred by the provider, or unknown.
	ViewedFiles ViewedFilesSupport `json:"viewedFiles"`
	// NativeStacks is true when the forge itself knows stacks of pull
	// requests; otherwise every stack is inferred from branch chains.
	NativeStacks bool `json:"nativeStacks"`
	// ApprovalCount is true when the forge reports how many approvals a pull
	// request needs (ApprovalsCount).
	ApprovalCount bool `json:"approvalCount"`
	// ApprovalVerdict is true when the forge reports at least whether the
	// approval requirement is met (ApprovalsVerdict), even without a count.
	ApprovalVerdict bool `json:"approvalVerdict"`
	// ThreadResolution is true when review threads can be resolved, so
	// "threads resolved" is a merge-readiness check and threads can await an
	// answer. Without it the core service ignores threads altogether.
	ThreadResolution bool `json:"threadResolution"`
	// CommitsBehind is true when the forge reports how many commits a pull
	// request's head is behind its base branch.
	CommitsBehind bool `json:"commitsBehind"`
	// Blockers is true when the forge reports which other pull requests must
	// be merged before a pull request.
	Blockers bool `json:"blockers"`
	// MarkViewed is true when Greenlight can mark a pull request's files as
	// viewed on the forge. The clients of such a server implement
	// provider.ViewedMarker.
	MarkViewed bool `json:"markViewed"`
}

// Account is one login on one server. It is identified by provider, host and
// login only (see Key), not by the source it came from, so a pinned repo
// keeps working when you switch how you log in (for example from the gh CLI
// to a token added in Greenlight). An Account rebuilt from a RepoRef (see
// RepoRef.AccountRef) is enough to get a token or a client from the provider
// registry, which finds the source itself.
type Account struct {
	Provider ProviderKind `json:"provider"`
	Host     string       `json:"host"`
	Login    string       `json:"login"`
	// Sources are every source that knows this login, highest precedence
	// first; the account's token comes from the first. Discovery fills it in;
	// it is not part of the account's identity.
	Sources []SourceKind `json:"sources"`
	// Active is true when a source that knows the login uses it by default on
	// this server, for example gh's active account.
	Active bool `json:"active"`
}

// Key identifies the account, for example "github:github.com/octocat".
func (a Account) Key() string {
	return strings.ToLower(string(a.Provider) + ":" + a.Host + "/" + a.Login)
}

// Server is one forge instance a provider can reach (github.com, a GitHub
// Enterprise host, gitlab.com, a self-hosted GitLab), merged across every
// source that knows it, with the accounts on it. It is identified by provider
// and host (see Key).
type Server struct {
	Provider ProviderKind `json:"provider"`
	// Host is the web host name, for example "github.com" or "git.example.com".
	Host string `json:"host"`
	// WebURL is the root of the web UI, for example "https://github.com".
	WebURL string `json:"webUrl"`
	// APIBaseURL is the root of the forge's REST API, for example
	// "https://api.github.com" or "https://git.example.com/api/v4".
	APIBaseURL string `json:"apiBaseUrl"`
	// GraphQLURL is the forge's GraphQL endpoint, for example
	// "https://api.github.com/graphql" or "https://git.example.com/api/graphql";
	// empty when the forge has none.
	GraphQLURL string `json:"graphqlUrl"`
	// Capabilities are what this server can report. A source that leaves
	// them zero gets the provider's default set.
	Capabilities Capabilities `json:"capabilities"`
	// Sources are every source that knows the server, highest precedence
	// first. When sources disagree on the URLs or capabilities, the first
	// one's win.
	Sources []SourceKind `json:"sources"`
	// Accounts are sorted by login.
	Accounts []Account `json:"accounts"`
}

// Key identifies the server, for example "github:github.com".
func (s Server) Key() string { return strings.ToLower(string(s.Provider) + ":" + s.Host) }

// Problem is a reason discovery found fewer servers or accounts than it
// might have: a source that is missing or failed, or a server whose login is
// not usable. Message is written by Greenlight and never contains CLI output
// or tokens.
type Problem struct {
	Provider ProviderKind `json:"provider"`
	Source   SourceKind   `json:"source"`
	// Host is empty when the problem concerns the whole source.
	Host    string      `json:"host"`
	Kind    ProblemKind `json:"kind"`
	Message string      `json:"message"`
}

// ProviderStatus is one provider with what discovery found for it.
type ProviderStatus struct {
	Kind ProviderKind `json:"kind"`
	// Name is the provider's display name, for example "GitHub".
	Name string `json:"name"`
	// Enabled is false for a provider switched off in the settings; it then
	// has no servers and no problems, because discovery skipped it.
	Enabled bool `json:"enabled"`
	// Capabilities are the provider's default set; each server carries its
	// own, possibly narrower, set.
	Capabilities Capabilities `json:"capabilities"`
	// Servers are sorted by host, one per host.
	Servers  []Server  `json:"servers"`
	Problems []Problem `json:"problems"`
}

// Discovery is the result of discovering every provider's servers and
// accounts, in the order the providers are registered.
type Discovery struct {
	Providers []ProviderStatus `json:"providers"`
}
