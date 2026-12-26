package skill

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
)

func TestAuthorNames_ListBatchesUniqueOwners(t *testing.T) {
	fs := newFakeStore()
	dir := &stubAuthorDirectory{names: map[string]string{"u1": "Alice", "u2": "Bob"}}
	f := newTestSkill(t, fs, withDirectory(dir))
	ctx := context.Background()
	u1 := identity.Principal{UserID: "u1", Role: "user"}
	u2 := identity.Principal{UserID: "u2", Role: "user"}
	viewer := identity.Principal{UserID: "u3", Role: "user"}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}

	first, err := f.Create(ctx, u1, api.CreateSkillInput{Name: "First"})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := f.Create(ctx, u1, api.CreateSkillInput{Name: "Second"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	third, err := f.Create(ctx, u2, api.CreateSkillInput{Name: "Third"})
	if err != nil {
		t.Fatalf("create third: %v", err)
	}

	dir.reset()
	page, err := f.List(ctx, viewer, api.ListSkillsQuery{Scope: api.QueryScopeMarketplace})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Items) != 3 {
		t.Fatalf("listed %d skills, want 3", len(page.Items))
	}
	if dir.calls != 1 {
		t.Fatalf("directory calls = %d, want 1", dir.calls)
	}
	if len(dir.requested) != 1 || !reflect.DeepEqual(sortedCopy(dir.requested[0]), []string{"u1", "u2"}) {
		t.Fatalf("directory requested ids = %v, want unique [u1 u2]", dir.requested)
	}
	wantNames := map[string]string{first.ID: "Alice", second.ID: "Alice", third.ID: "Bob"}
	for _, item := range page.Items {
		if item.AuthorName != wantNames[item.ID] {
			t.Fatalf("list author_name for %s = %q, want %q", item.ID, item.AuthorName, wantNames[item.ID])
		}
	}

	dir.reset()
	adminPage, err := f.AdminList(ctx, admin, api.AdminSkillQuery{})
	if err != nil {
		t.Fatalf("admin list: %v", err)
	}
	if len(adminPage.Items) != 3 {
		t.Fatalf("admin listed %d skills, want 3", len(adminPage.Items))
	}
	if dir.calls != 1 {
		t.Fatalf("admin directory calls = %d, want 1", dir.calls)
	}
	if len(dir.requested) != 1 || !reflect.DeepEqual(sortedCopy(dir.requested[0]), []string{"u1", "u2"}) {
		t.Fatalf("admin directory requested ids = %v, want unique [u1 u2]", dir.requested)
	}
	for _, item := range adminPage.Items {
		if item.AuthorName != wantNames[item.ID] {
			t.Fatalf("admin list author_name for %s = %q, want %q", item.ID, item.AuthorName, wantNames[item.ID])
		}
	}
}

func TestAuthorNames_ProjectedOnDetailCreateUpdateAndStatus(t *testing.T) {
	fs := newFakeStore()
	dir := &stubAuthorDirectory{names: map[string]string{"u1": "Alice"}}
	f := newTestSkill(t, fs, withDirectory(dir))
	ctx := context.Background()
	u1 := identity.Principal{UserID: "u1", Role: "user"}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}

	created, err := f.Create(ctx, u1, api.CreateSkillInput{Name: "Mine"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.AuthorName != "Alice" || dir.calls != 1 || len(dir.requested) != 1 || !reflect.DeepEqual(dir.requested[0], []string{"u1"}) {
		t.Fatalf("create author_name = %q calls=%d requested=%v", created.AuthorName, dir.calls, dir.requested)
	}

	dir.reset()
	got, err := f.Get(ctx, u1, created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("get author_name = %q calls=%d", got.AuthorName, dir.calls)
	}

	dir.reset()
	adminGot, err := f.AdminGet(ctx, admin, created.ID)
	if err != nil {
		t.Fatalf("admin get: %v", err)
	}
	if adminGot.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("admin get author_name = %q calls=%d", adminGot.AuthorName, dir.calls)
	}

	dir.reset()
	updated, err := f.Update(ctx, u1, created.ID, api.UpdateSkillInput{Name: stringPtr("Mine Renamed")})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("update author_name = %q calls=%d", updated.AuthorName, dir.calls)
	}

	dir.reset()
	adminUpdated, err := f.AdminUpdate(ctx, admin, created.ID, api.UpdateSkillInput{Summary: stringPtr("Reviewed")})
	if err != nil {
		t.Fatalf("admin update: %v", err)
	}
	if adminUpdated.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("admin update author_name = %q calls=%d", adminUpdated.AuthorName, dir.calls)
	}

	dir.reset()
	ownerStatus, err := f.UpdateMyStatus(ctx, u1, created.ID, api.UpdateSkillStatusInput{Status: api.StatusPublished})
	if err != nil {
		t.Fatalf("owner status: %v", err)
	}
	if ownerStatus.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("owner status author_name = %q calls=%d", ownerStatus.AuthorName, dir.calls)
	}

	dir.reset()
	adminStatus, err := f.AdminUpdateStatus(ctx, admin, created.ID, api.UpdateSkillStatusInput{Status: api.StatusDisabled})
	if err != nil {
		t.Fatalf("admin status: %v", err)
	}
	if adminStatus.AuthorName != "Alice" || dir.calls != 1 {
		t.Fatalf("admin status author_name = %q calls=%d", adminStatus.AuthorName, dir.calls)
	}
}

