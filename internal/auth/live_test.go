package auth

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
	d := New()
	got := d.Accounts(context.Background())
	for _, p := range got.Problems {
		t.Logf("problem: %s %s %s: %s", p.Provider, p.Host, p.Kind, p.Message)
	}
	if len(got.Accounts) == 0 {
		t.Fatal("no accounts found")
	}
	for _, a := range got.Accounts {
		tok, err := d.Token(context.Background(), a)
		if err != nil {
			t.Errorf("%s: %v", a.Key(), err)
			continue
		}
		t.Logf("%s active=%v token length %d", a.Key(), a.Active, len(tok))
	}
}
