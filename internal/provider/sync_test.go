package provider

import (
	"context"
	"testing"
)

// A client's own WithTokenGuard joins the guard of a caller that groups
// several calls into one sync, so the caller sees the rejection.
func TestWithTokenGuardSharesAnExistingGuard(t *testing.T) {
	outer := WithTokenGuard(context.Background())
	inner := WithTokenGuard(outer)
	RejectToken(inner)
	if !TokenRejected(outer) {
		t.Fatal("the outer sync did not see the rejection")
	}
	if TokenRejected(WithTokenGuard(context.Background())) {
		t.Fatal("a new sync starts with a rejected token")
	}
}
