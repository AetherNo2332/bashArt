package handler

import (
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/poselibrary"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/tools"
	"yingce/backend/internal/workbench"
)

func testCanvasAPIPorts(t *testing.T, db *gorm.DB, svc *service.Service, dataDirs ...string) CanvasAPIPorts {
	t.Helper()
	var repo *repository.Repository
	if db != nil {
		repo = repository.New(db)
	}
	var notifications NotificationPorts
	if db != nil {
		notifications = NotificationPorts{Verification: svc.Auth(), SMS: svc.SMS(), Identity: svc, Runtime: svc}
	}
	var events CanvasEventsPort
	if db != nil {
		cmds, _ := svc.CanvasCommandServices()
		events = canvas.NewEventReader(cmds)
	}
	dataDir := t.TempDir()
	if len(dataDirs) != 0 {
		dataDir = dataDirs[0]
	}
	catalog := skills.New(repo, dataDir, nil)
	return CanvasAPIPorts{
		Auth: AuthPorts{Auth: svc.Auth(), Runtime: svc},
		Workbench: WorkbenchPorts{Catalog: workbench.New(repo, nil, svc, workbench.FeatureGateFunc(func(kind string) error {
			feature := platform.FeatureImageWorkbench
			if kind == workbench.KindVideo {
				feature = platform.FeatureVideoWorkbench
			}
			return svc.RequireFeature(feature)
		})), Tasks: svc, Runtime: svc},
		CanvasEvents:      events,
		Tools:             tools.New(repo, repo),
		Skills:            catalog,
		AdminSkills:       skills.NewAdminService(catalog, nil),
		Notifications:     notifications,
		PoseLibrary:       poselibrary.New(repo, t.TempDir(), nil, nil),
		InspirationFeed:   inspirations.New(repo, nil, nil, nil),
		SkillCuration:     catalog,
		UserSubmapPresets: canvas.New(repo, nil),
	}
}
