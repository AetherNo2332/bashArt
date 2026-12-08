package prompts

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPromptCustomizationCompilationUsesOwnerAndReset(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.PromptTemplate{}, &model.UserPromptCustomization{}); err != nil {
		t.Fatal(err)
	}
	catalog := New(repository.New(db), nil)
	if err := catalog.EnsureDefaultPromptTemplates(); err != nil {
		t.Fatal(err)
	}
	owner := &model.User{ID: "owner"}
	custom, err := catalog.UpdateUserPromptCustomization(owner, OperationSkillDraft, UserPromptCustomizationRequest{Mode: "append", Content: "OWNER_ONLY_REQUIREMENT"})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := catalog.CompilePrompt(owner.ID, OperationSkillDraft, map[string]string{"用户想法": "a skill"})
	if err != nil || !strings.Contains(compiled.Content, custom.Content) || compiled.CustomizationID != custom.ID || compiled.TemplateID == "" {
		t.Fatalf("owner compilation=%+v err=%v", compiled, err)
	}
	other, err := catalog.CompilePrompt("other", OperationSkillDraft, nil)
	if err != nil || strings.Contains(other.Content, custom.Content) || other.CustomizationID != "" {
		t.Fatalf("other compilation=%+v err=%v", other, err)
	}
	if err := catalog.ResetUserPromptCustomization(&model.User{ID: "other"}, OperationSkillDraft); err != nil {
		t.Fatal(err)
	}
	compiled, err = catalog.CompilePrompt(owner.ID, OperationSkillDraft, nil)
	if err != nil || compiled.CustomizationID != custom.ID {
		t.Fatalf("other reset changed owner customization: %+v err=%v", compiled, err)
	}
	if err := catalog.ResetUserPromptCustomization(owner, OperationSkillDraft); err != nil {
		t.Fatal(err)
	}
	compiled, err = catalog.CompilePrompt(owner.ID, OperationSkillDraft, nil)
	if err != nil || strings.Contains(compiled.Content, custom.Content) || compiled.CustomizationID != "" {
		t.Fatalf("reset compilation=%+v err=%v", compiled, err)
	}
}
