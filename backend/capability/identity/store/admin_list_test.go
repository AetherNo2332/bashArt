package store

// Real-database coverage of the administrator directory filters. Every case
// runs against the migrated in-memory SQLite schema through the real store, so
// the WHERE clause, placeholder order and bool codec are exercised end to end.

import (
	"context"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/identity/api"
)

// adminListUser is a directory fixture with a distinctive display name, role,
// group and promoter flag. The created stamps are distinct so the DESC ordering
// makes the pagination assertions deterministic.
func adminListUser(id, username, email, displayName, role, group string, promoter bool, created time.Time) api.User {
	user := sqliteUser(id, username, email)
	user.DisplayName = displayName
	user.Role = role
	user.UserGroup = group
	user.IsPromoter = promoter
	user.CreatedAt = created
	user.UpdatedAt = created
	return user
}

func seedAdminListUsers(t *testing.T, s *S) {
	t.Helper()
	ctx := context.Background()
	users := []api.User{
		adminListUser("u1", "alice", "alice@example.com", "Alice Wonderland", "user", "g1", false, sqliteNow.Add(1*time.Second)),
		adminListUser("u2", "bob", "bob@example.com", "Bob Builder", "member", "g1", true, sqliteNow.Add(2*time.Second)),
		adminListUser("u3", "carol", "carol@example.com", "Carol Promoter", "admin", "vip", true, sqliteNow.Add(3*time.Second)),
		adminListUser("u4", "dave", "dave@example.com", "Dave Member", "user", "vip", false, sqliteNow.Add(4*time.Second)),
		adminListUser("u5", "erin", "erin@example.com", "50% Partner", "user", "g1", false, sqliteNow.Add(5*time.Second)),
	}
	for _, user := range users {
		if err := s.Create(ctx, user); err != nil {
			t.Fatalf("create %s: %v", user.Username, err)
		}
	}
}

func adminListUsernames(page api.AdminUserPage) string {
	names := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		names = append(names, item.Username)
	}
	return strings.Join(names, ",")
}

func TestSQLite_AdminList_SearchMatchesDisplayName(t *testing.T) {
	s := sqliteStore(t)
	seedAdminListUsers(t, s)
	ctx := context.Background()

	page, err := s.List(ctx, api.AdminUserQuery{Search: "Wonderland"})
	if err != nil {
		t.Fatalf("list by display name: %v", err)
	}
	if page.Total != 1 || adminListUsernames(page) != "alice" {
		t.Fatalf("display_name search = total %d, names %q", page.Total, adminListUsernames(page))
	}

	// The escaped LIKE pattern must treat % as a literal: only the row carrying
	// a real percent sign matches, and the four arms stay in arg order.
	page, err = s.List(ctx, api.AdminUserQuery{Search: "%"})
	if err != nil {
		t.Fatalf("list by escaped percent: %v", err)
	}
	if page.Total != 1 || adminListUsernames(page) != "erin" {
		t.Fatalf("escaped search = total %d, names %q", page.Total, adminListUsernames(page))
	}
}

func TestSQLite_AdminList_PromoterFilter(t *testing.T) {
	s := sqliteStore(t)
	seedAdminListUsers(t, s)
	ctx := context.Background()

	yes := true
	page, err := s.List(ctx, api.AdminUserQuery{Promoter: &yes})
	if err != nil {
		t.Fatalf("list promoters: %v", err)
	}
	if page.Total != 2 || adminListUsernames(page) != "carol,bob" {
		t.Fatalf("promoter=true = total %d, names %q", page.Total, adminListUsernames(page))
	}

	no := false
	page, err = s.List(ctx, api.AdminUserQuery{Promoter: &no})
	if err != nil {
		t.Fatalf("list non-promoters: %v", err)
	}
	if page.Total != 3 || adminListUsernames(page) != "erin,dave,alice" {
		t.Fatalf("promoter=false = total %d, names %q", page.Total, adminListUsernames(page))
	}

	page, err = s.List(ctx, api.AdminUserQuery{})
	if err != nil {
		t.Fatalf("list without promoter filter: %v", err)
	}
	if page.Total != 5 {
		t.Fatalf("promoter=nil total = %d, want 5", page.Total)
	}
}

func TestSQLite_AdminList_RoleUserMatchesRegisteredUsers(t *testing.T) {
	s := sqliteStore(t)
	seedAdminListUsers(t, s)
	ctx := context.Background()

	page, err := s.List(ctx, api.AdminUserQuery{Role: "user"})
	if err != nil {
		t.Fatalf("list role=user: %v", err)
	}
	if page.Total != 3 || adminListUsernames(page) != "erin,dave,alice" {
		t.Fatalf("role=user = total %d, names %q", page.Total, adminListUsernames(page))
	}
}

func TestSQLite_AdminList_CombinedFiltersAndPaginationTotal(t *testing.T) {
	s := sqliteStore(t)
	seedAdminListUsers(t, s)
	ctx := context.Background()
	no := false
	yes := true

	// role + promoter + group + page size: the total is the filtered row count,
	// not the count of the current page.
	first, err := s.List(ctx, api.AdminUserQuery{Role: "user", Promoter: &no, Group: "g1", Page: 1, PageSize: 1})
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if first.Total != 2 || first.Page != 1 || first.PageSize != 1 || adminListUsernames(first) != "erin" {
		t.Fatalf("page 1 = total %d page %d size %d names %q", first.Total, first.Page, first.PageSize, adminListUsernames(first))
	}
	second, err := s.List(ctx, api.AdminUserQuery{Role: "user", Promoter: &no, Group: "g1", Page: 2, PageSize: 1})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if second.Total != 2 || second.Page != 2 || adminListUsernames(second) != "alice" {
		t.Fatalf("page 2 = total %d page %d names %q", second.Total, second.Page, adminListUsernames(second))
	}

	// display_name search stacks with the promoter flag (AND, not OR).
	page, err := s.List(ctx, api.AdminUserQuery{Search: "Bob", Promoter: &yes})
	if err != nil {
		t.Fatalf("list search + promoter: %v", err)
	}
	if page.Total != 1 || adminListUsernames(page) != "bob" {
		t.Fatalf("search+b promoter = total %d, names %q", page.Total, adminListUsernames(page))
	}

	page, err = s.List(ctx, api.AdminUserQuery{Search: "Wonderland", Role: "admin"})
	if err != nil {
		t.Fatalf("list contradictory filters: %v", err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("contradictory filters = total %d, items %d", page.Total, len(page.Items))
	}
}
