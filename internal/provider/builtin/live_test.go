package builtin

import (
	"context"
	"os"
	"testing"
)

// TestLiveDiscovery runs the real gh and glab CLIs. It only runs when
// GREENLIGHT_LIVE_AUTH=1, and it reports token lengths, never tokens.
func TestLiveDiscovery(t *testing.T) {
	if os.Getenv("GREENLIGHT_LIVE_AUTH") != "1" {
		t.Skip("set GREENLIGHT_LIVE_AUTH=1 to run against the real CLIs")
	}
	reg := New()
	got := reg.Discover(context.Background())
	n := 0
	for _, p := range got.Providers {
		for _, prob := range p.Problems {
			t.Logf("problem: %s %s %s %s: %s", prob.Provider, prob.Source, prob.Host, prob.Kind, prob.Message)
		}
		for _, s := range p.Servers {
			t.Logf("server %s from %v, API %s, GraphQL %s", s.Key(), s.Sources, s.APIBaseURL, s.GraphQLURL)
			for _, a := range s.Accounts {
				n++
				tok, err := reg.Token(context.Background(), a)
				if err != nil {
					t.Errorf("%s: %v", a.Key(), err)
					continue
				}
				t.Logf("%s active=%v token length %d", a.Key(), a.Active, len(tok))
			}
		}
	}
	if n == 0 {
		t.Fatal("no accounts found")
	}
}
