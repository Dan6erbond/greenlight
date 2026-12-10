package provider

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// fakeSource and fakeProvider stand in for a provider the core service has
// never heard of, such as Gitea. The source's tokens name the source, so a
// test can tell which source handed one out.
type fakeSource struct {
	kind      domain.SourceKind
	servers   []domain.Server
	problems  []domain.Problem
	discovers *atomic.Int32
	mu        *sync.Mutex
	forgotten *[]string
}

func (s fakeSource) Kind() domain.SourceKind { return s.kind }
func (s fakeSource) Discover(context.Context) ([]domain.Server, []domain.Problem) {
	if s.discovers != nil {
		s.discovers.Add(1)
	}
	return s.servers, s.problems
}
func (s fakeSource) Token(_ context.Context, acc domain.Account) (string, error) {
	return string(s.kind) + "-token-for-" + acc.Login, nil
}
func (s fakeSource) Forget(acc domain.Account) {
	if s.forgotten != nil {
		s.mu.Lock()
		*s.forgotten = append(*s.forgotten, string(s.kind)+":"+acc.Key())
		s.mu.Unlock()
	}
}

type fakeProvider struct {
	kind    domain.ProviderKind
	sources []Source
	calls   *atomic.Int32
}

func (p fakeProvider) Kind() domain.ProviderKind { return p.kind }
func (fakeProvider) Name() string                { return "Gitea" }
func (fakeProvider) Capabilities() domain.Capabilities {
	return domain.Capabilities{ThreadResolution: true}
}
func (p fakeProvider) Sources() []Source {
	if p.calls != nil {
		p.calls.Add(1)
	}
	return p.sources
}
func (fakeProvider) Client(srv domain.Server, acc domain.Account, tokens TokenSource, deps Deps) (Client, error) {
	return tokenClient{srv, acc, tokens, deps}, nil
}

// tokenClient only exists to hand what the client got back to the test.
type tokenClient struct {
	server  domain.Server
	account domain.Account
	tokens  TokenSource
	deps    Deps
}

func (tokenClient) SearchRepos(context.Context, string) ([]domain.Repo, error) { return nil, nil }
func (tokenClient) ReviewItems(context.Context, []domain.RepoRef) ([]domain.ReviewItem, error) {
	return nil, nil
}
func (tokenClient) ViewedStates(context.Context, []domain.PRRef) (map[string][]domain.ChangedFile, error) {
	return nil, nil
}
func (tokenClient) GeneratedPatterns(context.Context, domain.RepoRef) ([]domain.GeneratedPattern, error) {
	return nil, nil
}

const gitea domain.ProviderKind = "gitea"

func giteaProvider() fakeProvider {
	return fakeProvider{kind: gitea, sources: []Source{
		fakeSource{kind: "tea", servers: []domain.Server{
			{Host: "z.example.com", Accounts: []domain.Account{{Login: "zed"}}},
			{Host: "codeberg.org", APIBaseURL: "https://codeberg.org/api/v1", Accounts: []domain.Account{{Login: "Bob"}, {Login: "alice"}}},
		}},
		fakeSource{kind: domain.SourceManual, problems: []domain.Problem{{Host: "x", Kind: domain.ProblemNotLoggedIn, Message: "m"}}},
	}}
}

func TestRegistryWithANewProvider(t *testing.T) {
	reg, err := NewRegistry(giteaProvider())
	if err != nil {
		t.Fatal(err)
	}
	d := reg.Discover(context.Background())
	if len(d.Providers) != 1 {
		t.Fatalf("providers = %+v", d.Providers)
	}
	st := d.Providers[0]
	if st.Kind != gitea || !st.Enabled || st.Name != "Gitea" || !st.Capabilities.ThreadResolution {
		t.Errorf("status = %+v", st)
	}
	if len(st.Servers) != 2 || st.Servers[0].Host != "codeberg.org" {
		t.Fatalf("servers = %+v; want sorted by host", st.Servers)
	}
	cb := st.Servers[0]
	if cb.Provider != gitea || !slices.Equal(cb.Sources, []domain.SourceKind{"tea"}) || cb.Accounts[0].Login != "alice" || cb.Accounts[1].Login != "Bob" {
		t.Errorf("server = %+v; want provider and source stamped, accounts sorted", cb)
	}
	if !cb.Capabilities.ThreadResolution {
		t.Errorf("server capabilities = %+v; want the provider's default set", cb.Capabilities)
	}
	acc := cb.Accounts[0]
	if acc.Provider != gitea || !slices.Equal(acc.Sources, []domain.SourceKind{"tea"}) || acc.Host != "codeberg.org" {
		t.Errorf("account = %+v", acc)
	}
	if len(st.Problems) != 1 || st.Problems[0].Provider != gitea || st.Problems[0].Source != domain.SourceManual {
		t.Errorf("problems = %+v", st.Problems)
	}

	// An account rebuilt from a pinned repo has no sources; the registry
	// finds them, and the client gets the account's server.
	ref := domain.RepoRef{Provider: gitea, Host: "CodeBerg.org", Account: "alice", FullPath: "a/b"}
	c, err := reg.Client(context.Background(), ref.AccountRef())
	if err != nil {
		t.Fatal(err)
	}
	tc := c.(tokenClient)
	if tok, err := tc.tokens.Token(context.Background()); err != nil || tok != "tea-token-for-alice" {
		t.Errorf("client token = %q, %v", tok, err)
	}
	if tc.server.APIBaseURL != "https://codeberg.org/api/v1" || tc.deps.HTTP == nil || tc.deps.Cache == nil || tc.deps.Clock == nil {
		t.Errorf("client got server %+v and deps %+v", tc.server, tc.deps)
	}

	// SetDeps hands the given dependencies on and fills the missing ones.
	shared := &http.Client{}
	reg.SetDeps(Deps{HTTP: shared})
	c, err = reg.Client(context.Background(), ref.AccountRef())
	if err != nil {
		t.Fatal(err)
	}
	if d := c.(tokenClient).deps; d.HTTP != shared || d.Cache == nil || d.Clock == nil {
		t.Errorf("after SetDeps the client got deps %+v", d)
	}
	if _, err := reg.Client(context.Background(), domain.Account{Provider: gitea, Host: "z.example.com", Login: "alice"}); err == nil {
		t.Error("Client() accepted an account no source knows on that server")
	}
}

