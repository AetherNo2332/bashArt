package internal

import (
	"testing"

	"bashart/backend/capability/identity/api"
)

func TestCapabilities_UnknownRoleNeverEscalates(t *testing.T) {
	cases := []struct {
		role string
		want int
		top  api.Capability
	}{
		{"admin", 4, "admin"},
		{"user", 2, "write"},
		{"", 2, "write"},
		{"billing", 1, "read"},
		{"ADMIN", 1, "read"},
		{"root", 1, "read"},
	}
	for _, tc := range cases {
		got := Capabilities(tc.role)
		if len(got) != tc.want {
			t.Fatalf("role %q: got %v, want %d entries", tc.role, got, tc.want)
		}
		if got[len(got)-1] != tc.top {
			t.Fatalf("role %q: top capability %q, want %q", tc.role, got[len(got)-1], tc.top)
		}
	}
}

func TestCapabilities_WorkerAndSystemAreCapped(t *testing.T) {
	for _, caps := range [][]api.Capability{WorkerCapabilities(), SystemCapabilities()} {
		for _, cap := range caps {
			if cap == "manage" || cap == "admin" {
				t.Fatalf("capability %q leaked into a non-user actor", cap)
			}
		}
	}
}

func TestActiveAccount_RejectsNonActive(t *testing.T) {
	if err := ActiveAccount(api.User{ID: "u1", Status: "active"}); err != nil {
		t.Fatalf("active account rejected: %v", err)
	}
	for _, status := range []string{"suspended", "banned", ""} {
		if err := ActiveAccount(api.User{ID: "u1", Status: status}); err == nil {
			t.Fatalf("status %q accepted", status)
		}
	}
	if err := ActiveAccount(api.User{Status: "active"}); err == nil {
		t.Fatal("account without id accepted")
	}
}