func TestAuthorNames_PartialAndFailedLookupsDegrade(t *testing.T) {
	fs := newFakeStore()
	dir := &stubAuthorDirectory{
		names: map[string]string{"u1": "Alice"},
		err:   errors.New("directory unavailable"),
	}
	f := newTestSkill(t, fs, withDirectory(dir))
	ctx := context.Background()
	u1 := identity.Principal{UserID: "u1", Role: "user"}
	u2 := identity.Principal{UserID: "u2", Role: "user"}
	viewer := identity.Principal{UserID: "viewer", Role: "user"}

	first, err := f.Create(ctx, u1, api.CreateSkillInput{Name: "First"})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}
	second, err := f.Create(ctx, u2, api.CreateSkillInput{Name: "Second"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	page, err := f.List(ctx, viewer, api.ListSkillsQuery{Scope: api.QueryScopeMarketplace})
	if err != nil {
		t.Fatalf("list must not fail on directory error: %v", err)
	}
	byID := map[string]api.SkillSummary{}
	for _, item := range page.Items {
		byID[item.ID] = item
	}
	if byID[first.ID].AuthorName != "Alice" {
		t.Fatalf("partial name for %s = %q, want Alice", first.ID, byID[first.ID].AuthorName)
	}
	if byID[second.ID].AuthorName != "" {
		t.Fatalf("missing name for %s = %q, want empty", second.ID, byID[second.ID].AuthorName)
	}

	detail, err := f.Get(ctx, u2, second.ID)
	if err != nil {
		t.Fatalf("detail must not fail on directory error: %v", err)
	}
	if detail.AuthorName != "" {
		t.Fatalf("detail author_name = %q, want empty", detail.AuthorName)
	}

	// A directory returning no map at all also degrades to empty names.
	dir.names = nil
	dir.err = nil
	page, err = f.List(ctx, viewer, api.ListSkillsQuery{Scope: api.QueryScopeMarketplace})
	if err != nil {
		t.Fatalf("list with empty directory map: %v", err)
	}
	for _, item := range page.Items {
		if item.AuthorName != "" {
			t.Fatalf("author_name = %q, want empty when directory has no names", item.AuthorName)
		}
	}
}

func TestAuthorNames_NilDirectoryKeepsCatalogReadsWorking(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	ctx := context.Background()
	u1 := identity.Principal{UserID: "u1", Role: "user"}
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}

	created, err := f.Create(ctx, u1, api.CreateSkillInput{Name: "No Directory"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.AuthorName != "" {
		t.Fatalf("create author_name = %q, want empty", created.AuthorName)
	}

	page, err := f.List(ctx, u1, api.ListSkillsQuery{Scope: api.QueryScopeCreated})
	if err != nil || len(page.Items) != 1 || page.Items[0].AuthorName != "" {
		t.Fatalf("list = %+v err=%v, want one item without author_name", page, err)
	}
	detail, err := f.Get(ctx, u1, created.ID)
	if err != nil || detail.AuthorName != "" {
		t.Fatalf("get = %+v err=%v, want no author_name", detail, err)
	}
	adminPage, err := f.AdminList(ctx, admin, api.AdminSkillQuery{})
	if err != nil || len(adminPage.Items) != 1 || adminPage.Items[0].AuthorName != "" {
		t.Fatalf("admin list = %+v err=%v, want one item without author_name", adminPage, err)
	}
}

func TestAuthorNames_NeverEchoesOwnerIDOrSendsEmptyOwners(t *testing.T) {
	fs := newFakeStore()
	ownerUUID := "11111111-1111-1111-1111-111111111111"
	dir := &stubAuthorDirectory{names: map[string]string{
		ownerUUID: ownerUUID,
		"u2":      "   ",
		"u3":      "Carol",
	}}
	f := newTestSkill(t, fs, withDirectory(dir))
	ctx := context.Background()
	owner := identity.Principal{UserID: ownerUUID, Role: "user"}
	u2 := identity.Principal{UserID: "u2", Role: "user"}
	u3 := identity.Principal{UserID: "u3", Role: "user"}
	viewer := identity.Principal{UserID: "viewer", Role: "user"}

	first, err := f.Create(ctx, owner, api.CreateSkillInput{Name: "UUID Owner"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.Create(ctx, u2, api.CreateSkillInput{Name: "Blank Name"})
	if err != nil {
		t.Fatal(err)
	}
	third, err := f.Create(ctx, u3, api.CreateSkillInput{Name: "Named"})
	if err != nil {
		t.Fatal(err)
	}
	// A stored summary without an owner must not reach the directory.
	fs.skills["ghost"] = api.SkillSummary{ID: "ghost", Scope: api.SkillScopeUser, Status: api.StatusDraft, Revision: 1}

	dir.reset()
	page, err := f.List(ctx, viewer, api.ListSkillsQuery{Scope: api.QueryScopeMarketplace})
	if err != nil {
		t.Fatal(err)
	}
	if dir.calls != 1 {
		t.Fatalf("directory calls = %d, want 1", dir.calls)
	}
	wantIDs := sortedCopy([]string{ownerUUID, "u2", "u3"})
	if len(dir.requested) != 1 || !reflect.DeepEqual(sortedCopy(dir.requested[0]), wantIDs) {
		t.Fatalf("directory requested ids = %v, want %v (no empty owners)", dir.requested, wantIDs)
	}
	names := map[string]string{}
	for _, item := range page.Items {
		names[item.ID] = item.AuthorName
	}
	if names[first.ID] != "" {
		t.Fatalf("owner UUID leaked as author_name: %q", names[first.ID])
	}
	if names[second.ID] != "" {
		t.Fatalf("blank display name projected: %q", names[second.ID])
	}
	if names[third.ID] != "Carol" {
		t.Fatalf("author_name for %s = %q, want Carol", third.ID, names[third.ID])
	}
	if names["ghost"] != "" {
		t.Fatalf("ownerless skill author_name = %q, want empty", names["ghost"])
	}
}
