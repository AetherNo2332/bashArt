package taskcenter

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/task"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
)

type fixture struct {
	service *Service
	db      *gorm.DB
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Task{}, &model.BillingOrder{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	control, err := task.NewControlService(task.ControlOptions{Repository: repo, Targets: authz.NewRegistry(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	scopes := authz.NewScopeRegistry()
	if err := scopes.RegisterScope(authz.ScopeUser, authz.NewPrincipalScopeResolver(authz.PrincipalScopeOptions{Now: time.Now})); err != nil {
		t.Fatal(err)
	}
	query, err := taskcenterquery.NewQueryAdapter(taskcenterquery.Options{ControlPlane: control, Scopes: scopes, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(Options{Repository: repo, Control: control, Query: query, Factory: authz.NewFactory(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{service: service, db: db}
}

func (f *fixture) principal(t *testing.T, id string) identity.Principal {
	t.Helper()
	principal, err := f.service.PrincipalForUser(&model.User{ID: id, Role: model.UserRoleUser, Status: model.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	return principal
}

func TestNewRejectsMissingDependencies(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	repo := repository.New(db)
	control, err := task.NewControlService(task.ControlOptions{Repository: repo, Targets: authz.NewRegistry(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	query, err := taskcenterquery.NewQueryAdapter(taskcenterquery.Options{ControlPlane: control, Scopes: authz.NewScopeRegistry(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	full := Options{Repository: repo, Control: control, Query: query, Factory: authz.NewFactory(), Now: time.Now}
	if _, err := New(full); err != nil {
		t.Fatalf("full options rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Options){
		"repository": func(o *Options) { o.Repository = nil },
		"control":    func(o *Options) { o.Control = nil },
		"query":      func(o *Options) { o.Query = nil },
		"factory":    func(o *Options) { o.Factory = nil },
		"now":        func(o *Options) { o.Now = nil },
	} {
		t.Run(name, func(t *testing.T) {
			options := full
			mutate(&options)
			if _, err := New(options); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("missing %s = %v, want ErrUnavailable", name, err)
			}
		})
	}
}

func TestPrincipalForUserMapsRolesAndFailsClosed(t *testing.T) {
	f := newFixture(t)
	user, err := f.service.PrincipalForUser(&model.User{ID: "user-a", Role: model.UserRoleUser, Status: model.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "user-a" || user.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"}) || user.Actor.Kind != identity.ActorUser {
		t.Fatalf("user principal = %+v", user)
	}
	admin, err := f.service.PrincipalForUser(&model.User{ID: "admin-a", Role: model.UserRoleAdmin, Status: model.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if admin.Role != string(authz.AccountRoleAdmin) {
		t.Fatalf("admin role = %q", admin.Role)
	}
	if _, err := f.service.PrincipalForUser(nil); !errors.Is(err, authz.ErrInvalidUserFacts) {
		t.Fatalf("nil user = %v", err)
	}
	if _, err := f.service.PrincipalForUser(&model.User{ID: "unknown", Role: "owner", Status: model.UserStatusActive}); !errors.Is(err, authz.ErrInvalidUserFacts) {
		t.Fatalf("unknown role = %v", err)
	}
	if _, err := f.service.PrincipalForUser(&model.User{ID: "disabled", Role: model.UserRoleUser, Status: model.UserStatusDisabled}); !errors.Is(err, authz.ErrAccountNotActive) {
		t.Fatalf("disabled account = %v", err)
	}
}

func TestListSummariesKeepsControlPlaneOrderAndOwnerFence(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []model.Task{
		{ID: "task-old", UserID: "user-a", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-new", UserID: "user-a", OwnerKind: "user", CanvasID: "canvas-a", Status: model.TaskStatusRunning, CreatedAt: now.Add(2 * time.Hour)},
		{ID: "task-mid", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusSucceeded, CreatedAt: now.Add(time.Hour)},
		{ID: "task-foreign", UserID: "user-b", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now.Add(3 * time.Hour)},
	}
	if err := f.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	principal := f.principal(t, "user-a")
	summaries, err := f.service.ListSummaries(context.Background(), principal, 50, "", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"task-new", "task-mid", "task-old"}
	if len(summaries) != len(want) {
		t.Fatalf("summaries = %+v", summaries)
	}
	for index, id := range want {
		if summaries[index].ID != id {
			t.Fatalf("summaries[%d] = %q, want %q (control-plane order)", index, summaries[index].ID, id)
		}
	}
	for _, summary := range summaries {
		if summary.ID == "task-foreign" {
			t.Fatal("cross-owner task leaked into summaries")
		}
	}
}

func TestListSummariesFiltersProjectAndActiveOnly(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []model.Task{
		{ID: "task-a", UserID: "user-a", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-b", UserID: "user-a", OwnerKind: "user", CanvasID: "canvas-b", Status: model.TaskStatusSucceeded, CreatedAt: now.Add(time.Hour)},
	}
	if err := f.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	principal := f.principal(t, "user-a")
	filtered, err := f.service.ListSummaries(context.Background(), principal, 50, "project-a", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != "task-a" {
		t.Fatalf("project filter = %+v", filtered)
	}
	active, err := f.service.ListSummaries(context.Background(), principal, 50, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ID != "task-a" {
		t.Fatalf("active filter = %+v", active)
	}
}

func TestListSummariesClampsLimit(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]model.Task, 0, 3)
	for index, id := range []string{"task-1", "task-2", "task-3"} {
		rows = append(rows, model.Task{ID: id, UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now.Add(time.Duration(index) * time.Minute)})
	}
	if err := f.db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	principal := f.principal(t, "user-a")
	for _, limit := range []int{-1, 0, 101} {
		summaries, err := f.service.ListSummaries(context.Background(), principal, limit, "", false)
		if err != nil {
			t.Fatalf("limit %d: %v", limit, err)
		}
		if len(summaries) != 3 {
			t.Fatalf("limit %d returned %d summaries, want 3 (clamped to default page)", limit, len(summaries))
		}
	}
}

func TestDetailCrossOwnerIsNotFound(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := f.db.Create(&[]model.Task{
		{ID: "task-a", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-b", UserID: "user-b", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
	}).Error; err != nil {
		t.Fatal(err)
	}
	principal := f.principal(t, "user-a")
	own, err := f.service.Detail(context.Background(), principal, "task-a")
	if err != nil || own.ID != "task-a" {
		t.Fatalf("own detail = %+v, %v", own, err)
	}
	if _, err := f.service.Detail(context.Background(), principal, "task-b"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("cross-owner detail = %v, want ErrTaskNotFound", err)
	}
	if _, err := f.service.Detail(context.Background(), principal, "task-missing"); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("missing detail = %v, want ErrTaskNotFound", err)
	}
}

func TestDetailRedactsInternalRouting(t *testing.T) {
	f := newFixture(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := f.db.Create(&model.Task{
		ID: "task-a", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusFailed, CreatedAt: now,
		InputJSON: `{"mode":"image","config":{"apiKey":"secret"}}`, LogicalModelRevisionID: "revision-1", RouteID: "route-1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := f.service.Detail(context.Background(), f.principal(t, "user-a"), "task-a")
	if err != nil {
		t.Fatal(err)
	}
	if detail.LogicalModelRevisionID != "" || detail.RouteID != "" || detail.ChannelModelID != "" {
		t.Fatalf("internal routing leaked: %+v", detail)
	}
	if detail.InputJSON != `{"mode":"image"}` {
		t.Fatalf("public input = %q", detail.InputJSON)
	}
}

func TestServiceMethodsFailClosedWithoutDependencies(t *testing.T) {
	var service *Service
	if _, err := service.PrincipalForUser(&model.User{ID: "user-a"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil service principal = %v", err)
	}
	if _, err := service.ListSummaries(context.Background(), identity.Principal{}, 50, "", false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil service list = %v", err)
	}
	if _, err := service.Detail(context.Background(), identity.Principal{}, "task-a"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil service detail = %v", err)
	}
}
