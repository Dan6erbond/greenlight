package main

import (
	"context"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AccountService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/accountservice.ts.
// It lists the providers, the servers they reach and the accounts on them.
// Tokens never leave Go.
type AccountService struct {
	providers *provider.Registry
}

// NewAccountService creates the bound account service over the app's
// provider registry. Which providers are enabled comes from the settings:
// the settings service applies the stored switches to the registry.
func NewAccountService(providers *provider.Registry) *AccountService {
	return &AccountService{providers: providers}
}

// ListProviders returns every provider with the servers and accounts its
// sources found (for the built-in providers, the logins of the gh and glab
// CLIs), plus the problems that kept others from being listed (a missing
// CLI, a failed login, a CLI error), so the start screen can show both. It
// never fails as a whole: one broken login or CLI does not hide the rest.
//
// Wails passes the call's context, which is cancelled when the frontend
// cancels the call (TanStack Query does so when the query is aborted) or the
// calling window closes; it is not cancelled when the app shuts down. The
// frontend does not pass it as an argument.
func (s *AccountService) ListProviders(ctx context.Context) domain.Discovery {
	res := s.providers.Discover(ctx)
	// A cancelled call (the frontend aborted the query, for example when
	// React mounts the start screen twice in development) only produces
	// "cancelled" problems that nobody sees, so they are not logged.
	if app := application.Get(); app != nil && ctx.Err() == nil {
		for _, p := range res.Providers {
			for _, prob := range p.Problems {
				app.Logger.Warn("provider discovery", "provider", prob.Provider, "source", prob.Source,
					"host", prob.Host, "kind", prob.Kind, "message", prob.Message)
			}
		}
	}
	return res
}
