package store

// Real-database coverage of the administrator directory read projections: the
// primary (oldest) federated binding on each summary row, group-code counts,
// BatchByIDs and SearchIDs. Every case runs against the migrated in-memory SQLite
// schema through the real store, so the column list, placeholder order and JOIN
// lookup are exercised end to end.

import (
	"context"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

func projectionUser(id, username, email, group string, created time.Time) api.User {
	user := sqliteUser(id, username, email)
	user.UserGroup = group
	user.CreatedAt = created
	user.UpdatedAt = created
	return user
}

func projectionBinding(id, userID, provider, subject string, created time.Time) api.Identity {
	return api.Identity{
		ID: id, UserID: userID, Provider: provider, Subject: subject,
		CreatedAt: created, UpdatedAt: created,
	}
}

// TestSQLite_AdminSummary_ProviderIsOldestBinding pins the primary-binding rule:
// the summary Provider is the first binding by created_at (then id), never a
// later-bound one; an account without a binding gets an empty Provider.
func TestSQLite_AdminSummary_ProviderIsOldestBinding(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	base := sqliteNow
	users := []api.User{
		projectionUser("u1", "alice", "alice@example.com", "g1", base.Add(1*time.Second)),
		projectionUser("u2", "bob", "bob@example.com", "g1", base.Add(2*time.Second)),
		projectionUser("u3", "carol", "carol@example.com", "g2", base.Add(3*time.Second)),
	}
	for _, user := range users {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("create %s: %v", user.ID, err)
		}
	}
	// u1 binds linuxdo first, oidc later: the oldest binding wins.
	bindings := []api.Identity{
		projectionBinding("i1", "u1", "linuxdo", "sub-l-1", base),
		projectionBinding("i2", "u1", "oidc", "sub-o-1", base.Add(10*time.Second)),
		projectionBinding("i3", "u2", "oidc", "sub-o-2", base),
	}
	for _, binding := range bindings {
		if err := s.Upsert(ctx, binding); err != nil {
			t.Fatalf("upsert binding %s: %v", binding.ID, err)
		}
	}

	byID, err := s.BatchByIDs(ctx, []string{"u1", "u2", "u3"})
	if err != nil {
		t.Fatalf("batch by ids: %v", err)
	}
	providerOf := map[string]string{}
	fields := map[string]api.AdminUserSummary{}
	for _, item := range byID {
		providerOf[item.UserID] = item.Provider
		fields[item.UserID] = item
	}
	if providerOf["u1"] != "linuxdo" {
		t.Fatalf("u1 provider = %q, want oldest binding %q", providerOf["u1"], "linuxdo")
	}
	if providerOf["u2"] != "oidc" {
		t.Fatalf("u2 provider = %q, want %q", providerOf["u2"], "oidc")
	}
	if providerOf["u3"] != "" {
		t.Fatalf("u3 provider = %q, want empty (no binding)", providerOf["u3"])
	}
	// The plain List projection carries the same primary provider.
	page, err := s.List(ctx, api.AdminUserQuery{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, item := range page.Items {
		if item.Provider != providerOf[item.UserID] {
			t.Fatalf("list provider for %s = %q, want batch value %q", item.UserID, item.Provider, providerOf[item.UserID])
		}
	}
	// Column round-trip on the summary row: the stored directory fields survive.
	if u1 := fields["u1"]; u1.Username != "alice" || u1.Email != "alice@example.com" ||
		u1.UserGroup != "g1" || u1.Status != "active" {
		t.Fatalf("u1 summary columns = %+v", u1)
	}
}

// TestSQLite_CountUsersByGroupCode pins the group-code read: counts only accounts
// holding that exact group; an empty / unknown code returns 0.
func TestSQLite_CountUsersByGroupCode(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	users := []api.User{
		projectionUser("u1", "alice", "alice@example.com", "g1", sqliteNow.Add(1*time.Second)),
		projectionUser("u2", "bob", "bob@example.com", "g1", sqliteNow.Add(2*time.Second)),
		projectionUser("u3", "carol", "carol@example.com", "g2", sqliteNow.Add(3*time.Second)),
		projectionUser("u4", "dave", "dave@example.com", "default", sqliteNow.Add(4*time.Second)),
	}
	for _, user := range users {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("create %s: %v", user.ID, err)
		}
	}
	for code, want := range map[string]int{"g1": 2, "g2": 1, "default": 1, "missing": 0, "": 0} {
		got, err := s.CountUsersByGroupCode(ctx, code)
		if err != nil {
			t.Fatalf("count group %q: %v", code, err)
		}
		if got != want {
			t.Fatalf("CountUsersByGroupCode(%q) = %d, want %d", code, got, want)
		}
	}
}

// TestSQLite_BatchByIDsDeduplicatesOmitsUnknownAndProjectsFields pins the batch
// read: duplicate ids collapse, unknown ids vanish, and every summary field is
// read back from the stored row.
func TestSQLite_BatchByIDsDeduplicatesOmitsUnknownAndProjectsFields(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	users := []api.User{
		projectionUser("u1", "alice", "alice@example.com", "g1", sqliteNow.Add(1*time.Second)),
		projectionUser("u2", "bob", "bob@example.com", "g2", sqliteNow.Add(2*time.Second)),
	}
	for _, user := range users {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("create %s: %v", user.ID, err)
		}
	}
	got, err := s.BatchByIDs(ctx, []string{"u1", "u2", "ghost", "u1", ""})
	if err != nil {
		t.Fatalf("batch by ids: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("batch returned %d rows, want 2 (dedup, omit unknown/empty): %+v", len(got), got)
	}
	byID := map[string]api.AdminUserSummary{}
	for _, item := range got {
		byID[item.UserID] = item
	}
	if byID["u1"].Username != "alice" || byID["u1"].Email != "alice@example.com" || byID["u1"].UserGroup != "g1" {
		t.Fatalf("u1 summary = %+v", byID["u1"])
	}
	if byID["u2"].Username != "bob" || byID["u2"].Email != "bob@example.com" || byID["u2"].UserGroup != "g2" {
		t.Fatalf("u2 summary = %+v", byID["u2"])
	}
	if _, ok := byID["ghost"]; ok {
		t.Fatal("unknown id was projected")
	}

	empty, err := s.BatchByIDs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch = %v, %v", empty, err)
	}
}

