package skill

import (
	"context"
	"testing"

	"bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
)

func TestResolveProjectsCategoryID(t *testing.T) {
	fs := newFakeStore()
	f := newTestSkill(t, fs)
	admin := identity.Principal{UserID: "admin-1", Role: "admin"}
	user := identity.Principal{UserID: "u1", Role: "user"}

	categorized, err := f.Create(context.Background(), admin, api.CreateSkillInput{
		Name:       "Categorized Shot",
		Scope:      api.SkillScopeMarketplace,
		Status:     api.StatusPublished,
		CategoryID: "cat-camera",
		Files:      []api.SkillFileInput{{Path: "SKILL.md", Content: "Frame the shot."}},
	})
	if err != nil {
		t.Fatalf("create categorized: %v", err)
	}
	uncategorized, err := f.Create(context.Background(), admin, api.CreateSkillInput{
		Name:   "Uncategorized Shot",
		Scope:  api.SkillScopeMarketplace,
		Status: api.StatusPublished,
		Files:  []api.SkillFileInput{{Path: "SKILL.md", Content: "Keep it simple."}},
	})
	if err != nil {
		t.Fatalf("create uncategorized: %v", err)
	}
	fs.defaults = []api.AgentSkillDefault{
		{Scope: api.DefaultScopeGlobal, SkillID: categorized.ID, Enabled: true, SortOrder: 1},
		{Scope: api.DefaultScopeGlobal, SkillID: uncategorized.ID, Enabled: true, SortOrder: 2},
	}

	snap, err := f.Resolve(context.Background(), user, api.DefaultScopeGlobal)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("resolved %d items, want 2: %+v", len(snap.Items), snap.Items)
	}
	got := map[string]string{}
	for _, item := range snap.Items {
		got[item.SkillID] = item.CategoryID
	}
	if got[categorized.ID] != "cat-camera" {
		t.Fatalf("resolved category_id = %q, want cat-camera", got[categorized.ID])
	}
	if got[uncategorized.ID] != "" {
		t.Fatalf("uncategorized resolved category_id = %q, want empty", got[uncategorized.ID])
	}
}