// Two sources that know the same host and login give one server and one
// account; the manual source ranks first and hands out the token, whatever
// the order the provider lists its sources in.
func TestRegistryMergesSourcesByHostAndLogin(t *testing.T) {
	var mu sync.Mutex
	var forgotten []string
	cli := fakeSource{kind: "tea", mu: &mu, forgotten: &forgotten, servers: []domain.Server{{
		Host: "codeberg.org", APIBaseURL: "https://cli.example/api",
		Accounts: []domain.Account{{Login: "alice", Active: true}, {Login: "carol"}},
	}}}
	manual := fakeSource{kind: domain.SourceManual, mu: &mu, forgotten: &forgotten, servers: []domain.Server{{
		Host: "Codeberg.org", APIBaseURL: "https://manual.example/api",
		Capabilities: domain.Capabilities{ViewedFiles: domain.ViewedFilesUnsupported},
		Accounts:     []domain.Account{{Login: "Alice"}},
	}}}
	reg, err := NewRegistry(fakeProvider{kind: gitea, sources: []Source{cli, manual}})
	if err != nil {
		t.Fatal(err)
	}
	st := reg.Discover(context.Background()).Providers[0]
	if len(st.Servers) != 1 {
		t.Fatalf("servers = %+v; want one merged server", st.Servers)
	}
	srv := st.Servers[0]
	if !slices.Equal(srv.Sources, []domain.SourceKind{domain.SourceManual, "tea"}) {
		t.Errorf("server sources = %v; want manual first", srv.Sources)
	}
	if srv.APIBaseURL != "https://manual.example/api" || srv.Capabilities.ViewedFiles != domain.ViewedFilesUnsupported {
		t.Errorf("server = %+v; want the manual source's URLs and capabilities", srv)
	}
	if len(srv.Accounts) != 2 {
		t.Fatalf("accounts = %+v; want alice merged, and carol", srv.Accounts)
	}
	alice := srv.Accounts[0]
	if alice.Login != "Alice" || !alice.Active || !slices.Equal(alice.Sources, []domain.SourceKind{domain.SourceManual, "tea"}) {
		t.Errorf("alice = %+v; want one account known to both sources, active from the CLI", alice)
	}
	if carol := srv.Accounts[1]; !slices.Equal(carol.Sources, []domain.SourceKind{"tea"}) {
		t.Errorf("carol = %+v", carol)
	}

	ctx := context.Background()
	rebuilt := domain.Account{Provider: gitea, Host: "codeberg.org", Login: "alice"}
	if tok, err := reg.Token(ctx, rebuilt); err != nil || tok != "manual-token-for-Alice" {
		t.Errorf("alice's token = %q, %v; want the manual source's", tok, err)
	}
	if tok, err := reg.Token(ctx, domain.Account{Provider: gitea, Host: "codeberg.org", Login: "carol"}); err != nil || tok != "tea-token-for-carol" {
		t.Errorf("carol's token = %q, %v; want the CLI source's", tok, err)
	}

	// A client that gets a 401 drops the token at the source that gave it.
	c, err := reg.Client(ctx, rebuilt)
	if err != nil {
		t.Fatal(err)
	}
	c.(tokenClient).tokens.Forget()
	if !slices.Equal(forgotten, []string{"manual:gitea:codeberg.org/alice"}) {
		t.Errorf("forgotten = %v; want alice's token dropped at the manual source", forgotten)
	}

	got, err := reg.Server(ctx, gitea, "CODEBERG.ORG")
	if err != nil || got.APIBaseURL != "https://manual.example/api" {
		t.Errorf("Server() = %+v, %v", got, err)
	}
}

