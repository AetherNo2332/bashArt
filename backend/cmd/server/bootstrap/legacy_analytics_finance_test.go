package bootstrap

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestAdminReferencesIncludeExistingDisplayNameGroups(t *testing.T) {
	svc, db := newChannelModelTestService(t)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	channels := []model.ModelChannel{
		{ID: "one", Scope: model.ChannelScopeSystem, Enabled: true},
		{ID: "two", Scope: model.ChannelScopeSystem, Enabled: false},
	}
	if err := db.Create(&channels).Error; err != nil {
		t.Fatal(err)
	}
	items := []model.ChannelModel{
		{ID: "a", ChannelID: "one", ModelKey: "a", DisplayName: "Shared", Enabled: true},
		{ID: "b", ChannelID: "one", ModelKey: "b", DisplayName: "Shared", Enabled: false},
		{ID: "c", ChannelID: "two", ModelKey: "c", DisplayName: "Other", Enabled: false},
		{ID: "d", ChannelID: "two", ModelKey: "d"},
	}
	if err := db.Create(&items).Error; err != nil {
		t.Fatal(err)
	}
	result, err := svc.AdminReferences(&model.User{Role: model.UserRoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]int{}
	for _, channel := range result.Channels {
		for _, name := range channel.ModelDisplayNames {
			groups[name]++
		}
	}
	if len(groups) != 2 || groups["Shared"] != 1 || groups["Other"] != 1 {
		t.Fatalf("groups = %#v", groups)
	}
}
