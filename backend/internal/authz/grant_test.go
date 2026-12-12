package authz

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

func TestValidateGrant(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	principal := identity.Principal{
		Actor: identity.ActorRef{Kind: identity.ActorUser, ID: "user-1"},
		Owner: identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-1"},
	}
	grant := validGrant(principal, testTarget(), now)
	if err := ValidateGrant(grant, now); err != nil {
		t.Fatalf("ValidateGrant(valid) error = %v", err)
	}
	expired := grant
	expired.ExpiresAt = now
	if err := ValidateGrant(expired, now); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("ValidateGrant(expired) error = %v, want ErrGrantExpired", err)
	}
	if err := ValidateGrant(identity.Grant{}, now); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("ValidateGrant(zero) error = %v, want ErrInvalidGrant", err)
	}
}

func TestValidateGrantEpoch(t *testing.T) {
	grant := identity.Grant{Epoch: 7}
	if err := ValidateGrantEpoch(grant, 7); err != nil {
		t.Fatalf("ValidateGrantEpoch(match) error = %v", err)
	}
	if err := ValidateGrantEpoch(grant, 8); !errors.Is(err, ErrGrantEpochMismatch) {
		t.Fatalf("ValidateGrantEpoch(mismatch) error = %v, want ErrGrantEpochMismatch", err)
	}
	if err := ValidateGrantEpoch(grant, 0); !errors.Is(err, ErrInvalidGrantEpoch) {
		t.Fatalf("ValidateGrantEpoch(zero expected) error = %v, want ErrInvalidGrantEpoch", err)
	}
	if err := ValidateGrantEpoch(identity.Grant{}, 7); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("ValidateGrantEpoch(zero grant) error = %v, want ErrInvalidGrant", err)
	}
}
