package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/singleflight"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// Registry holds the providers in a fixed order and knows which are
// enabled. Every provider is enabled until SetEnabled switches it off. It
// remembers what the last discovery of each provider found, merged across
// sources (see the package comment), so Token, Client and Server can find the
// right source and server from an account's provider, host and login alone.
// It is safe for concurrent use.
type Registry struct {
	providers []Provider

	mu       sync.RWMutex
	disabled map[domain.ProviderKind]bool
	// only, when set, is the allow-list from LimitTo: kinds outside it are
	// disabled whatever SetEnabled says.
	only  map[domain.ProviderKind]bool
	found map[domain.ProviderKind]*foundIndex
	deps  Deps

	// discovery lets concurrent lookups that miss share one rediscovery of
	// their provider.
	discovery singleflight.Group
}

// foundIndex is what the last discovery of one provider found.
type foundIndex struct {
	// servers by Server.Key.
	servers map[string]domain.Server
	// accounts by Account.Key.
	accounts map[string]accountEntry
}

// accountEntry is a merged account with the sources that know it, highest
// precedence first.
type accountEntry struct {
	acc     domain.Account
	sources []Source
}

// NewRegistry registers the providers in the given order, which is also the
// order of Discover's result. It fails on an invalid or duplicate provider
// kind, or a provider with two sources of the same kind. The clients get a
// Deps with http.DefaultClient, NoCache and the real clock until SetDeps
// replaces it.
func NewRegistry(providers ...Provider) (*Registry, error) {
	seen := map[domain.ProviderKind]bool{}
	for _, p := range providers {
		k := p.Kind()
		if !k.Valid() {
			return nil, fmt.Errorf("provider kind %q is not valid", k)
		}
		if seen[k] {
			return nil, fmt.Errorf("provider kind %q is registered twice", k)
		}
		seen[k] = true
		sources := map[domain.SourceKind]bool{}
		for _, s := range p.Sources() {
			if sources[s.Kind()] {
				return nil, fmt.Errorf("provider %q has two sources of kind %q", k, s.Kind())
			}
			sources[s.Kind()] = true
		}
	}
	return &Registry{
		providers: slices.Clone(providers),
		disabled:  map[domain.ProviderKind]bool{},
		found:     map[domain.ProviderKind]*foundIndex{},
		deps:      Deps{}.WithDefaults(),
	}, nil
}

// SetDeps replaces the dependencies passed to every client created from now
// on. Fields left zero take the defaults: http.DefaultClient, NoCache and
// the real clock.
func (r *Registry) SetDeps(d Deps) {
	d = d.WithDefaults()
	r.mu.Lock()
	r.deps = d
	r.mu.Unlock()
}

// SetEnabled sets which providers are enabled, for example from the app
// settings. A registered provider missing from enabled stays enabled; kinds
// that are not registered are ignored.
func (r *Registry) SetEnabled(enabled map[domain.ProviderKind]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.disabled = map[domain.ProviderKind]bool{}
	for k, on := range enabled {
		if !on {
			r.disabled[k] = true
		}
	}
}

// LimitTo restricts the registry to the given provider kinds for the rest of
// its life, on top of the switches from SetEnabled; an empty list lifts the
// limit. It serves GREENLIGHT_ENABLED_PROVIDERS, which keeps test runs off a
// forge without touching the stored switches. It returns the kinds that are
// not registered, so the caller can report them.
func (r *Registry) LimitTo(kinds []domain.ProviderKind) (unknown []domain.ProviderKind) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(kinds) == 0 {
		r.only = nil
		return nil
	}
	r.only = map[domain.ProviderKind]bool{}
	for _, k := range kinds {
		if _, ok := r.lookup(k); !ok {
			unknown = append(unknown, k)
			continue
		}
		r.only[k] = true
	}
	return unknown
}

