// Package internal holds the pure authorization rules of scopeauthz. No ports, no
// clock of its own: the caller passes the decision time in.
package internal

import (
	"fmt"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/principal"
)

// StatusActive is the only account status that may carry authority.
const StatusActive = "active"

// Config is the frozen authorization configuration.
type Config struct {
	Kinds     []string
	MaxOwners int
	TTL       time.Duration
	Now       time.Time
}

// Decide applies every fail-closed rule of the authorization decision.
func Decide(p api.Principal, request api.AccessRequest, cfg Config) error {
	if err := checkPrincipal(p, cfg); err != nil {
		return err
	}
	if err := checkCapability(p, request.Capability); err != nil {
		return err
	}
	if !registered(request.Kind, cfg.Kinds) {
		return fmt.Errorf("%w: target kind %q is not registered", api.ErrDenied, request.Kind)
	}
	return checkOwners(p, request.Owners, cfg.MaxOwners)
}

func checkPrincipal(p api.Principal, cfg Config) error {
	if p.UserID == "" {
		return fmt.Errorf("%w: principal has no user id", api.ErrDenied)
	}
	if p.OwnerKind != principal.OwnerKind {
		return fmt.Errorf("%w: owner kind %q is not registered", api.ErrDenied, p.OwnerKind)
	}
	if !registeredActor(p.Actor) {
		return fmt.Errorf("%w: actor kind %q is not registered", api.ErrDenied, p.Actor)
	}
	if p.Status != StatusActive {
		return fmt.Errorf("%w: account status %q", api.ErrDenied, p.Status)
	}
	if len(p.Capabilities) == 0 {
		return fmt.Errorf("%w: principal carries no capability", api.ErrDenied)
	}
	if p.IssuedAt.IsZero() || p.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: principal has no bounded lifetime", api.ErrDenied)
	}
	if !cfg.Now.Before(p.ExpiresAt) {
		return fmt.Errorf("%w: principal expired", api.ErrDenied)
	}
	if p.ExpiresAt.Sub(p.IssuedAt) > cfg.TTL {
		return fmt.Errorf("%w: principal lifetime exceeds %s", api.ErrDenied, cfg.TTL)
	}
	return nil
}

func checkCapability(p api.Principal, requested api.Capability) error {
	want := rank(requested)
	if want == 0 {
		return fmt.Errorf("%w: capability %q is unknown", api.ErrDenied, requested)
	}
	ceiling := 0
	for _, cap := range p.Capabilities {
		if r := rank(cap); r > ceiling {
			ceiling = r
		}
	}
	if ceiling == 0 {
		return fmt.Errorf("%w: principal carries no known capability", api.ErrDenied)
	}
	if want > ceiling {
		return fmt.Errorf("%w: capability %q exceeds the ceiling", api.ErrDenied, requested)
	}
	return nil
}

func checkOwners(p api.Principal, owners []string, maxOwners int) error {
	if len(owners) == 0 {
		return fmt.Errorf("%w: access request names no owner", api.ErrDenied)
	}
	if len(owners) > maxOwners {
		return fmt.Errorf("%w: %d owners exceeds the %d cap", api.ErrDenied, len(owners), maxOwners)
	}
	seen := map[string]bool{}
	for _, owner := range owners {
		if owner == "" {
			return fmt.Errorf("%w: empty owner reference", api.ErrDenied)
		}
		if owner != p.UserID {
			return fmt.Errorf("%w: cross-owner target", api.ErrDenied)
		}
		if seen[owner] {
			continue
		}
		seen[owner] = true
	}
	return nil
}

func registered(kind string, kinds []string) bool {
	if kind == "" {
		return false
	}
	for _, allowed := range kinds {
		if kind == allowed {
			return true
		}
	}
	return false
}

// registeredActor is the closed actor-kind set this rule accepts. The set is
// declared here, not imported from the minter: an actor kind that principal
// starts minting must be registered in the authorization rule before it can
// authorize anything (fail-closed by construction).
func registeredActor(actor string) bool {
	switch actor {
	case "user", "agent", "worker", "system":
		return true
	}
	return false
}

// rank orders the capability ladder; 0 means "not a capability at all".
func rank(cap api.Capability) int {
	switch cap {
	case principal.CapRead:
		return 1
	case principal.CapWrite:
		return 2
	case principal.CapManage:
		return 3
	case principal.CapAdmin:
		return 4
	}
	return 0
}

// Rank is exported for the table-driven tests and for callers that need to show
// an ordering without re-implementing the ladder.
func Rank(cap api.Capability) int { return rank(cap) }
