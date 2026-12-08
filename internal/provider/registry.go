package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// Registry holds the providers in a fixed order and knows which are
// enabled. Every provider is enabled until SetEnabled switches it off. It is
// safe for concurrent use.
type Registry struct {
	providers []Provider

	mu       sync.RWMutex
	disabled map[domain.ProviderKind]bool
}

// NewRegistry registers the providers in the given order, which is also the
// order of Discover's result. It fails on an invalid or duplicate provider
// kind, or a provider with two sources of the same kind.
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
	return &Registry{providers: slices.Clone(providers), disabled: map[domain.ProviderKind]bool{}}, nil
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

// Enabled reports whether the provider of kind is registered and enabled.
func (r *Registry) Enabled(kind domain.ProviderKind) bool {
	if _, ok := r.lookup(kind); !ok {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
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
// its servers and accounts. Disabled providers are listed with Enabled false
// and are not asked. It never fails as a whole: one provider's or source's
// problems never hide the others' servers. Every list in the result is
// non-nil, servers are sorted by host and then source, and accounts by login.
func (r *Registry) Discover(ctx context.Context) domain.Discovery {
	type found struct {
		servers  []domain.Server
		problems []domain.Problem
	}
	statuses := make([]domain.ProviderStatus, len(r.providers))
	results := make([][]found, len(r.providers))
	var wg sync.WaitGroup
	for i, p := range r.providers {
		statuses[i] = domain.ProviderStatus{
			Kind:         p.Kind(),
			Name:         p.Name(),
			Enabled:      r.Enabled(p.Kind()),
			Capabilities: p.Capabilities(),
			Servers:      []domain.Server{},
			Problems:     []domain.Problem{},
		}
		if !statuses[i].Enabled {
			continue
		}
		sources := p.Sources()
		results[i] = make([]found, len(sources))
		for j, s := range sources {
			wg.Go(func() { results[i][j].servers, results[i][j].problems = s.Discover(ctx) })
		}
	}
	wg.Wait()

	for i, p := range r.providers {
		st := &statuses[i]
		for j, s := range p.Sources() {
			if j >= len(results[i]) {
				break
			}
			for _, srv := range results[i][j].servers {
				st.Servers = append(st.Servers, normalizeServer(srv, p.Kind(), s.Kind()))
			}
			for _, prob := range results[i][j].problems {
				prob.Provider, prob.Source = p.Kind(), s.Kind()
				st.Problems = append(st.Problems, prob)
			}
		}
		slices.SortStableFunc(st.Servers, func(a, b domain.Server) int {
			return cmp.Or(
				cmp.Compare(strings.ToLower(a.Host), strings.ToLower(b.Host)),
				cmp.Compare(a.Source, b.Source),
			)
		})
	}
	return domain.Discovery{Providers: statuses}
}

// normalizeServer stamps the provider and source on a server and its
// accounts, and sorts the accounts by login.
func normalizeServer(s domain.Server, p domain.ProviderKind, src domain.SourceKind) domain.Server {
	s.Provider, s.Source = p, src
	accs := make([]domain.Account, 0, len(s.Accounts))
	for _, a := range s.Accounts {
		a.Provider, a.Source, a.Host = p, src, s.Host
		accs = append(accs, a)
	}
	slices.SortStableFunc(accs, func(a, b domain.Account) int {
		return cmp.Compare(strings.ToLower(a.Login), strings.ToLower(b.Login))
	})
	s.Accounts = accs
	return s
}

// source finds the source an account came from, if its provider is enabled.
func (r *Registry) source(acc domain.Account) (Source, error) {
	p, err := r.Provider(acc.Provider)
	if err != nil {
		return nil, err
	}
	for _, s := range p.Sources() {
		if s.Kind() == acc.Source {
			return s, nil
		}
	}
	return nil, fmt.Errorf("the %s provider has no source %q", p.Name(), acc.Source)
}

// Token returns the account's token from the source it came from.
func (r *Registry) Token(ctx context.Context, acc domain.Account) (string, error) {
	s, err := r.source(acc)
	if err != nil {
		return "", err
	}
	return s.Token(ctx, acc)
}

// Forget drops the account's cached token, for example after the API
// rejected it.
func (r *Registry) Forget(acc domain.Account) {
	if s, err := r.source(acc); err == nil {
		s.Forget(acc)
	}
}

// Client returns the API client for an account on a server, with the token
// fetched through the registry.
func (r *Registry) Client(server domain.Server, acc domain.Account) (Client, error) {
	p, err := r.Provider(acc.Provider)
	if err != nil {
		return nil, err
	}
	if server.Provider != acc.Provider || !strings.EqualFold(server.Host, acc.Host) {
		return nil, fmt.Errorf("account %s does not belong to server %s", acc.Key(), server.Key())
	}
	return p.Client(server, acc, func(ctx context.Context) (string, error) { return r.Token(ctx, acc) })
}
