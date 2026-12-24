package policy

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/mail/api"
)

func newPolicy(t *testing.T, domains []string, err error) *T {
	t.Helper()
	p, newErr := New(Deps{Whitelist: func(context.Context) ([]string, error) {
		return domains, err
	}})
	if newErr != nil {
		t.Fatalf("new: %v", newErr)
	}
	return p
}

func TestAllowed_EmptyWhitelistMeansNoRestriction(t *testing.T) {
	allowed, err := newPolicy(t, nil, nil).Allowed(context.Background(), "anyone@anywhere.example")
	if err != nil || !allowed {
		t.Fatalf("allowed = %v, %v; want true", allowed, err)
	}
}

func TestAllowed_MatchesExactDomainAndParentSuffix(t *testing.T) {
	p := newPolicy(t, []string{" Example.com ", "", "corp.example"}, nil)
	cases := []struct {
		email string
		want  bool
	}{
		{"alice@example.com", true},
		{"alice@EXAMPLE.COM", true},
		{"alice@mail.example.com", true},
		{"alice@corp.example", true},
		{"alice@deep.mail.example.com", true},
		{"alice@notexample.com", false},
		{"alice@example.com.evil.test", false},
		{"not-an-email", false},
		{"alice@", false},
	}
	for _, tc := range cases {
		allowed, err := p.Allowed(context.Background(), tc.email)
		if err != nil || allowed != tc.want {
			t.Errorf("Allowed(%q) = %v, %v; want %v", tc.email, allowed, err, tc.want)
		}
	}
}

func TestAllowed_NormalizesWhitelistAndAddress(t *testing.T) {
	// Entries are normalized before matching: lowercase, "@" removed, trailing
	// dots removed, whitespace trimmed, duplicates and empties dropped.
	p := newPolicy(t, []string{" @EXAMPLE.COM. ", "example.com", "", "  ", "mail.example.com."}, nil)
	cases := []struct {
		email string
		want  bool
	}{
		// Exact match against a normalized entry.
		{"alice@example.com", true},
		{"alice@EXAMPLE.COM", true},
		{"alice@example.com.", true},
		{"alice@EXAMPLE.COM.", true},
		// Parent-domain suffix against a normalized entry.
		{"alice@mail.example.com", true},
		{"alice@Mail.Example.COM", true},
		{"alice@deep.mail.example.com", true},
		// Near-match domains are still rejected.
		{"alice@notexample.com", false},
		{"alice@example.com.evil.test", false},
	}
	for _, tc := range cases {
		allowed, err := p.Allowed(context.Background(), tc.email)
		if err != nil || allowed != tc.want {
			t.Errorf("Allowed(%q) = %v, %v; want %v", tc.email, allowed, err, tc.want)
		}
	}
}

func TestAllowed_SourceFailureFailsClosed(t *testing.T) {
	p := newPolicy(t, nil, errors.New("settings down"))
	allowed, err := p.Allowed(context.Background(), "alice@example.com")
	if allowed {
		t.Fatal("policy allow-listed an address while its source failed")
	}
	if !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("error = %v, want api.ErrUnavailable", err)
	}
}

func TestNew_RequiresTheWhitelistSource(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing whitelist accepted: %v", err)
	}
}