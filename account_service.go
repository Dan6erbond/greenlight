package main

import (
	"context"

	"github.com/Dan6erbond/greenlight/internal/auth"
	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// AccountService is bound to the frontend; its exported methods become
// TypeScript functions in frontend/bindings/github.com/Dan6erbond/greenlight/accountservice.ts.
type AccountService struct {
	auth *auth.Discoverer
}

// NewAccountService creates the bound account service.
func NewAccountService() *AccountService {
	return &AccountService{auth: auth.New()}
}

// ListAccounts returns every account gh and glab are logged in to, plus the
// problems that kept others from being listed (a missing CLI, a failed login,
// a CLI error), so the start screen can show both. It never fails as a whole:
// one broken login or CLI does not hide the rest.
//
// Wails passes the call's context, which is cancelled when the frontend
// cancels the call (TanStack Query does so when the query is aborted) or the
// calling window closes; it is not cancelled when the app shuts down. The
// frontend does not pass it as an argument.
func (s *AccountService) ListAccounts(ctx context.Context) domain.AccountDiscovery {
	res := s.auth.Accounts(ctx)
	if app := application.Get(); app != nil {
		for _, p := range res.Problems {
			app.Logger.Warn("account discovery", "provider", p.Provider, "kind", p.Kind, "message", p.Message)
		}
	}
	return res
}
