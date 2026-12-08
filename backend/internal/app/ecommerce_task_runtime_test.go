package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
)

func TestEcommerceTaskTargetRegistryAuthorizesOwnedProject(t *testing.T) {
	s, db, _, _ := ecommerceCreationTestService(t)
	project, err := s.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := s.EcommerceTaskTargetRegistry()
	if err != nil {
		t.Fatal(err)
	}
	principal, err := s.EcommerceTaskPrincipal("user")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := registry.Authorize(context.Background(), principal, identity.CapabilityWrite, identity.ResourceRef{
		Kind: ecommerceadapter.KindEcommerceProject, ID: project.ID,
	})
	if err != nil {
		t.Fatalf("authorize owned project: %v", err)
	}
	if grant.Target.ID != project.ID || !grant.Capabilities.Has(identity.CapabilityWrite) {
		t.Fatalf("grant = %+v", grant)
	}

	other := &model.EcommerceProject{ID: "other-project", UserID: "other", DraftJSON: "{}", PlanJSON: "{}", Revision: 1}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, identity.ResourceRef{
		Kind: ecommerceadapter.KindEcommerceProject, ID: other.ID,
	}); err == nil {
		t.Fatal("cross-account ecommerce project was authorized")
	}
	if _, err := registry.Authorize(context.Background(), principal, identity.CapabilityRead, identity.ResourceRef{
		Kind: "canvas", ID: project.ID,
	}); !errors.Is(err, authz.ErrTargetUnregistered) {
		t.Fatalf("unregistered target = %v, want ErrTargetUnregistered", err)
	}
}

func TestEcommerceTaskPrincipalUsesAuthzFactory(t *testing.T) {
	s, db, _, _ := ecommerceCreationTestService(t)
	principal, err := s.EcommerceTaskPrincipal("user")
	if err != nil {
		t.Fatal(err)
	}
	if principal.Owner != (identity.OwnerScope{Kind: identity.OwnerUser, ID: "user"}) ||
		principal.Actor.Kind != identity.ActorUser || principal.Actor.ID != "user" {
		t.Fatalf("principal = %+v", principal)
	}
	if err := db.Model(&model.User{}).Where("id = ?", "user").Update("status", model.UserStatusDisabled).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.EcommerceTaskPrincipal("user"); !errors.Is(err, authz.ErrAccountNotActive) {
		t.Fatalf("disabled account = %v, want ErrAccountNotActive", err)
	}
	if _, err := s.EcommerceTaskPrincipal("missing"); err == nil {
		t.Fatal("missing account minted a principal")
	}
}

func TestEcommerceTaskRuntimeFailsClosedWithoutRepository(t *testing.T) {
	empty := &Service{}
	if _, err := empty.EcommerceTaskTargetRegistry(); !errors.Is(err, ecommerceadapter.ErrUnavailable) {
		t.Fatalf("target registry = %v, want ErrUnavailable", err)
	}
	if _, err := empty.EcommerceTaskResultSink(); !errors.Is(err, ecommerceadapter.ErrUnavailable) {
		t.Fatalf("result sink = %v, want ErrUnavailable", err)
	}
	if err := (ecommerceTaskMaterializer{}).Materialize(context.Background(), "task-1"); !errors.Is(err, ErrEcommerceMaterializerUnavailable) {
		t.Fatalf("nil materializer = %v, want ErrEcommerceMaterializerUnavailable", err)
	}
}

func TestEcommerceTaskResultSinkRoutesAndFailsClosed(t *testing.T) {
	s, _, _, _ := ecommerceCreationTestService(t)
	sink, err := s.EcommerceTaskResultSink()
	if err != nil {
		t.Fatal(err)
	}
	if sink == nil || s.ecommerceResultRouter == nil {
		t.Fatal("result sink was not registered")
	}
	if err := sink.Register(s.ecommerceResultRouter); !errors.Is(err, taskmod.ErrSinkAlreadyRegistered) {
		t.Fatalf("duplicate registration = %v, want ErrSinkAlreadyRegistered", err)
	}
	lease := taskmod.ExecutionLease{
		TaskID: "task-1", Owner: identity.OwnerScope{Kind: identity.OwnerUser, ID: "user"},
		WorkerID: "worker-1", Target: identity.ResourceRef{Kind: ecommerceadapter.KindEcommerceProject, ID: "project-1"},
		GrantID: "grant-1", Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch: 1, ExpiresAt: time.Now().Add(time.Hour),
	}
	envelope := taskmod.ResultEnvelope{
		TaskID: "task-1", Consumer: ecommerceadapter.ConsumerEcommerce,
		Result: taskmod.ResultRef{Target: lease.Target, Version: 1}, ResolutionVersion: 1, ProducedAt: time.Now(),
	}
	if err := s.ecommerceResultRouter.Route(context.Background(), lease, envelope); !errors.Is(err, ecommerceadapter.ErrLeaseMismatch) {
		t.Fatalf("unbound lease = %v, want ErrLeaseMismatch", err)
	}
	envelope.Consumer = "canvas"
	if err := s.ecommerceResultRouter.Route(context.Background(), lease, envelope); !errors.Is(err, taskmod.ErrSinkNotRegistered) {
		t.Fatalf("unregistered consumer = %v, want ErrSinkNotRegistered", err)
	}
}

