package handler

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

func testCanvasAPIPorts(t *testing.T, db *gorm.DB) CanvasAPIPorts {
	t.Helper()
	var repo *repository.Repository
	if db != nil {
		repo = repository.New(db)
	}
	return CanvasAPIPorts{
		SkillCuration:     skills.New(repo, t.TempDir(), nil),
		UserSubmapPresets: canvas.New(repo, nil),
	}
}