// Enabled reports whether the provider of kind is registered and enabled.
func (r *Registry) Enabled(kind domain.ProviderKind) bool {
	if _, ok := r.lookup(kind); !ok {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.only != nil && !r.only[kind] {
		return false
	}
	return !r.disabled[kind]
}

// Providers returns every registered provider, enabled or not, in order.
func (r *Registry) Providers() []Provider { return slices.Clone(r.providers) }

// Provider returns the enabled provider of kind.
func (r *Registry) Provider(kind domain.ProviderKind) (Provider, error) {
	p, ok := r.lookup(kind)
	if !ok {
		return nil, fmt.Errorf("no provider %q is registered", kind)
	}
	if !r.Enabled(kind) {
		return nil, fmt.Errorf("the %s provider is turned off", p.Name())
	}
	return p, nil
}

func (r *Registry) lookup(kind domain.ProviderKind) (Provider, bool) {
	for _, p := range r.providers {
		if p.Kind() == kind {
			return p, true
		}
	}
	return nil, false
}

// Discover asks every source of every enabled provider, all at once, for
// its servers and accounts, and merges what several sources know about the
// same server or account. Disabled providers are listed with Enabled false
// and are not asked. It never fails as a whole: one provider's or source's
// problems never hide the others' servers. Every list in the result is
// non-nil, servers are sorted by host and accounts by login.
func (r *Registry) Discover(ctx context.Context) domain.Discovery {
	statuses := make([]domain.ProviderStatus, len(r.providers))
	var wg sync.WaitGroup
	for i, p := range r.providers {
		if !r.Enabled(p.Kind()) {
			statuses[i] = newStatus(p, false)
			continue
		}
		wg.Go(func() { statuses[i] = r.discoverProvider(ctx, p) })
	}
	wg.Wait()
	return domain.Discovery{Providers: statuses}
}

func newStatus(p Provider, enabled bool) domain.ProviderStatus {
	return domain.ProviderStatus{
		Kind:         p.Kind(),
		Name:         p.Name(),
		Enabled:      enabled,
		Capabilities: p.Capabilities(),
		Servers:      []domain.Server{},
		Problems:     []domain.Problem{},
	}
}

// rankSources orders sources by precedence: a manual source first, then the
// others in the provider's order.
func rankSources(sources []Source) []Source {
	ranked := slices.Clone(sources)
	slices.SortStableFunc(ranked, func(a, b Source) int {
		return cmp.Compare(rank(a.Kind()), rank(b.Kind()))
	})
	return ranked
}

func rank(k domain.SourceKind) int {
	if k == domain.SourceManual {
		return 0
	}
	return 1
}

func serverKey(kind domain.ProviderKind, host string) string {
	return domain.Server{Provider: kind, Host: host}.Key()
}

// discoverProvider asks every source of one provider and merges their
// servers and accounts by key, in source precedence order, so the first
// source to report a server or an account decides its fields. Unless ctx was
// cancelled, it then replaces what the registry remembers for the provider.
func (r *Registry) discoverProvider(ctx context.Context, p Provider) domain.ProviderStatus {
	type found struct {
		servers  []domain.Server
		problems []domain.Problem
	}
	sources := rankSources(p.Sources())
	results := make([]found, len(sources))
	var wg sync.WaitGroup
	for j, s := range sources {
		wg.Go(func() { results[j].servers, results[j].problems = s.Discover(ctx) })
	}
	wg.Wait()

	st := newStatus(p, true)
	servers := map[string]*domain.Server{}
	// accountSources holds indexes into sources, because Source values need
	// not be comparable.
	accountSources := map[string][]int{}
	var order []string
	for j, s := range sources {
		for _, in := range results[j].servers {
			k := serverKey(p.Kind(), in.Host)
			srv, ok := servers[k]
			if !ok {
				first := in
				srv = &first
				srv.Provider = p.Kind()
				if srv.Capabilities == (domain.Capabilities{}) {
					srv.Capabilities = p.Capabilities()
				}
				srv.Sources, srv.Accounts = nil, nil
				servers[k] = srv
				order = append(order, k)
			}
			srv.Sources = appendNew(srv.Sources, s.Kind())
			for _, a := range in.Accounts {
				a.Provider, a.Host = p.Kind(), srv.Host
				ak := a.Key()
				i := slices.IndexFunc(srv.Accounts, func(b domain.Account) bool { return b.Key() == ak })
				if i < 0 {
					a.Sources = nil
					srv.Accounts = append(srv.Accounts, a)
					i = len(srv.Accounts) - 1
				}
				srv.Accounts[i].Sources = appendNew(srv.Accounts[i].Sources, s.Kind())
				srv.Accounts[i].Active = srv.Accounts[i].Active || a.Active
				accountSources[ak] = appendNew(accountSources[ak], j)
			}
		}
		for _, prob := range results[j].problems {
			prob.Provider, prob.Source = p.Kind(), s.Kind()
			st.Problems = append(st.Problems, prob)
		}
	}

	idx := &foundIndex{servers: map[string]domain.Server{}, accounts: map[string]accountEntry{}}
	for _, k := range order {
		srv := *servers[k]
		slices.SortStableFunc(srv.Accounts, func(a, b domain.Account) int {
			return cmp.Compare(strings.ToLower(a.Login), strings.ToLower(b.Login))
		})
		if srv.Accounts == nil {
			srv.Accounts = []domain.Account{}
		}
		for _, a := range srv.Accounts {
			e := accountEntry{acc: a}
			for _, j := range accountSources[a.Key()] {
				e.sources = append(e.sources, sources[j])
			}
			idx.accounts[a.Key()] = e
		}
		idx.servers[k] = srv
		st.Servers = append(st.Servers, srv)
	}
	slices.SortStableFunc(st.Servers, func(a, b domain.Server) int {
		return cmp.Compare(strings.ToLower(a.Host), strings.ToLower(b.Host))
	})

	if ctx.Err() == nil {
		r.mu.Lock()
		r.found[p.Kind()] = idx
		r.mu.Unlock()
	}
	return st
}

func appendNew[T comparable](list []T, v T) []T {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// known looks an account and its server up in what the last discovery found.
func (r *Registry) known(kind domain.ProviderKind, acc domain.Account) (accountEntry, domain.Server, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	idx := r.found[kind]
	if idx == nil {
		return accountEntry{}, domain.Server{}, false
	}
	e, ok := idx.accounts[acc.Key()]
	if !ok || len(e.sources) == 0 {
		return accountEntry{}, domain.Server{}, false
	}
	return e, idx.servers[serverKey(kind, acc.Host)], true
}

// knownServer looks a server up in what the last discovery found.
func (r *Registry) knownServer(kind domain.ProviderKind, host string) (domain.Server, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if idx := r.found[kind]; idx != nil {
		srv, ok := idx.servers[serverKey(kind, host)]
		return srv, ok
	}
	return domain.Server{}, false
}

// rediscover runs one discovery of the provider for every concurrent caller
// that missed. The shared discovery does not end when one caller gives up
// (each CLI call has its own timeout); each caller waits on its own context.
func (r *Registry) rediscover(ctx context.Context, p Provider) error {
	ch := r.discovery.DoChan(string(p.Kind()), func() (any, error) {
		r.discoverProvider(context.WithoutCancel(ctx), p)
		return nil, nil
	})
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// resolve finds the enabled provider, the merged account and its server for
// an account given by provider, host and login. When the last discovery did
// not find the account, it discovers the provider again once.
func (r *Registry) resolve(ctx context.Context, acc domain.Account) (Provider, accountEntry, domain.Server, error) {
	p, err := r.Provider(acc.Provider)
	if err != nil {
		return nil, accountEntry{}, domain.Server{}, err
	}
	if e, srv, ok := r.known(p.Kind(), acc); ok {
		return p, e, srv, nil
	}
	if err := r.rediscover(ctx, p); err != nil {
		return nil, accountEntry{}, domain.Server{}, fmt.Errorf("looking up the account %s: %w", acc.Key(), err)
	}
	if e, srv, ok := r.known(p.Kind(), acc); ok {
		return p, e, srv, nil
	}
	return nil, accountEntry{}, domain.Server{}, fmt.Errorf("no source of the %s provider knows the account %s", p.Name(), acc.Key())
}

// Token returns the account's token from the highest-precedence source that
// knows it. Only the account's provider, host and login are used.
func (r *Registry) Token(ctx context.Context, acc domain.Account) (string, error) {
	_, e, _, err := r.resolve(ctx, acc)
	if err != nil {
		return "", err
	}
	return e.sources[0].Token(ctx, e.acc)
}

// Forget drops the account's cached token, for example after the API
// rejected it. It never runs a discovery: an account the registry does not
// know has no cached token.
func (r *Registry) Forget(acc domain.Account) {
	if !r.Enabled(acc.Provider) {
		return
	}
	if e, _, ok := r.known(acc.Provider, acc); ok {
		e.sources[0].Forget(e.acc)
	}
}

// Server returns the merged server of a provider on host, as the last
// discovery found it (discovering the provider again if it did not), for
// example for its capabilities.
func (r *Registry) Server(ctx context.Context, kind domain.ProviderKind, host string) (domain.Server, error) {
	p, err := r.Provider(kind)
	if err != nil {
		return domain.Server{}, err
	}
	if srv, ok := r.knownServer(kind, host); ok {
		return srv, nil
	}
	if err := r.rediscover(ctx, p); err != nil {
		return domain.Server{}, fmt.Errorf("looking up the server %s: %w", serverKey(kind, host), err)
	}
	if srv, ok := r.knownServer(kind, host); ok {
		return srv, nil
	}
	return domain.Server{}, fmt.Errorf("no source of the %s provider knows the server %s", p.Name(), host)
}

// Client returns the API client for an account, given by provider, host and
// login (for example rebuilt with RepoRef.AccountRef). The client gets the
// account's server, a token source that always asks the registry (so it
// follows the highest-precedence source) and the registry's Deps.
func (r *Registry) Client(ctx context.Context, acc domain.Account) (Client, error) {
	p, e, srv, err := r.resolve(ctx, acc)
	if err != nil {
		return nil, err
	}
	r.mu.RLock()
	deps := r.deps
	r.mu.RUnlock()
	return p.Client(srv, e.acc, accountTokens{r: r, acc: e.acc}, deps)
}

// accountTokens is the TokenSource the registry hands to a client.
type accountTokens struct {
	r   *Registry
	acc domain.Account
}

func (t accountTokens) Token(ctx context.Context) (string, error) { return t.r.Token(ctx, t.acc) }
func (t accountTokens) Forget()                                   { t.r.Forget(t.acc) }