func TestEcommerceTaskMaterializerStoresPlanIdempotently(t *testing.T) {
	s, db, _, _ := ecommerceCreationTestService(t)
	if err := db.AutoMigrate(&model.TaskControlBinding{}); err != nil {
		t.Fatal(err)
	}
	project, err := s.CreateEcommerceProject("user")
	if err != nil {
		t.Fatal(err)
	}
	plan := `{"productSummary":"visible product","visualStrategy":"studio","images":[{"id":"image-1","imageType":"main"}]}`
	task := &model.Task{
		ID: "task-materialize", UserID: "user", OwnerKind: string(identity.OwnerUser),
		Type: "canvas_text", Status: model.TaskStatusSucceeded,
		ConsumerKind: string(ecommerceadapter.ConsumerEcommerce), TargetKind: string(ecommerceadapter.KindEcommerceProject), TargetID: project.ID,
		InputJSON:  `{"metadata":{"stage":"planning"}}`,
		ResultJSON: `{"text":` + strconv.Quote(plan) + `}`,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	binding := &model.TaskControlBinding{
		TaskID: task.ID, OwnerKind: string(identity.OwnerUser), OwnerID: "user",
		TargetKind: string(ecommerceadapter.KindEcommerceProject), TargetID: project.ID,
		ConsumerKind: string(ecommerceadapter.ConsumerEcommerce), GrantID: "grant-1", Epoch: 1,
		GrantExpiresAt: time.Now().Add(time.Hour),
	}
	if err := db.Create(binding).Error; err != nil {
		t.Fatal(err)
	}
	materializer := ecommerceTaskMaterializer{service: s}
	if err := materializer.Materialize(context.Background(), task.ID); err != nil {
		t.Fatalf("materialize plan: %v", err)
	}
	stored, err := s.repo.EcommerceProject("user", project.ID)
	if err != nil || !strings.Contains(stored.PlanJSON, "image-1") || stored.Status != "awaiting_confirmation" {
		t.Fatalf("plan was not stored: %#v %v", stored, err)
	}
	revision := stored.Revision
	if err := materializer.Materialize(context.Background(), task.ID); err != nil {
		t.Fatalf("replay materialize: %v", err)
	}
	again, err := s.repo.EcommerceProject("user", project.ID)
	if err != nil || again.Revision != revision {
		t.Fatalf("replay changed the project: revision=%d err=%v", again.Revision, err)
	}
	// A binding for a project owned by another account must not write.
	foreign := &model.EcommerceProject{ID: "foreign-materialize", UserID: "other", DraftJSON: "{}", PlanJSON: "{}", Revision: 1}
	if err := db.Create(foreign).Error; err != nil {
		t.Fatal(err)
	}
	binding.TargetID = foreign.ID
	task.TargetID = foreign.ID
	if err := db.Save(binding).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Save(task).Error; err != nil {
		t.Fatal(err)
	}
	if err := materializer.Materialize(context.Background(), task.ID); !errors.Is(err, ErrEcommerceMaterializerTask) {
		t.Fatalf("cross-account materialize = %v, want ErrEcommerceMaterializerTask", err)
	}
	untouched, err := s.repo.EcommerceProject("other", foreign.ID)
	if err != nil || untouched.PlanJSON != "{}" {
		t.Fatalf("cross-account project changed: %#v %v", untouched, err)
	}
}

func TestEcommerceTaskMaterializerRejectsNamelessTask(t *testing.T) {
	s, _, _, _ := ecommerceCreationTestService(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (ecommerceTaskMaterializer{service: s}).Materialize(ctx, "task-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context = %v, want context.Canceled", err)
	}
	if err := (ecommerceTaskMaterializer{service: s}).Materialize(context.Background(), ""); !errors.Is(err, ErrEcommerceMaterializerTask) {
		t.Fatalf("empty task = %v, want ErrEcommerceMaterializerTask", err)
	}
	if err := (ecommerceTaskMaterializer{service: s}).Materialize(context.Background(), "missing-task"); !errors.Is(err, ErrEcommerceMaterializerTask) {
		t.Fatalf("missing task = %v, want ErrEcommerceMaterializerTask", err)
	}
}