// TestSQLite_SearchIDsMatchesDirectoryColumnsAndHonoursLimit pins the search-id
// read: it matches username, email, phone or display_name, respects the limit,
// and returns nothing for a blank term.
func TestSQLite_SearchIDsMatchesDirectoryColumnsAndHonoursLimit(t *testing.T) {
	s := sqliteStore(t)
	ctx := context.Background()
	withPhone := projectionUser("u1", "alice", "alice@example.com", "g1", sqliteNow.Add(1*time.Second))
	withPhone.Phone = "+8613800138000"
	withPhone.DisplayName = "Alice Wonderland"
	withDisplay := projectionUser("u2", "bob", "bob@example.com", "g2", sqliteNow.Add(2*time.Second))
	withDisplay.DisplayName = "Bob Builder"
	for _, user := range []api.User{withPhone, withDisplay} {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("create %s: %v", user.ID, err)
		}
	}

	for term, want := range map[string][]string{
		"alice":      {"u1"},
		"bob@":       {"u2"},
		"Wonderland": {"u1"},
		"13800138000": {"u1"},
	} {
		got, err := s.SearchIDs(ctx, term, 10)
		if err != nil {
			t.Fatalf("search %q: %v", term, err)
		}
		if len(got) != len(want) || got[0] != want[0] {
			t.Fatalf("SearchIDs(%q) = %v, want %v", term, got, want)
		}
	}

	// The limit bounds the result; a blank term returns nothing.
	if ids, err := s.SearchIDs(ctx, "a", 1); err != nil || len(ids) != 1 {
		t.Fatalf("limit=1 search = %v, %v", ids, err)
	}
	if ids, err := s.SearchIDs(ctx, "   ", 10); err != nil || len(ids) != 0 {
		t.Fatalf("blank search = %v, %v", ids, err)
	}
}
