package authz

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
)

var _ PrincipalFactory = (*Factory)(nil)

func validUserFacts() UserFacts {
	return UserFacts{ID: "user-1", Role: AccountRoleUser, Status: AccountStatusActive}
}

func validAgentFacts(now time.Time) AgentFacts {
	return AgentFacts{
		WorkerID:     "worker-1",
		OwnerID:      "user-1",
		UserID:       "user-1",
		RunID:        "run-1",
		Epoch:        7,
		ExpiresAt:    now.Add(time.Minute),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
}

func TestFactoryUserMintsPrincipal(t *testing.T) {
	factory := NewFactory()
	principal, err := factory.User(validUserFacts())
	if err != nil {
		t.Fatalf("User() error = %v", err)
	}
	if principal.ID != "user-1" || principal.OwnerID != "user-1" {
		t.Fatalf("legacy aliases = %q/%q, want user-1/user-1", principal.ID, principal.OwnerID)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorUser, ID: "user-1"}) {
		t.Fatalf("actor = %#v", principal.Actor)
	}
	if principal.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-1"}) {
		t.Fatalf("owner = %#v", principal.Owner)
	}
	if principal.Subject() != "user:user-1" {
		t.Fatalf("subject = %q, want user:user-1", principal.Subject())
	}
	if !principal.HasCapability(identity.CapabilityRead) || !principal.HasCapability(identity.CapabilityWrite) {
		t.Fatalf("capabilities = %#v, want read/write", principal.Capabilities)
	}
	if principal.HasCapability(identity.CapabilityAdmin) {
		t.Fatal("ordinary user received admin capability")
	}
	if principal.HasScope("canvas.read") {
		t.Fatal("factory synthesized legacy scopes")
	}
}

func TestFactoryUserAdminAndCapabilityTrim(t *testing.T) {
	factory := NewFactory()
	admin, err := factory.User(UserFacts{ID: "admin-1", Role: AccountRoleAdmin, Status: AccountStatusActive})
	if err != nil {
		t.Fatalf("User(admin) error = %v", err)
	}
	if !admin.HasCapability(identity.CapabilityAdmin) {
		t.Fatal("admin principal lost admin capability")
	}

	trimmed, err := factory.User(UserFacts{
		ID:           "user-1",
		Role:         AccountRoleUser,
		Status:       AccountStatusActive,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityAdmin),
	})
	if err != nil {
		t.Fatalf("User(trim) error = %v", err)
	}
	if !trimmed.HasCapability(identity.CapabilityRead) || trimmed.HasCapability(identity.CapabilityAdmin) {
		t.Fatalf("trimmed capabilities = %#v", trimmed.Capabilities)
	}

	_, err = factory.User(UserFacts{
		ID:           "user-1",
		Role:         AccountRoleUser,
		Status:       AccountStatusActive,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityAdmin),
	})
	if !errors.Is(err, ErrCapabilityNotAllowed) {
		t.Fatalf("User(disallowed) error = %v, want ErrCapabilityNotAllowed", err)
	}
}

func TestFactoryUserFailClosed(t *testing.T) {
	factory := NewFactory()
	for name, facts := range map[string]UserFacts{
		"empty id":     {Role: AccountRoleUser, Status: AccountStatusActive},
		"empty role":   {ID: "user-1", Status: AccountStatusActive},
		"unknown role": {ID: "user-1", Role: "owner", Status: AccountStatusActive},
	} {
		if _, err := factory.User(facts); !errors.Is(err, ErrInvalidUserFacts) {
			t.Fatalf("%s error = %v, want ErrInvalidUserFacts", name, err)
		}
	}
	emptyStatus := validUserFacts()
	emptyStatus.Status = ""
	if _, err := factory.User(emptyStatus); !errors.Is(err, ErrAccountNotActive) {
		t.Fatalf("empty status error = %v, want ErrAccountNotActive", err)
	}
	disabled := validUserFacts()
	disabled.Status = AccountStatusDisabled
	if _, err := factory.User(disabled); !errors.Is(err, ErrAccountNotActive) {
		t.Fatalf("disabled error = %v, want ErrAccountNotActive", err)
	}
	var nilFactory *Factory
	if _, err := nilFactory.User(validUserFacts()); !errors.Is(err, ErrFactoryUnavailable) {
		t.Fatalf("nil factory error = %v, want ErrFactoryUnavailable", err)
	}
}

func TestFactoryAgentMintsPrincipal(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	factory := NewFactory()
	factory.now = func() time.Time { return now }
	principal, err := factory.Agent(validAgentFacts(now))
	if err != nil {
		t.Fatalf("Agent() error = %v", err)
	}
	if principal.ID != "agent:run-1" || principal.OwnerID != "user-1" {
		t.Fatalf("legacy aliases = %q/%q, want agent:run-1/user-1", principal.ID, principal.OwnerID)
	}
	if principal.Actor != (identity.ActorRef{Kind: identity.ActorAgent, ID: "run-1"}) {
		t.Fatalf("actor = %#v", principal.Actor)
	}
	if principal.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-1"}) {
		t.Fatalf("owner = %#v", principal.Owner)
	}
	if principal.Subject() != "agent:run-1" {
		t.Fatalf("subject = %q, want agent:run-1", principal.Subject())
	}
	if !principal.HasCapability(identity.CapabilityRead) {
		t.Fatal("agent lost read capability")
	}
}

func TestFactoryAgentFailClosed(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	factory := NewFactory()
	factory.now = func() time.Time { return now }
	for name, mutate := range map[string]func(*AgentFacts){
		"empty worker": func(facts *AgentFacts) { facts.WorkerID = "" },
		"empty owner":  func(facts *AgentFacts) { facts.OwnerID = "" },
		"empty user":   func(facts *AgentFacts) { facts.UserID = "" },
		"empty run":    func(facts *AgentFacts) { facts.RunID = "" },
		"zero epoch":   func(facts *AgentFacts) { facts.Epoch = 0 },
		"zero expiry":  func(facts *AgentFacts) { facts.ExpiresAt = time.Time{} },
		"empty caps":   func(facts *AgentFacts) { facts.Capabilities = nil },
	} {
		facts := validAgentFacts(now)
		mutate(&facts)
		_, err := factory.Agent(facts)
		if name == "zero expiry" {
			if !errors.Is(err, ErrGrantExpired) {
				t.Fatalf("%s error = %v, want ErrGrantExpired", name, err)
			}
			continue
		}
		if !errors.Is(err, ErrInvalidAgentFacts) && !errors.Is(err, ErrInvalidCapability) {
			t.Fatalf("%s error = %v, want invalid agent facts/capability", name, err)
		}
	}
	expired := validAgentFacts(now)
	expired.ExpiresAt = now
	if _, err := factory.Agent(expired); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expired error = %v, want ErrGrantExpired", err)
	}
	escalated := validAgentFacts(now)
	escalated.Capabilities = identity.NewCapabilitySet(identity.CapabilityAdmin)
	if _, err := factory.Agent(escalated); !errors.Is(err, ErrCapabilityNotAllowed) {
		t.Fatalf("escalated error = %v, want ErrCapabilityNotAllowed", err)
	}
	var nilFactory *Factory
	if _, err := nilFactory.Agent(validAgentFacts(now)); !errors.Is(err, ErrFactoryUnavailable) {
		t.Fatalf("nil factory error = %v, want ErrFactoryUnavailable", err)
	}
}
