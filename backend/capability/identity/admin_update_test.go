package identity

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/identity/api"
)

func adminUpdateString(value string) *string { return &value }
func adminUpdateBool(value bool) *bool       { return &value }

// TestAdminUpdate_PatchSemanticsKeepOmittedFieldsAndClearExplicitEmptyOnes pins
// the tri-state PATCH contract at the capability boundary: nil means unchanged,
// an explicit empty DisplayName / UserGroup clears the stored value, and Role /
// Status reject an explicit empty string.
func TestAdminUpdate_PatchSemanticsKeepOmittedFieldsAndClearExplicitEmptyOnes(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	backend.seedUser(api.User{ID: "admin-1", Username: "root", Email: "root@example.com", Role: roleAdmin, Status: statusActive})
	backend.seedUser(api.User{
		ID: "u1", Username: "alice", Email: "alice@example.com", DisplayName: "Alice",
		Role: roleUser, Status: statusActive, UserGroup: "vip", IsPromoter: true,
	})

	detail := func() api.AdminUserDetail {
		t.Helper()
		got, err := module.Detail(ctx, "u1")
		if err != nil {
			t.Fatalf("detail: %v", err)
		}
		return got
	}

	// Editing display_name alone must not clear the promoter flag or any other
	// directory field.
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{
		DisplayName: adminUpdateString("Renamed"),
	}); err != nil {
		t.Fatalf("display_name update: %v", err)
	}
	got := detail()
	if got.DisplayName != "Renamed" || !got.IsPromoter || got.UserGroup != "vip" || got.Role != roleUser || got.Status != statusActive {
		t.Fatalf("after display_name update = %+v", got.AdminUserSummary)
	}

	// A lone is_promoter:false flips the flag and leaves display_name alone.
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{
		IsPromoter: adminUpdateBool(false),
	}); err != nil {
		t.Fatalf("promoter update: %v", err)
	}
	got = detail()
	if got.DisplayName != "Renamed" || got.IsPromoter {
		t.Fatalf("after promoter update = %+v", got.AdminUserSummary)
	}

	// Explicit empty strings clear the clearable fields.
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{
		DisplayName: adminUpdateString(""),
		UserGroup:   adminUpdateString(""),
	}); err != nil {
		t.Fatalf("clear update: %v", err)
	}
	got = detail()
	if got.DisplayName != "" || got.UserGroup != "" {
		t.Fatalf("after clear = %+v", got.AdminUserSummary)
	}
	if got.Role != roleUser || got.Status != statusActive {
		t.Fatalf("clear changed non-clearable fields: %+v", got.AdminUserSummary)
	}

	// Explicit empty Role / Status are invalid, not "unchanged", and write nothing.
	for name, req := range map[string]api.AdminUserUpdateRequest{
		"empty role":   {Role: adminUpdateString("")},
		"blank role":   {Role: adminUpdateString("   ")},
		"unknown role": {Role: adminUpdateString("superuser")},
		"empty status": {Status: adminUpdateString("")},
		"bad status":   {Status: adminUpdateString("suspended")},
	} {
		if err := module.Update(ctx, "admin-1", "u1", req); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if got = detail(); got.Role != roleUser || got.Status != statusActive || got.DisplayName != "" || got.UserGroup != "" {
		t.Fatalf("rejected updates changed the account: %+v", got.AdminUserSummary)
	}

	// Valid explicit values still apply, including the stored "user" role and the
	// directory's "member" role (both exist in the account table).
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{
		Role: adminUpdateString(roleMember), Status: adminUpdateString(statusDisabled),
	}); err != nil {
		t.Fatalf("valid role/status update: %v", err)
	}
	if got = detail(); got.Role != roleMember || got.Status != statusDisabled {
		t.Fatalf("after role/status update = %+v", got.AdminUserSummary)
	}
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{
		Role: adminUpdateString(roleUser), Status: adminUpdateString(statusActive),
	}); err != nil {
		t.Fatalf("user role update: %v", err)
	}

	// A fully omitted PATCH is a no-op for every field.
	if err := module.Update(ctx, "admin-1", "u1", api.AdminUserUpdateRequest{}); err != nil {
		t.Fatalf("empty update: %v", err)
	}
	if got = detail(); got.Role != roleUser || got.Status != statusActive || got.DisplayName != "" || got.UserGroup != "" || got.IsPromoter {
		t.Fatalf("empty update changed the account: %+v", got.AdminUserSummary)
	}

	// Self-service directory edits (ruling U2): an account may change its own
	// display name, promoter flag and group; only disabling itself and dropping
	// its own admin role are refused.
	if err := module.Update(ctx, "u1", "u1", api.AdminUserUpdateRequest{
		DisplayName: adminUpdateString("Self"), IsPromoter: adminUpdateBool(true), UserGroup: adminUpdateString("vip"),
	}); err != nil {
		t.Fatalf("self directory update: %v", err)
	}
	got = detail()
	if got.DisplayName != "Self" || !got.IsPromoter || got.UserGroup != "vip" {
		t.Fatalf("self update = %+v", got.AdminUserSummary)
	}

	// The acting administrator may not disable their own account...
	if err := module.Update(ctx, "admin-1", "admin-1", api.AdminUserUpdateRequest{Status: adminUpdateString(statusDisabled)}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("self disable err = %v, want ErrDenied", err)
	}
	// ...and may not drop their own admin role (the last-admin protection fires
	// on top of the self-demote guard here).
	if err := module.Update(ctx, "admin-1", "admin-1", api.AdminUserUpdateRequest{Role: adminUpdateString(roleMember)}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("self demote err = %v, want ErrDenied", err)
	}
}

// TestAdminUpdate_LastAdministratorIsProtected pins ruling U2: the last active
// administrator cannot be demoted or disabled by another admin either; a second
// active admin leaves the first free to be demoted.
func TestAdminUpdate_LastAdministratorIsProtected(t *testing.T) {
	ctx := context.Background()
	module, backend := newModuleForTest(t)
	backend.seedUser(api.User{ID: "admin-1", Username: "root", Email: "root@example.com", Role: roleAdmin, Status: statusActive})
	backend.seedUser(api.User{ID: "admin-2", Username: "second", Email: "second@example.com", Role: roleAdmin, Status: statusActive})
	backend.seedUser(api.User{ID: "u1", Username: "alice", Email: "alice@example.com", Role: roleUser, Status: statusActive})

	// With two active admins, demoting one to member is allowed.
	if err := module.Update(ctx, "admin-1", "admin-2", api.AdminUserUpdateRequest{Role: adminUpdateString(roleMember)}); err != nil {
		t.Fatalf("demote second admin: %v", err)
	}
	// Now admin-1 is the last active admin: another admin cannot disable it.
	if err := module.Disable(ctx, "admin-2", "admin-1"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disable last admin err = %v, want ErrDenied", err)
	}
	// ...and cannot demote it either.
	if err := module.Update(ctx, "admin-2", "admin-1", api.AdminUserUpdateRequest{Role: adminUpdateString(roleUser)}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("demote last admin err = %v, want ErrDenied", err)
	}
}