// A lookup before any discovery discovers the provider once, even for many
// concurrent callers, and an unknown account does not loop.
func TestRegistryDiscoversOnAMiss(t *testing.T) {
	var discovers, sourcesCalls atomic.Int32
	src := fakeSource{kind: "tea", discovers: &discovers, servers: []domain.Server{{
		Host: "codeberg.org", Accounts: []domain.Account{{Login: "alice"}},
	}}}
	reg, err := NewRegistry(fakeProvider{kind: gitea, sources: []Source{src}, calls: &sourcesCalls})
	if err != nil {
		t.Fatal(err)
	}
	sourcesCalls.Store(0)
	acc := domain.Account{Provider: gitea, Host: "codeberg.org", Login: "alice"}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if tok, err := reg.Token(context.Background(), acc); err != nil || tok != "tea-token-for-alice" {
				t.Errorf("Token() = %q, %v", tok, err)
			}
		})
	}
	wg.Wait()
	if n := discovers.Load(); n < 1 || n > 10 {
		t.Fatalf("discovered %d times", n)
	}
	before := discovers.Load()
	if _, err := reg.Token(context.Background(), acc); err != nil || discovers.Load() != before {
		t.Errorf("a known account was discovered again: %v", err)
	}
	if _, err := reg.Token(context.Background(), domain.Account{Provider: gitea, Host: "codeberg.org", Login: "nobody"}); err == nil {
		t.Error("Token() handed out a token for an account no source knows")
	}
	if discovers.Load() != before+1 {
		t.Errorf("an unknown account ran %d discoveries; want one", discovers.Load()-before)
	}

	// Each discovery asks the provider for its sources once.
	sourcesCalls.Store(0)
	reg.Discover(context.Background())
	if n := sourcesCalls.Load(); n != 1 {
		t.Errorf("Sources() called %d times in one discovery; want 1", n)
	}
}

func TestRegistryRejectsBadProviders(t *testing.T) {
	if _, err := NewRegistry(giteaProvider(), giteaProvider()); err == nil {
		t.Error("duplicate kinds accepted")
	}
	if _, err := NewRegistry(fakeProvider{kind: "Not Valid"}); err == nil {
		t.Error("invalid kind accepted")
	}
	twice := fakeProvider{kind: gitea, sources: []Source{fakeSource{kind: "a"}, fakeSource{kind: "a"}}}
	if _, err := NewRegistry(twice); err == nil {
		t.Error("two sources of one kind accepted")
	}
}

func TestRegistryEnabledFlags(t *testing.T) {
	reg, _ := NewRegistry(giteaProvider())
	if !reg.Enabled(gitea) || reg.Enabled("unknown") {
		t.Fatal("a registered provider must start enabled, an unknown one never is")
	}
	reg.SetEnabled(map[domain.ProviderKind]bool{gitea: false, "unknown": true})
	if reg.Enabled(gitea) {
		t.Fatal("SetEnabled did not disable the provider")
	}
	if _, err := reg.Provider(gitea); err == nil {
		t.Error("Provider() returned a disabled provider")
	}
	d := reg.Discover(context.Background())
	if d.Providers[0].Enabled || len(d.Providers[0].Servers) != 0 {
		t.Errorf("disabled provider = %+v", d.Providers[0])
	}
	reg.SetEnabled(nil)
	if !reg.Enabled(gitea) {
		t.Error("a provider missing from the flags must be enabled again")
	}
	if len(reg.Providers()) != 1 {
		t.Error("Providers() must list disabled providers too")
	}
}

func TestLimitToDisablesProvidersOutsideTheList(t *testing.T) {
	r, err := NewRegistry(fakeProvider{kind: domain.ProviderGitHub}, fakeProvider{kind: domain.ProviderGitLab})
	if err != nil {
		t.Fatal(err)
	}
	if unknown := r.LimitTo([]domain.ProviderKind{domain.ProviderGitLab, "gitea"}); !slices.Equal(unknown, []domain.ProviderKind{"gitea"}) {
		t.Fatalf("unknown = %v, want [gitea]", unknown)
	}
	r.SetEnabled(map[domain.ProviderKind]bool{domain.ProviderGitHub: true})
	if r.Enabled(domain.ProviderGitHub) {
		t.Fatal("github is enabled although the limit leaves it out")
	}
	if !r.Enabled(domain.ProviderGitLab) {
		t.Fatal("gitlab is disabled although the limit names it")
	}
	r.LimitTo(nil)
	if !r.Enabled(domain.ProviderGitHub) {
		t.Fatal("github stays disabled after the limit is lifted")
	}
}
