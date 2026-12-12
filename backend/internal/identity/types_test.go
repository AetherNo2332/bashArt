package identity

import (
	"testing"
	"time"
)

func TestOwnerScopeValid(t *testing.T) {
	if !(OwnerScope{Kind: OwnerUser, ID: "user-1"}).Valid() {
		t.Fatal("valid owner scope rejected")
	}
	for name, scope := range map[string]OwnerScope{
		"empty":        {},
		"missing id":   {Kind: OwnerUser},
		"missing kind": {ID: "user-1"},
		"blank kind":   {Kind: " ", ID: "user-1"},
		"blank id":     {Kind: OwnerUser, ID: " "},
	} {
		if scope.Valid() {
			t.Fatalf("%s owner scope accepted", name)
		}
	}
}

func TestCapabilitySet(t *testing.T) {
	set := NewCapabilitySet(CapabilityRead, CapabilityRead, "", CapabilityWrite)
	if len(set) != 2 {
		t.Fatalf("de-duplicated set length = %d, want 2", len(set))
	}
	if !set.Has(CapabilityRead) || !set.Has(CapabilityWrite) || set.Has(CapabilityAdmin) {
		t.Fatalf("unexpected membership for %#v", set)
	}
	if !set.Valid() {
		t.Fatal("non-empty capability set reported invalid")
	}
	if (CapabilitySet{}).Valid() {
		t.Fatal("empty capability set reported valid")
	}
	if (CapabilitySet{CapabilityRead, ""}).Valid() {
		t.Fatal("capability set with blank entry reported valid")
	}
}

func TestCapabilitySetIntersect(t *testing.T) {
	set := CapabilitySet{CapabilityRead, CapabilityAdmin, CapabilityRead}
	trimmed := set.Intersect(NewCapabilitySet(CapabilityRead, CapabilityWrite))
	if len(trimmed) != 1 || trimmed[0] != CapabilityRead {
		t.Fatalf("intersection = %#v, want [read]", trimmed)
	}
	if trimmed := (CapabilitySet{}).Intersect(set); !trimmed.Empty() {
		t.Fatalf("empty intersection = %#v, want empty", trimmed)
	}
	clone := set.Clone()
	clone[0] = CapabilityWrite
	if set[0] != CapabilityRead {
		t.Fatal("Clone aliased the original set")
	}
}

func TestActorRefString(t *testing.T) {
	actor := ActorRef{Kind: ActorUser, ID: "user-1"}
	if got := actor.String(); got != "user:user-1" {
		t.Fatalf("actor string = %q, want user:user-1", got)
	}
	if (ActorRef{}).String() != "" {
		t.Fatal("empty actor returned a subject")
	}
	if (ActorRef{Kind: ActorUser}).Valid() {
		t.Fatal("actor without ID reported valid")
	}
}

func TestGrantValidAt(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	grant := Grant{
		ID:           "grant-1",
		Subject:      "user:user-1",
		Owner:        OwnerScope{Kind: OwnerUser, ID: "user-1"},
		Target:       ResourceRef{Kind: "canvas", ID: "canvas-1"},
		Capabilities: NewCapabilitySet(CapabilityRead),
		Epoch:        3,
		ExpiresAt:    now.Add(time.Minute),
	}
	if !grant.ValidAt(now) {
		t.Fatal("valid grant rejected")
	}
	if grant.ValidAt(now.Add(time.Minute)) {
		t.Fatal("grant accepted at its expiry instant")
	}
	for name, invalid := range map[string]Grant{
		"zero":            {},
		"missing id":      {Subject: grant.Subject, Owner: grant.Owner, Target: grant.Target, Capabilities: grant.Capabilities, Epoch: 1, ExpiresAt: grant.ExpiresAt},
		"missing subject": {ID: "grant-1", Owner: grant.Owner, Target: grant.Target, Capabilities: grant.Capabilities, Epoch: 1, ExpiresAt: grant.ExpiresAt},
		"missing owner":   {ID: "grant-1", Subject: grant.Subject, Target: grant.Target, Capabilities: grant.Capabilities, Epoch: 1, ExpiresAt: grant.ExpiresAt},
		"missing target":  {ID: "grant-1", Subject: grant.Subject, Owner: grant.Owner, Capabilities: grant.Capabilities, Epoch: 1, ExpiresAt: grant.ExpiresAt},
		"empty caps":      {ID: "grant-1", Subject: grant.Subject, Owner: grant.Owner, Target: grant.Target, Epoch: 1, ExpiresAt: grant.ExpiresAt},
		"zero epoch":      {ID: "grant-1", Subject: grant.Subject, Owner: grant.Owner, Target: grant.Target, Capabilities: grant.Capabilities, ExpiresAt: grant.ExpiresAt},
		"zero expiry":     {ID: "grant-1", Subject: grant.Subject, Owner: grant.Owner, Target: grant.Target, Capabilities: grant.Capabilities, Epoch: 1},
	} {
		if invalid.ValidAt(now) {
			t.Fatalf("%s grant accepted", name)
		}
	}
}

func TestPrincipalSubjectAndCapability(t *testing.T) {
	legacy := Principal{ID: "user-1"}
	if legacy.Subject() != "user-1" {
		t.Fatalf("legacy subject = %q, want user-1", legacy.Subject())
	}
	minted := Principal{
		ID:           "user-1",
		Actor:        ActorRef{Kind: ActorUser, ID: "user-1"},
		Capabilities: NewCapabilitySet(CapabilityRead),
	}
	if minted.Subject() != "user:user-1" {
		t.Fatalf("minted subject = %q, want user:user-1", minted.Subject())
	}
	if !minted.HasCapability(CapabilityRead) || minted.HasCapability(CapabilityWrite) {
		t.Fatal("capability snapshot mismatch")
	}
	if (Principal{Scopes: []string{"read"}}).HasCapability(CapabilityRead) {
		t.Fatal("legacy scopes leaked into capability checks")
	}
}
