package bootstrap

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	taskmod "yingce/backend/internal/task"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 短剧提交侧控制面绑定：grant 由真实 ControlService + shortplay authorizer 铸造，
// binding 与任务创建写在同一个事务里。这里只验证提交段，任务准入/计费仍由 CreateTask 负责。

func newShortplayControlFixture(t *testing.T) (*Host, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Project{}, &model.Shortplay{}, &model.ShortplayJob{},
		&model.Task{}, &model.TaskControlBinding{}); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir())
	authorizer, err := shortplayadapter.NewAuthorizer(shortplayadapter.AuthorizerOptions{Repository: svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	targets := authz.NewRegistry()
	if err := targets.RegisterTarget(shortplayadapter.KindShortplay, authorizer); err != nil {
		t.Fatal(err)
	}
	control, err := taskmod.NewControlService(taskmod.ControlOptions{Repository: svc.repo, Targets: targets})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTaskControl(control)
	return svc, db
}

func seedShortplayControlOwner(t *testing.T, db *gorm.DB, userID, shortplayID string) {
	t.Helper()
	user := &model.User{ID: userID, Username: userID, Role: model.UserRoleUser, Status: model.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	project := &model.Project{ID: shortplayID + "-p", UserID: userID, Name: "控制面 " + shortplayID, Type: shortplay.ProjectType, AspectRatio: "9:16"}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	row := &model.Shortplay{ID: shortplayID, ProjectID: project.ID, UserID: userID, SettingsJSON: "{}"}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
}

func TestShortplaySubmissionControlWritesBindingInTaskTransaction(t *testing.T) {
	svc, db := newShortplayControlFixture(t)
	seedShortplayControlOwner(t, db, "user-a", "sp-1")
	job := &model.ShortplayJob{ID: "job-1", ShortplayID: "sp-1", Kind: shortplay.JobExtract}
	hook, err := shortplaySubmissionBinding(t, svc, job, "user-a")
	if err != nil {
		t.Fatalf("mint submission control: %v", err)
	}
	if hook == nil {
		t.Fatal("control plane is wired but submission returned no binding hook")
	}
	task := &model.Task{ID: "task-1", UserID: "user-a", Type: "canvas_text"}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.Transaction(func(tx *repository.Repository) error {
		return hook(tx, task)
	}); err != nil {
		t.Fatalf("binding hook: %v", err)
	}
	stored, err := svc.repo.TaskControlBindingForTask("task-1")
	if err != nil || stored == nil {
		t.Fatalf("binding row = %+v, %v", stored, err)
	}
	if stored.OwnerID != "user-a" || stored.TargetKind != string(shortplayadapter.KindShortplay) ||
		stored.TargetID != "sp-1" || stored.ConsumerKind != string(shortplayadapter.ConsumerShortplay) ||
		stored.GrantID == "" || !stored.GrantExpiresAt.After(time.Now()) {
		t.Fatalf("stored binding = %+v", stored)
	}
}

func TestShortplaySubmissionControlRejectsCrossAccountTarget(t *testing.T) {
	svc, db := newShortplayControlFixture(t)
	seedShortplayControlOwner(t, db, "user-a", "sp-1")
	if err := db.Create(&model.User{ID: "user-b", Username: "user-b", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	job := &model.ShortplayJob{ID: "job-1", ShortplayID: "sp-1", Kind: shortplay.JobExtract}
	hook, err := shortplaySubmissionBinding(t, svc, job, "user-b")
	if err == nil {
		t.Fatal("cross-account submission minted a grant")
	}
	if !errors.Is(err, taskmod.ErrTargetUnauthorized) {
		t.Fatalf("error = %v, want ErrTargetUnauthorized", err)
	}
	if hook != nil {
		t.Fatal("rejected submission returned a binding hook")
	}
	var count int64
	if err := db.Model(&model.TaskControlBinding{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("bindings = %d, err = %v", count, err)
	}
}

func TestShortplaySubmissionControlWithoutControlPlaneFailsClosed(t *testing.T) {
	svc, db := newShortplayControlFixture(t)
	seedShortplayControlOwner(t, db, "user-a", "sp-1")
	svc.SetTaskControl(nil)
	job := &model.ShortplayJob{ID: "job-1", ShortplayID: "sp-1"}
	hook, err := shortplaySubmissionBinding(t, svc, job, "user-a")
	if !errors.Is(err, errTaskControlUnavailable) || hook != nil {
		t.Fatalf("unconfigured submission = %v, %v", hook, err)
	}
	var count int64
	if err := db.Model(&model.TaskControlBinding{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("bindings=%d, %v", count, err)
	}
}
