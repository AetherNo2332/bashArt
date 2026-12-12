package drama

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

func testGrant(ownerID, projectID string, now time.Time) identity.Grant {
	return identity.Grant{
		ID:           "grant-1",
		Subject:      "user:" + ownerID,
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: ownerID},
		Target:       TargetForProject(projectID),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    now.Add(time.Hour),
	}
}

func TestTargetForProject(t *testing.T) {
	target := TargetForProject(" p1 ")
	if target.Kind != KindProject || target.ID != "p1" {
		t.Fatalf("target = %+v", target)
	}
	if !target.Valid() {
		t.Fatal("trimmed target must be valid")
	}
	if TargetForProject("  ").Valid() {
		t.Fatal("blank project must not produce a valid target")
	}
}

// The adapter package cannot import this one, so the wire values are pinned
// here; renaming either side must be a deliberate two-place change.
func TestControlIdentityValues(t *testing.T) {
	if string(KindProject) != "drama_project" {
		t.Fatalf("target kind = %q, want drama_project", string(KindProject))
	}
	if string(Consumer) != "drama" {
		t.Fatalf("consumer = %q, want drama", string(Consumer))
	}
}

func TestNewControlBindingFailsClosed(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	owner := identity.OwnerScope{Kind: identity.OwnerUser, ID: "u1"}
	taskRow := &model.Task{ID: "t1", UserID: "u1", ProjectID: "p1"}

	if _, err := NewControlBinding(nil, owner, testGrant("u1", "p1", now), now); !errors.Is(err, task.ErrControlBindingTask) {
		t.Fatalf("nil task error = %v", err)
	}
	noProject := &model.Task{ID: "t1", UserID: "u1"}
	if _, err := NewControlBinding(noProject, owner, testGrant("u1", "p1", now), now); !errors.Is(err, task.ErrControlBindingTarget) {
		t.Fatalf("missing project error = %v", err)
	}
	if _, err := NewControlBinding(taskRow, identity.OwnerScope{}, testGrant("u1", "p1", now), now); !errors.Is(err, task.ErrControlBindingOwner) {
		t.Fatalf("empty owner error = %v", err)
	}
	crossUser := identity.OwnerScope{Kind: identity.OwnerUser, ID: "u2"}
	if _, err := NewControlBinding(taskRow, crossUser, testGrant("u2", "p1", now), now); !errors.Is(err, task.ErrControlBindingOwner) {
		t.Fatalf("cross-user owner error = %v", err)
	}
	if _, err := NewControlBinding(taskRow, owner, testGrant("u2", "p1", now), now); !errors.Is(err, task.ErrControlBindingGrant) {
		t.Fatalf("grant owner mismatch error = %v", err)
	}
	expired := testGrant("u1", "p1", now)
	expired.ExpiresAt = now.Add(-time.Minute)
	if _, err := NewControlBinding(taskRow, owner, expired, now); !errors.Is(err, task.ErrControlBindingGrant) {
		t.Fatalf("expired grant error = %v", err)
	}
	if _, err := NewControlBinding(taskRow, owner, testGrant("u1", "p1", now), time.Time{}); !errors.Is(err, task.ErrControlBindingClock) {
		t.Fatalf("missing clock error = %v", err)
	}
}

func TestNewControlBindingBuildsDramaTuple(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	owner := identity.OwnerScope{Kind: identity.OwnerUser, ID: "u1"}
	taskRow := &model.Task{ID: "t1", UserID: "u1", ProjectID: "p1"}
	grant := testGrant("u1", "p1", now)
	binding, err := NewControlBinding(taskRow, owner, grant, now)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.TaskID != "t1" || binding.OwnerID != "u1" || binding.TargetID != "p1" {
		t.Fatalf("binding identity = %+v", binding)
	}
	if binding.TargetKind != string(KindProject) || binding.ConsumerKind != string(Consumer) {
		t.Fatalf("binding kind = %s/%s", binding.TargetKind, binding.ConsumerKind)
	}
	if binding.GrantID != grant.ID || binding.Epoch != grant.Epoch {
		t.Fatalf("binding grant = %+v", binding)
	}
	if binding.ResolutionVersion != 1 {
		t.Fatalf("resolution version = %d, want 1", binding.ResolutionVersion)
	}
}
