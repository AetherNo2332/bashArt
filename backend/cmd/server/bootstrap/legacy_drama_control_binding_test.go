package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/database"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	dramaadapter "yingce/backend/internal/taskadapters/drama"
)

// 短剧提交侧控制面绑定：grant 由真实 ControlService + drama authorizer 铸造，
// tasks / task_control_bindings / drama_jobs 在同一事务写入。

func newDramaControlBindingFixture(t *testing.T) (*Host, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "drama-control.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	svc := New(repository.New(db), t.TempDir())
	authorizer, err := dramaadapter.NewAuthorizer(dramaadapter.AuthorizerOptions{Repository: svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	targets := authz.NewRegistry()
	if err := targets.RegisterTarget(dramaadapter.KindDramaProject, authorizer); err != nil {
		t.Fatal(err)
	}
	control, err := taskmod.NewControlService(taskmod.ControlOptions{Repository: svc.repo, Targets: targets})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTaskControl(control)
	attachDramaIntegrationRuntime(t, svc)
	return svc, db
}

func seedDramaControlOwner(t *testing.T, db *gorm.DB, userID, projectID string) {
	t.Helper()
	if err := db.Create(&model.User{ID: userID, Username: userID, Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Project{ID: projectID, UserID: userID, Name: "控制面短剧"}).Error; err != nil {
		t.Fatal(err)
	}
	production := &model.DramaProduction{ProjectID: projectID, UserID: userID, Status: model.DramaStatusPaused, Stage: "script", Revision: 1}
	if err := db.Create(production).Error; err != nil {
		t.Fatal(err)
	}
}

func newQueuedDramaBindingJob(t *testing.T, db *gorm.DB, projectID string) (*model.DramaJob, *model.Task) {
	t.Helper()
	job := &model.DramaJob{ID: "job-1", ProjectID: projectID, Kind: model.DramaJobBible, Status: model.DramaJobQueued, Label: "作品圣经"}
	if err := db.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	task := &model.Task{ID: "task-1", UserID: "user-a", ProjectID: projectID, Type: "canvas_text", Status: model.TaskStatusQueued, InputJSON: "{}"}
	return job, task
}

func countDramaControlRows(t *testing.T, db *gorm.DB, value any) int64 {
	t.Helper()
	var count int64
	if err := db.Model(value).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func TestDramaSubmissionControlWritesBindingAndTaskInSameTransaction(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")

	stored, err := svc.PersistJobTask(job, task, nil)
	if err != nil {
		t.Fatalf("persist drama task: %v", err)
	}
	if stored == nil || stored.ID != task.ID {
		t.Fatalf("persisted task = %+v", stored)
	}
	binding, err := svc.repo.TaskControlBindingForTask(task.ID)
	if err != nil || binding == nil {
		t.Fatalf("control binding = %+v, %v", binding, err)
	}
	if binding.OwnerKind != string(identity.OwnerUser) || binding.OwnerID != "user-a" ||
		binding.TargetKind != string(dramaadapter.KindDramaProject) || binding.TargetID != "drama-a" ||
		binding.ConsumerKind != string(dramaadapter.ConsumerDrama) ||
		binding.GrantID == "" || binding.Epoch <= 0 || !binding.GrantExpiresAt.After(time.Now()) ||
		strings.TrimSpace(binding.CapabilitiesJSON) == "" {
		t.Fatalf("binding tuple = %+v", binding)
	}
	row, err := svc.repo.Task(task.ID)
	if err != nil || row == nil {
		t.Fatalf("task row = %+v, %v", row, err)
	}
	if row.TargetKind != binding.TargetKind || row.TargetID != binding.TargetID ||
		row.ConsumerKind != binding.ConsumerKind || row.GrantID != binding.GrantID || row.ControlEpoch != binding.Epoch {
		t.Fatalf("task row does not mirror binding: task=%+v binding=%+v", row, binding)
	}
	bound, err := svc.repo.DramaJob("drama-a", "job-1")
	if err != nil || bound.Status != model.DramaJobRunning || bound.TaskID != task.ID {
		t.Fatalf("drama job = %+v, %v", bound, err)
	}
}

func TestDramaSubmissionControlFailsClosedWithoutControlPlane(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")

	plain := New(svc.repo, t.TempDir())
	attachDramaIntegrationRuntime(t, plain)
	if _, err := plain.PersistJobTask(job, task, nil); !errors.Is(err, errDramaTaskControlUnavailable) {
		t.Fatalf("persist without control plane = %v, want errDramaTaskControlUnavailable", err)
	}
	if got := countDramaControlRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("tasks = %d, want 0", got)
	}
	if got := countDramaControlRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("bindings = %d, want 0", got)
	}
}

func TestDramaSubmissionControlRejectsCrossAccountTarget(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	if err := db.Create(&model.User{ID: "user-b", Username: "user-b", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")
	task.UserID = "user-b"

	if _, err := svc.PersistJobTask(job, task, nil); !errors.Is(err, taskmod.ErrTargetUnauthorized) {
		t.Fatalf("cross-account submission = %v, want ErrTargetUnauthorized", err)
	}
	if got := countDramaControlRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("tasks after rejection = %d, want 0", got)
	}
	if got := countDramaControlRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("bindings after rejection = %d, want 0", got)
	}
	bound, err := svc.repo.DramaJob("drama-a", "job-1")
	if err != nil || bound.Status != model.DramaJobQueued || bound.TaskID != "" {
		t.Fatalf("job after rejection = %+v, %v", bound, err)
	}
}

func TestDramaSubmissionBindingRollsBackWithTask(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")

	drop := injectTaskControlBindingInsertFailure(t, db)
	if _, err := svc.PersistJobTask(job, task, nil); err == nil {
		t.Fatal("binding insert failure must fail the drama transaction")
	}
	drop()
	if got := countDramaControlRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("task survived a failed binding: %d", got)
	}
	if got := countDramaControlRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("binding rows after rollback = %d", got)
	}
	bound, err := svc.repo.DramaJob("drama-a", "job-1")
	if err != nil || bound.Status != model.DramaJobQueued || bound.TaskID != "" {
		t.Fatalf("job after rollback = %+v, %v", bound, err)
	}
}

