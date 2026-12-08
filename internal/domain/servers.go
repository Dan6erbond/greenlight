package domain

import "strings"

// Capabilities declare what a provider's forge can report. The core service
// and the frontend adapt to them rather than to the provider kind, so a new
// provider only has to describe itself honestly.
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
	// "threads resolved" is a merge-readiness check.
	ThreadResolution bool `json:"threadResolution"`
	// CommitsBehind is true when the forge reports how many commits a pull
	// request's head is behind its base branch.
	CommitsBehind bool `json:"commitsBehind"`
}

// Account is one login on one server.
type Account struct {
	Provider ProviderKind `json:"provider"`
	Host     string       `json:"host"`
	Login    string       `json:"login"`
	// Source is where the login came from; its token is fetched from there.
	Source SourceKind `json:"source"`
	// Active is true for the account the source uses by default on this
	// server, for example gh's active account.
	Active bool `json:"active"`
}

// Key identifies the account, for example "github:github.com/octocat".
func (a Account) Key() string {
	return strings.ToLower(string(a.Provider) + ":" + a.Host + "/" + a.Login)
}

// Server is one forge instance a provider can reach (github.com, a GitHub
// Enterprise host, gitlab.com, a self-hosted GitLab), as found by one source,
// with the accounts that source knows on it.
type Server struct {
	Provider ProviderKind `json:"provider"`
	// Host is the web host name, for example "github.com" or "git.example.com".
	Host string `json:"host"`
	// WebURL is the root of the web UI, for example "https://github.com".
	WebURL string `json:"webUrl"`
	// APIBaseURL is the root of the forge's REST API, for example
	// "https://api.github.com" or "https://git.example.com/api/v4". The API
	// code only ever needs this and an account's token.
	APIBaseURL string     `json:"apiBaseUrl"`
	Source     SourceKind `json:"source"`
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
	Enabled      bool         `json:"enabled"`
	Capabilities Capabilities `json:"capabilities"`
	// Servers are sorted by host, then source.
	Servers  []Server  `json:"servers"`
	Problems []Problem `json:"problems"`
}

// Discovery is the result of discovering every provider's servers and
// accounts, in the order the providers are registered.
type Discovery struct {
	Providers []ProviderStatus `json:"providers"`
}
