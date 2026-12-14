package credentials

import (
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/identity/api"
	"golang.org/x/crypto/bcrypt"
)

func newPolicy(t *testing.T) *T {
	t.Helper()
	p, err := New(Deps{Cost: bcrypt.MinCost})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return p
}

func TestNew_RejectsImpossibleBcryptCost(t *testing.T) {
	if _, err := New(Deps{Cost: bcrypt.MaxCost + 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cost above max accepted: %v", err)
	}
	if _, err := New(Deps{Cost: bcrypt.MinCost - 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("cost below min accepted: %v", err)
	}
	if _, err := New(Deps{}); err != nil {
		t.Fatalf("default cost: %v", err)
	}
}

func TestHash_RejectsOverlongUTF8Password(t *testing.T) {
	p := newPolicy(t)
	over := strings.Repeat("\u5bc6", 23) + "abcd" // 73 UTF-8 bytes, 27 runes
	if len(over) != 73 {
		t.Fatalf("sample = %d bytes", len(over))
	}
	if _, err := p.Hash(over); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("Hash accepted a 73-byte password: %v", err)
	}
	at := strings.Repeat("\u5bc6", 24) // 72 UTF-8 bytes
	hash, err := p.Hash(at)
	if err != nil {
		t.Fatalf("Hash rejected a 72-byte password: %v", err)
	}
	if err := p.Verify(hash, at); err != nil {
		t.Fatalf("verify 72-byte password: %v", err)
	}
}

func TestValidate_RegistrationAndChangeShareTheSameRule(t *testing.T) {
	p := newPolicy(t)
	over := strings.Repeat("\u5bc6", 23) + "abcd"
	if err := p.Validate("alice_1", over); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("Validate accepted a 73-byte password: %v", err)
	}
	if err := p.Validate("alice_1", strings.Repeat("\u5bc6", 24)); err != nil {
		t.Fatalf("Validate rejected a 72-byte password: %v", err)
	}
	if err := p.Validate("al ice", "correct-horse"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("Validate accepted an invalid username: %v", err)
	}
}

func TestVerify_IsUniformForBadHashAndBadPassword(t *testing.T) {
	p := newPolicy(t)
	hash, err := p.Hash("correct-horse")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if err := p.Verify(hash, "wrong-horse"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("wrong password = %v", err)
	}
	if err := p.Verify("", "correct-horse"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("empty hash = %v", err)
	}
	if err := p.Verify("not-a-bcrypt-hash", "correct-horse"); !errors.Is(err, api.ErrUnauthenticated) {
		t.Fatalf("garbage hash = %v", err)
	}
}
