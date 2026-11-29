package main

import (
	"context"
	"testing"
)

// An account that signed in but never registered: claiming registers it (terms only) and claims again.
func TestClaimRegistersWhenNeeded(t *testing.T) {
	s, _ := setup(t)
	f := &fakeLinks{unregistered: true}
	s.Set(setLinkAppKey, "osk_x")
	host, err := ClaimLink(context.Background(), s, f, "test-greenleaf")
	if err != nil || host != "test-greenleaf.ownshopai.store" || f.registered != 1 || f.claimed != 2 {
		t.Fatalf("%q %v registered=%d claimed=%d", host, err, f.registered, f.claimed)
	}
}
