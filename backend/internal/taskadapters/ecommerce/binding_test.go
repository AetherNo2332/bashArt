package ecommerce

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

func ecommerceBindingFixture(t *testing.T) (BindingRequest, identity.Grant) {
	t.Helper()
	principal := ecommerceTestPrincipal(t, "user-a", identity.CapabilityRead, identity.CapabilityWrite)
	target := ProjectTarget("project-1")
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	grant := identity.Grant{
		ID:           "grant-1",
		Subject:      principal.Subject(),
		Owner:        principal.Owner,
		Target:       target,
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        3,
		ExpiresAt:    now.Add(time.Hour),
	}
	return BindingRequest{
		Task:      &model.Task{ID: "task-1", UserID: "user-a"},
		Principal: principal,
		Grant:     grant,
		ProjectID: "project-1",
		Now:       now,
	}, grant
}

func TestNewProjectBindingBuildsAuthorizedTuple(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	binding, err := NewProjectBinding(req)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.TaskID != "task-1" || binding.OwnerID != "user-a" ||
		binding.TargetKind != string(KindEcommerceProject) || binding.TargetID != "project-1" ||
		binding.ConsumerKind != string(ConsumerEcommerce) || binding.GrantID != "grant-1" {
		t.Fatalf("binding tuple mismatch: %+v", binding)
	}
	if binding.ResolutionVersion != 1 {
		t.Fatalf("default resolution version = %d", binding.ResolutionVersion)
	}
}

func TestNewProjectBindingHonorsResolutionVersion(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	req.ResolutionVersion = 7
	binding, err := NewProjectBinding(req)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.ResolutionVersion != 7 {
		t.Fatalf("resolution version = %d", binding.ResolutionVersion)
	}
}

func TestNewProjectBindingRejectsEmptyPrincipal(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	req.Principal = identity.Principal{}
	if _, err := NewProjectBinding(req); !errors.Is(err, ErrPrincipalRequired) {
		t.Fatalf("want ErrPrincipalRequired, got %v", err)
	}
}

func TestNewProjectBindingRejectsCrossAccountGrant(t *testing.T) {
	req, grant := ecommerceBindingFixture(t)
	grant.Owner = identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-b"}
	req.Grant = grant
	if _, err := NewProjectBinding(req); !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestNewProjectBindingRejectsWrongTargetKind(t *testing.T) {
	req, grant := ecommerceBindingFixture(t)
	grant.Target = identity.ResourceRef{Kind: "canvas", ID: "project-1"}
	req.Grant = grant
	if _, err := NewProjectBinding(req); !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestNewProjectBindingRejectsEmptyProject(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	req.ProjectID = "  "
	if _, err := NewProjectBinding(req); !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}

func TestNewProjectBindingRejectsMissingTask(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	req.Task = nil
	if _, err := NewProjectBinding(req); !errors.Is(err, task.ErrControlBindingTask) {
		t.Fatalf("want ErrControlBindingTask, got %v", err)
	}
}

func TestNewProjectBindingRejectsForeignTaskProject(t *testing.T) {
	req, _ := ecommerceBindingFixture(t)
	req.Task.ProjectID = "project-other"
	if _, err := NewProjectBinding(req); !errors.Is(err, ErrTargetForbidden) {
		t.Fatalf("want ErrTargetForbidden, got %v", err)
	}
}
