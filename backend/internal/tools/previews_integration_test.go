package tools_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/tools"

	"gorm.io/gorm"
)

func TestToolPreviewOwnershipAndResourceReferences(t *testing.T) {
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "previews.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	svc := tools.New(repo, repo)
	resource := model.Resource{ID: "tool-preview", UserID: "alice", Status: model.ResourceStatusReady}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"cover", "mediaUrl", "extraInfo"} {
		req := tools.ToolMutationRequest{Type: "style", Label: "style", Prompt: "film", Visibility: "private"}
		switch field {
		case "cover":
			req.Cover = "/api/resources/tool-preview/file"
		case "mediaUrl":
			req.MediaURL = "/api/resources/tool-preview/file"
		case "extraInfo":
			req.ExtraInfo = []string{"/api/resources/tool-preview/file"}
		}
		if _, err := svc.Create("bob", req); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("%s foreign preview error = %v", field, err)
		}
		var count int64
		if err := db.Model(&model.Tool{}).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("foreign preview persisted a tool, count = %d, error = %v", count, err)
		}
	}
	req := tools.ToolMutationRequest{
		Type: "style", Label: "style", Prompt: "film", Visibility: "private",
		Cover: "/api/resources/tool-preview/file",
	}
	tool, err := svc.Create("alice", req)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := repo.ResourceReferenceSnapshot("alice", "", []string{resource.ID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, doc := range snapshot.Documents {
		if doc.Kind == "工具" && strings.Contains(doc.PrimaryJSON, req.Cover) {
			found = true
		}
	}
	if !found {
		t.Fatal("tool preview missing from resource deletion references")
	}
	if err := svc.Delete("alice", tool.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&model.Resource{}).Where("id = ?", resource.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("resource count = %d, error = %v", count, err)
	}
}
