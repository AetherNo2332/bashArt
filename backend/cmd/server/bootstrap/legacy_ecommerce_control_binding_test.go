package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

// 电商策划提交的控制面绑定：grant 由真实 ControlService + ecommerce authorizer
// 铸造，tasks / task_control_bindings 在同一事务写入。

func newEcommerceControlBindingFixture(t *testing.T) (*Host, *gorm.DB) {
	t.Helper()
	svc, db, _, _ := ecommerceCreationTestService(t)
	authorizer, err := ecommerceadapter.NewAuthorizer(ecommerceadapter.AuthorizerOptions{Repository: svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	targets := authz.NewRegistry()
	if err := targets.RegisterTarget(ecommerceadapter.KindEcommerceProject, authorizer); err != nil {
		t.Fatal(err)
	}
	control, err := taskmod.NewControlService(taskmod.ControlOptions{Repository: svc.repo, Targets: targets})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetTaskControl(control)
	return svc, db
}

func ecommercePlanningRequest(projectID string) CreateTaskRequest {
	req := creationTextRequest()
	req.Input["metadata"] = map[string]any{"source": "ecommerce-agent", "stage": "planning", "ecommerceProjectId": projectID}
	return req
}

func countControlBindingRows(t *testing.T, db *gorm.DB, value any) int64 {
	t.Helper()
	var count int64
	if err := db.Model(value).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func TestEcommerceSubmissionControlWritesBindingInTaskTransaction(t *testing.T) {
	svc, _ := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	task, err := step16CreateEcommercePlanningTaskForTest(svc, "user", project.ID, ecommercePlanningRequest(project.ID))
	if err != nil {
		t.Fatalf("create ecommerce planning task: %v", err)
	}
	binding, err := svc.repo.TaskControlBindingForTask(task.ID)
	if err != nil || binding == nil {
		t.Fatalf("control binding = %+v, %v", binding, err)
	}
	if binding.OwnerKind != string(identity.OwnerUser) || binding.OwnerID != "user" ||
		binding.TargetKind != string(ecommerceadapter.KindEcommerceProject) || binding.TargetID != project.ID ||
		binding.ConsumerKind != string(ecommerceadapter.ConsumerEcommerce) ||
		binding.GrantID == "" || binding.Epoch <= 0 || !binding.GrantExpiresAt.After(time.Now()) {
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
}

func TestEcommerceSubmissionControlFailsClosedWithoutControlPlane(t *testing.T) {
	svc, db := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	plain := svc
	plain.SetTaskControl(nil)
	if _, err := plain.EcommerceTaskSubmissionControl("user", project.ID); !errors.Is(err, errEcommerceTaskControlUnavailable) {
		t.Fatalf("submission without control plane = %v, want errEcommerceTaskControlUnavailable", err)
	}
	if _, err := step16CreateEcommercePlanningTaskForTest(plain, "user", project.ID, ecommercePlanningRequest(project.ID)); !errors.Is(err, errEcommerceTaskControlUnavailable) {
		t.Fatalf("planning submission without control plane = %v, want errEcommerceTaskControlUnavailable", err)
	}
	if got := countControlBindingRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("tasks = %d, want 0", got)
	}
	if got := countControlBindingRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("bindings = %d, want 0", got)
	}
}

func TestEcommercePlatformSubmissionWritesBinding(t *testing.T) {
	svc, _ := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	req := ecommercePlanningRequest(project.ID)
	req.ProjectID = project.ID
	req.ClientOperationID = "ecommerce-plan:" + project.ID
	intent, err := step16TaskIntentForTest(req)
	if err != nil {
		t.Fatal(err)
	}
	task, err := svc.TaskApplication.SubmitTask("user", intent, taskapp.SubmissionAuthority{})
	if err != nil {
		t.Fatalf("platform ecommerce submission: %v", err)
	}
	binding, err := svc.repo.TaskControlBindingForTask(task.ID)
	if err != nil || binding == nil {
		t.Fatalf("control binding = %+v, %v", binding, err)
	}
	if binding.OwnerID != "user" || binding.TargetID != project.ID ||
		binding.ConsumerKind != string(ecommerceadapter.ConsumerEcommerce) || binding.GrantID == "" {
		t.Fatalf("platform binding tuple = %+v", binding)
	}
}

func TestEcommerceSubmissionControlRejectsCrossAccountTarget(t *testing.T) {
	svc, db := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{ID: "other", Username: "other", Role: model.UserRoleUser, Status: model.UserStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EcommerceTaskSubmissionControl("other", project.ID); !errors.Is(err, taskmod.ErrTargetUnauthorized) {
		t.Fatalf("cross-account submission control = %v, want ErrTargetUnauthorized", err)
	}
	if _, err := step16CreateEcommercePlanningTaskForTest(svc, "other", project.ID, ecommercePlanningRequest(project.ID)); err == nil {
		t.Fatal("cross-account planning admission succeeded")
	}
	if got := countControlBindingRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("tasks after rejection = %d, want 0", got)
	}
	if got := countControlBindingRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("bindings after rejection = %d, want 0", got)
	}
}

func TestEcommerceSubmissionBindingRollsBackWithTask(t *testing.T) {
	svc, db := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	drop := injectTaskControlBindingInsertFailure(t, db)
	if _, err := step16CreateEcommercePlanningTaskForTest(svc, "user", project.ID, ecommercePlanningRequest(project.ID)); err == nil {
		t.Fatal("binding insert failure must fail the ecommerce submission")
	}
	drop()
	if got := countControlBindingRows(t, db, &model.Task{}); got != 0 {
		t.Fatalf("task survived a failed binding: %d", got)
	}
	if got := countControlBindingRows(t, db, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("binding rows after rollback = %d", got)
	}
}

func TestEcommerceBoundTaskIsNotClaimedTwice(t *testing.T) {
	svc, _ := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	task, err := step16CreateEcommercePlanningTaskForTest(svc, "user", project.ID, ecommercePlanningRequest(project.ID))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := svc.repo.ClaimNextControlTask("worker-control", []string{string(ecommerceadapter.ConsumerEcommerce)}, time.Minute)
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

func TestEcommerceResultSinkMaterializesSubmittedTask(t *testing.T) {
	svc, db := newEcommerceControlBindingFixture(t)
	project, err := svc.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	task, err := step16CreateEcommercePlanningTaskForTest(svc, "user", project.ID, ecommercePlanningRequest(project.ID))
	if err != nil {
		t.Fatal(err)
	}
	plan := `{"productSummary":"可见商品","visualStrategy":"棚拍","images":[{"id":"image-1","imageType":"main"}]}`
	result, err := json.Marshal(map[string]string{"text": plan})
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
	sink, router, err := ecommerceadapter.BuildResultSink(svc.repo, svc.EcommerceTaskMaterializer(), nil)
	if err != nil {
		t.Fatal(err)
	}
	envelope := taskmod.ResultEnvelope{
		TaskID: taskmod.TaskID(task.ID), Consumer: ecommerceadapter.ConsumerEcommerce,
		Result:            taskmod.ResultRef{Target: lease.Target, Version: binding.ResolutionVersion},
		ResolutionVersion: binding.ResolutionVersion, ProducedAt: now,
	}
	if err := router.Route(context.Background(), lease, envelope); err != nil {
		t.Fatalf("route ecommerce result: %v", err)
	}
	if err := sink.Register(router); !errors.Is(err, taskmod.ErrSinkAlreadyRegistered) {
		t.Fatalf("duplicate sink registration = %v", err)
	}
	stored, err := svc.repo.EcommerceProject("user", project.ID)
	if err != nil || !strings.Contains(stored.PlanJSON, "image-1") || stored.Status != "awaiting_confirmation" {
		t.Fatalf("materialized project = %+v, %v", stored, err)
	}
}
