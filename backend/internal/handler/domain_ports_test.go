package handler

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
)

func testCanvasAPIPorts(t *testing.T, db *gorm.DB, svc *service.Service) CanvasAPIPorts {
	t.Helper()
	var repo *repository.Repository
	if db != nil {
		repo = repository.New(db)
	}
	var notifications NotificationPorts
	if db != nil {
		notifications = NotificationPorts{Verification: svc.Auth(), SMS: svc.SMS(), Identity: svc, Runtime: svc}
	}
	return CanvasAPIPorts{
		Notifications:     notifications,
		PoseLibrary:       poselibrary.New(repo, t.TempDir(), nil, nil),
		InspirationFeed:   inspirations.New(repo, nil, nil, nil),
		SkillCuration:     skills.New(repo, t.TempDir(), nil),
		UserSubmapPresets: canvas.New(repo, nil),
	}
}