func TestDramaBoundTaskIsNotClaimedTwice(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")
	if _, err := svc.PersistJobTask(job, task, nil); err != nil {
		t.Fatal(err)
	}

	claimed, err := svc.repo.ClaimNextControlTask("worker-control", []string{string(dramaadapter.ConsumerDrama)}, time.Minute)
	if err != nil || claimed == nil || claimed.Task.ID != task.ID {
		t.Fatalf("control claim = %+v, %v", claimed, err)
	}
	legacy, err := svc.repo.ClaimNextTask("worker-legacy", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if legacy != nil {
		t.Fatalf("legacy claim re-took a control-claimed task: %+v", legacy)
	}
}

func TestDramaMaterializerAppliesBoundResult(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")
	if _, err := svc.PersistJobTask(job, task, nil); err != nil {
		t.Fatal(err)
	}
	bible := `{"logline":"少年初战","characters":[{"name":"甲"}],"props":[],"scenes":[]}`
	result, err := json.Marshal(map[string]string{"text": bible})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	leaseUntil := now.Add(time.Minute)
	if err := db.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{
		"status": model.TaskStatusSucceeded, "result_json": string(result),
		"lease_owner": "worker-1", "lease_expires_at": &leaseUntil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.Task(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := svc.repo.TaskControlBindingForTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := taskmod.LeaseFromTask(row, binding, now)
	if err != nil {
		t.Fatalf("execution lease: %v", err)
	}
	materializer, err := dramaadapter.NewMaterializer(svc.DramaTaskResultApplier())
	if err != nil {
		t.Fatal(err)
	}
	if err := materializer.MaterializeLeased(context.Background(), lease); err != nil {
		t.Fatalf("materialize bound result: %v", err)
	}
	settled, err := svc.repo.DramaJob("drama-a", "job-1")
	if err != nil || settled.Status != model.DramaJobSucceeded {
		t.Fatalf("job after materialize = %+v, %v", settled, err)
	}
	production, err := svc.repo.DramaProduction("drama-a")
	if err != nil || production.Stage != model.DramaStageProduce || !strings.Contains(production.BibleJSON, "少年初战") {
		t.Fatalf("production after materialize = %+v, %v", production, err)
	}
	casts, err := svc.repo.DramaCasts("drama-a")
	if err != nil || len(casts) != 1 || casts[0].Name != "甲" {
		t.Fatalf("casts after materialize = %+v, %v", casts, err)
	}
}

func TestDramaMaterializerRejectsForeignLease(t *testing.T) {
	svc, db := newDramaControlBindingFixture(t)
	seedDramaControlOwner(t, db, "user-a", "drama-a")
	job, task := newQueuedDramaBindingJob(t, db, "drama-a")
	if _, err := svc.PersistJobTask(job, task, nil); err != nil {
		t.Fatal(err)
	}
	materializer, err := dramaadapter.NewMaterializer(svc.DramaTaskResultApplier())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	lease := taskmod.ExecutionLease{
		TaskID:   taskmod.TaskID(task.ID),
		Owner:    identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"},
		Target:   taskmod.TargetRef{Kind: dramaadapter.KindDramaProject, ID: "drama-a"},
		WorkerID: "worker-1", GrantID: "grant-forged", Epoch: 1, ExpiresAt: now.Add(time.Minute),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
	}
	if err := materializer.MaterializeLeased(context.Background(), lease); !errors.Is(err, errDramaApplierLease) {
		t.Fatalf("foreign lease = %v, want errDramaApplierLease", err)
	}
}

// injectTaskControlBindingInsertFailure makes every binding insert fail so the
// surrounding task transaction can be observed rolling back.
func injectTaskControlBindingInsertFailure(t *testing.T, db *gorm.DB) func() {
	t.Helper()
	name := "fail_task_control_binding_insert"
	if db.Dialector.Name() == "postgres" {
		statements := []string{
			"CREATE OR REPLACE FUNCTION " + name + "() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'injected failure'; END; $$ LANGUAGE plpgsql",
			"CREATE TRIGGER " + name + " BEFORE INSERT ON task_control_bindings FOR EACH ROW EXECUTE FUNCTION " + name + "()",
		}
		for _, statement := range statements {
			if err := db.Exec(statement).Error; err != nil {
				t.Fatal(err)
			}
		}
		return func() { db.Exec("DROP TRIGGER " + name + " ON task_control_bindings") }
	}
	if err := db.Exec("CREATE TRIGGER " + name + " BEFORE INSERT ON task_control_bindings BEGIN SELECT RAISE(ABORT, 'injected failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	return func() { db.Exec("DROP TRIGGER " + name) }
}
