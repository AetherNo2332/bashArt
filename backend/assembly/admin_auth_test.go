package assembly

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
)

func TestIsAdminPrincipal(t *testing.T) {
	cases := []struct {
		name      string
		principal identityapi.Principal
		want      bool
	}{
		{"admin role", identityapi.Principal{UserID: "u1", Role: "admin"}, true},
		{"admin capability", identityapi.Principal{
			UserID: "u2", Role: "user",
			Capabilities: []identityapi.Capability{"read", "write", "admin"},
		}, true},
		{"plain user", identityapi.Principal{
			UserID: "u3", Role: "user",
			Capabilities: []identityapi.Capability{"read", "write"},
		}, false},
		{"missing account id", identityapi.Principal{Role: "admin"}, false},
	}
	for _, tc := range cases {
		if got := isAdminPrincipal(tc.principal); got != tc.want {
			t.Errorf("%s: isAdminPrincipal = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAdminActor_NilModuleFailsClosed(t *testing.T) {
	authorize := adminActor(nil)
	req := httptest.NewRequest(http.MethodGet, "/admin/audit", nil)
	actor, err := authorize(context.Background(), req)
	if err == nil || actor != "" {
		t.Fatalf("nil identity module: actor=%q err=%v, want refusal", actor, err)
	}
}
