package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/task"
	taskcenterquery "yingce/backend/internal/taskadapters/taskcenter"
	"yingce/backend/internal/taskcenter"
)

type taskCenterFixture struct {
	engine *gin.Engine
	db     *gorm.DB
	user   *model.User
}

func newTaskCenterFixture(t *testing.T) *taskCenterFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.Task{}, &model.BillingOrder{}, &model.ApiCallLog{}); err != nil {
		t.Fatal(err)
	}
	user := &model.User{ID: "user-a", Username: "user-a", Role: model.UserRoleUser, Status: model.UserStatusActive, CreatedAt: time.Now()}
	if err = db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.AuthSession{
		ID: "sess-a", UserID: user.ID, TokenHash: auth.HashToken("token-a"),
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	center := newTaskCenterService(t, repository.New(db))
	previous := taskCenterQuery
	ConfigureTaskCenter(center)
	t.Cleanup(func() { ConfigureTaskCenter(previous) })
	engine := gin.New()
	svc := bootstrap.New(repository.New(db), t.TempDir())
	t.Cleanup(func() { _ = svc.Close() })
	installStep16IdentityFixture(t, svc.HostRepository(), svc)
	RegisterTaskRoutes(engine.Group("/api"), testTaskWritePorts(svc), svc.Platform(), TaskReadPorts{Identity: svc, Media: svc})
	return &taskCenterFixture{engine: engine, db: db, user: user}
}

func newTaskCenterService(t *testing.T, repo *repository.Repository) *taskcenter.Service {
	t.Helper()
	control, err := task.NewControlService(task.ControlOptions{Repository: repo, Targets: authz.NewRegistry(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	scopes := authz.NewScopeRegistry()
	if err = scopes.RegisterScope(authz.ScopeUser, authz.NewPrincipalScopeResolver(authz.PrincipalScopeOptions{Now: time.Now})); err != nil {
		t.Fatal(err)
	}
	query, err := taskcenterquery.NewQueryAdapter(taskcenterquery.Options{ControlPlane: control, Scopes: scopes, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	center, err := taskcenter.New(taskcenter.Options{Repository: repo, Control: control, Query: query, Factory: authz.NewFactory(), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	return center
}

func (f *taskCenterFixture) request(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "sess-a.token-a"})
	recorder := httptest.NewRecorder()
	f.engine.ServeHTTP(recorder, req)
	return recorder
}

type taskCenterEnvelope struct {
	Code int             `json:"code"`
	Data json.RawMessage `json:"data"`
}

func (f *taskCenterFixture) decode(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	var envelope taskCenterEnvelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != 0 {
		t.Fatalf("envelope code = %d body = %s", envelope.Code, recorder.Body.String())
	}
	if err := json.Unmarshal(envelope.Data, target); err != nil {
		t.Fatal(err)
	}
}

func TestTaskCenterListStaysOwnerFenced(t *testing.T) {
	f := newTaskCenterFixture(t)
	now := time.Now().UTC()
	if err := f.db.Create(&[]model.Task{
		{ID: "task-a1", UserID: "user-a", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-a2", UserID: "user-a", OwnerKind: "user", CanvasID: "canvas-a", Status: model.TaskStatusRunning, CreatedAt: now.Add(time.Second)},
		{ID: "task-b1", UserID: "user-b", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now.Add(2 * time.Second)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var summaries []task.Summary
	f.decode(t, f.request(t, http.MethodGet, "/api/tasks"), &summaries)
	if len(summaries) != 2 {
		t.Fatalf("summaries = %+v", summaries)
	}
	for _, summary := range summaries {
		if summary.ID == "task-b1" {
			t.Fatal("cross-owner task leaked into handler list")
		}
	}
}

func TestTaskCenterListFiltersProjectAndActiveOnly(t *testing.T) {
	f := newTaskCenterFixture(t)
	now := time.Now().UTC()
	if err := f.db.Create(&[]model.Task{
		{ID: "task-a1", UserID: "user-a", OwnerKind: "user", ProjectID: "project-a", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-a2", UserID: "user-a", OwnerKind: "user", CanvasID: "canvas-b", Status: model.TaskStatusSucceeded, CreatedAt: now.Add(time.Second)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var summaries []task.Summary
	f.decode(t, f.request(t, http.MethodGet, "/api/tasks?projectId=project-a"), &summaries)
	if len(summaries) != 1 || summaries[0].ID != "task-a1" {
		t.Fatalf("project filter = %+v", summaries)
	}
	f.decode(t, f.request(t, http.MethodGet, "/api/tasks?activeOnly=true"), &summaries)
	if len(summaries) != 1 || summaries[0].ID != "task-a1" {
		t.Fatalf("active filter = %+v", summaries)
	}
}

func TestTaskCenterDetailOwnForeignAndMissing(t *testing.T) {
	f := newTaskCenterFixture(t)
	now := time.Now().UTC()
	if err := f.db.Create(&[]model.Task{
		{ID: "task-a1", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-b1", UserID: "user-b", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
	}).Error; err != nil {
		t.Fatal(err)
	}
	var detail model.Task
	f.decode(t, f.request(t, http.MethodGet, "/api/tasks/task-a1"), &detail)
	if detail.ID != "task-a1" {
		t.Fatalf("own detail = %+v", detail)
	}
	for _, id := range []string{"task-b1", "task-missing"} {
		if recorder := f.request(t, http.MethodGet, "/api/tasks/"+id); recorder.Code != http.StatusNotFound {
			t.Fatalf("%s detail status = %d body = %s", id, recorder.Code, recorder.Body.String())
		}
	}
}

func TestTaskCenterListRejectsDisabledAccount(t *testing.T) {
	f := newTaskCenterFixture(t)
	if err := f.db.Model(&model.User{}).Where("id = ?", f.user.ID).Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	if recorder := f.request(t, http.MethodGet, "/api/tasks"); recorder.Code == http.StatusOK {
		t.Fatalf("disabled account listed tasks: %s", recorder.Body.String())
	}
}

func TestTaskCenterRoutesFailClosedWithoutPort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })
	if err = db.AutoMigrate(&model.User{}, &model.AuthSession{}, &model.Task{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.User{ID: "user-a", Username: "user-a", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.AuthSession{ID: "sess-a", UserID: "user-a", TokenHash: auth.HashToken("token-a"), ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	previous := taskCenterQuery
	ConfigureTaskCenter(nil)
	t.Cleanup(func() { ConfigureTaskCenter(previous) })
	engine := gin.New()
	svc := bootstrap.New(repository.New(db), t.TempDir())
	installStep16IdentityFixture(t, svc.HostRepository(), svc)
	t.Cleanup(func() { _ = svc.Close() })
	RegisterTaskRoutes(engine.Group("/api"), testTaskWritePorts(svc), svc.Platform(), TaskReadPorts{Identity: svc, Media: svc})
	for _, path := range []string{"/api/tasks", "/api/tasks/task-a1"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: service.SessionCookieName, Value: "sess-a.token-a"})
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without port = %d body = %s", path, recorder.Code, recorder.Body.String())
		}
	}
}
