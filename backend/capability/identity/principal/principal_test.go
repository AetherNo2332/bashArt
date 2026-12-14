package principal

import (
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

func fixedFactory(t *testing.T) *Factory {
	t.Helper()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	f, err := New(Deps{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return f
}

func TestNew_RejectsLifetimeAboveCap(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing clock accepted: %v", err)
	}
	if _, err := New(Deps{Now: time.Now}); err != nil {
		t.Fatalf("zero TTL should default: %v", err)
	}
	if _, err := New(Deps{Now: time.Now, TTL: defaultTTL + time.Second}); err == nil {
		t.Fatal("over-long TTL accepted")
	}
}

func TestForUser_CapsCapabilitiesByRole(t *testing.T) {
	f := fixedFactory(t)
	admin, err := f.ForUser(api.User{ID: "u1", Role: "admin", Status: "active"})
	if err != nil {
		t.Fatalf("admin: %v", err)
	}
	if admin.OwnerKind != OwnerKind || admin.Actor != actorUser {
		t.Fatalf("admin principal = %+v", admin)
	}
	if len(admin.Capabilities) != 4 || admin.Capabilities[3] != CapAdmin {
		t.Fatalf("admin caps = %v", admin.Capabilities)
	}
	if admin.ExpiresAt.Sub(admin.IssuedAt) != defaultTTL {
		t.Fatalf("ttl = %s", admin.ExpiresAt.Sub(admin.IssuedAt))
	}

	user, err := f.ForUser(api.User{ID: "u2", Role: "user", Status: "active"})
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	if len(user.Capabilities) != 2 || user.Capabilities[1] != CapWrite {
		t.Fatalf("user caps = %v", user.Capabilities)
	}
}

func TestForUser_RejectsSuspendedAccount(t *testing.T) {
	f := fixedFactory(t)
	_, err := f.ForUser(api.User{ID: "u1", Role: "admin", Status: "suspended"})
	if !errors.Is(err, api.ErrDenied) {
		t.Fatalf("want ErrDenied, got %v", err)
	}
}

func TestForWorker_NeverEscalatesToManage(t *testing.T) {
	f := fixedFactory(t)
	p, err := f.ForWorker(api.User{ID: "u1", Role: "admin", Status: "active"})
	if err != nil {
		t.Fatalf("worker: %v", err)
	}
	if p.Actor != actorWorker {
		t.Fatalf("actor = %q", p.Actor)
	}
	for _, c := range p.Capabilities {
		if c == CapManage || c == CapAdmin {
			t.Fatalf("worker gained %q", c)
		}
	}
}

func TestForSystem_IsNotAUserOwner(t *testing.T) {
	f := fixedFactory(t)
	p, err := f.ForSystem("sweeper")
	if err != nil {
		t.Fatalf("system: %v", err)
	}
	if p.OwnerKind == OwnerKind {
		t.Fatal("system principal claims the user owner kind")
	}
	if p.Actor != actorSystem || p.UserID != "sweeper" {
		t.Fatalf("system principal = %+v", p)
	}
}
