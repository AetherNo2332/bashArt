// axis: mail.policy | root: T

// Package policy enforces the email-domain admission invariant: a recipient is
// allowed by exact domain or parent-domain suffix against the configured
// whitelist. Both sides are normalized before matching (lowercase, "@" removed,
// trailing dots removed, empty and duplicate entries dropped); an explicit
// empty whitelist means no restriction, and an unreadable source fails closed
// (never allow-all).
package policy

import (
	"context"
	"fmt"
	"strings"

	"bashart/backend/capability/mail/api"
)

// Deps is the policy invariant's dependency statement: the injected whitelist
// source (policysettings in assembly; mail never reads configuration itself).
type Deps struct {
	Whitelist func(ctx context.Context) ([]string, error)
}

// T is the policy facade. It holds no state beyond the immutable source.
type T struct {
	whitelist func(ctx context.Context) ([]string, error)
}

// New validates the whitelist source.
func New(deps Deps) (*T, error) {
	if deps.Whitelist == nil {
		return nil, fmt.Errorf("%w: policy.Deps.Whitelist is required", api.ErrInvalid)
	}
	return &T{whitelist: deps.Whitelist}, nil
}

// Allowed answers whether email may receive a message. A source error is
// api.ErrUnavailable (fail closed). A malformed address is not allowed.
func (t *T) Allowed(ctx context.Context, email string) (bool, error) {
	domains, err := t.whitelist(ctx)
	if err != nil {
		return false, fmt.Errorf("%w: email domain whitelist unavailable: %v", api.ErrUnavailable, err)
	}
	if len(domains) == 0 {
		return true, nil
	}
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return false, nil
	}
	domain := normalizeDomain(email[at+1:])
	if domain == "" {
		return false, nil
	}
	seen := make(map[string]bool, len(domains))
	for _, raw := range domains {
		allowed := normalizeDomain(raw)
		if allowed == "" || seen[allowed] {
			continue
		}
		seen[allowed] = true
		if domain == allowed || strings.HasSuffix(domain, "."+allowed) {
			return true, nil
		}
	}
	return false, nil
}

// normalizeDomain canonicalizes one domain entry before matching: trim spaces,
// lowercase, drop a leading "@" (an email-formatted entry), and strip trailing
// dots. It returns "" for an empty entry.
func normalizeDomain(raw string) string {
	d := strings.TrimSpace(strings.ToLower(raw))
	if at := strings.LastIndexByte(d, '@'); at >= 0 {
		d = d[at+1:]
	}
	d = strings.Trim(d, ".")
	return strings.TrimSpace(d)
}