package provider

import (
	"context"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// fakeSource and fakeProvider stand in for a provider the core service has
// never heard of, such as Gitea.
type fakeSource struct {
	kind     domain.SourceKind
	servers  []domain.Server
	problems []domain.Problem
}

func (s fakeSource) Kind() domain.SourceKind { return s.kind }
func (s fakeSource) Discover(context.Context) ([]domain.Server, []domain.Problem) {
	return s.servers, s.problems
}
func (s fakeSource) Token(_ context.Context, acc domain.Account) (string, error) {
	return "token-for-" + acc.Login, nil
}
func (fakeSource) Forget(domain.Account) {}

type fakeProvider struct {
	kind    domain.ProviderKind
	sources []Source
}

func (p fakeProvider) Kind() domain.ProviderKind { return p.kind }
func (fakeProvider) Name() string                { return "Gitea" }
func (fakeProvider) Capabilities() domain.Capabilities {
	return domain.Capabilities{ThreadResolution: true}
}
func (p fakeProvider) Sources() []Source { return p.sources }
func (fakeProvider) Client(_ domain.Server, _ domain.Account, token TokenFunc) (Client, error) {
	return tokenClient{token}, nil
}

// tokenClient only exists to hand the token function back to the test.
type tokenClient struct{ token TokenFunc }

func (tokenClient) SearchRepos(context.Context, string) ([]domain.Repo, error) { return nil, nil }
func (tokenClient) ReviewItems(context.Context, []domain.RepoRef) ([]domain.ReviewItem, error) {
	return nil, nil
}
func (tokenClient) ViewedStates(context.Context, []domain.PRRef) (map[string][]domain.ChangedFile, error) {
	return nil, nil
}
func (tokenClient) GeneratedPaths(context.Context, domain.RepoRef) ([]string, error) { return nil, nil }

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
	if cb.Provider != gitea || cb.Source != "tea" || cb.Accounts[0].Login != "alice" || cb.Accounts[1].Login != "Bob" {
		t.Errorf("server = %+v; want provider and source stamped, accounts sorted", cb)
	}
	acc := cb.Accounts[0]
	if acc.Provider != gitea || acc.Source != "tea" || acc.Host != "codeberg.org" {
		t.Errorf("account = %+v", acc)
	}
	if len(st.Problems) != 1 || st.Problems[0].Provider != gitea || st.Problems[0].Source != domain.SourceManual {
		t.Errorf("problems = %+v", st.Problems)
	}

	c, err := reg.Client(cb, acc)
	if err != nil {
		t.Fatal(err)
	}
	if tok, err := c.(tokenClient).token(context.Background()); err != nil || tok != "token-for-alice" {
		t.Errorf("client token = %q, %v", tok, err)
	}
	if _, err := reg.Client(st.Servers[1], acc); err == nil {
		t.Error("Client() accepted an account of another server")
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
