package drama

import (
	"testing"
	"time"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/task"
)

func validDramaGrant(now time.Time) identity.Grant {
	return identity.Grant{
		ID:           "grant-1",
		Subject:      "user-a",
		Owner:        identity.OwnerScope{Kind: identity.OwnerUser, ID: "user-a"},
		Target:       Target("project-a"),
		Capabilities: identity.NewCapabilitySet(identity.CapabilityRead, identity.CapabilityWrite),
		Epoch:        1,
		ExpiresAt:    now.Add(time.Hour),
	}
}

func TestTargetAndSubmissionUseDramaConsumer(t *testing.T) {
	target := Target(" project-a ")
	if target.Kind != KindDramaProject || target.ID != "project-a" {
		t.Fatalf("target = %+v", target)
	}
	submission := Submission("project-a", "drama_segment_video", task.Spec{Operation: "segment_video"}, task.IdempotencyKey{
		OperationID: "job-1:0", ClientID: "client-1",
	})
	if submission.Consumer != ConsumerDrama || submission.Target != target || submission.Kind != "drama_segment_video" {
		t.Fatalf("submission = %+v", submission)
	}
}

func TestBindingBuildsControlRowForDramaProject(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	grant := validDramaGrant(now)
	binding, err := Binding(&model.Task{ID: "task-1", UserID: "user-a", ProjectID: "project-a"}, grant, now)
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if binding.TaskID != "task-1" || binding.OwnerID != "user-a" || binding.TargetKind != string(KindDramaProject) ||
		binding.TargetID != "project-a" || binding.ConsumerKind != string(ConsumerDrama) {
		t.Fatalf("binding = %+v", binding)
	}
}

func TestBindingFailsClosed(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	grant := validDramaGrant(now)
	cases := []struct {
		name string
		row  *model.Task
		edit func(*identity.Grant)
	}{
		{"nil task row", nil, nil},
		{"empty task id", &model.Task{ProjectID: "project-a"}, nil},
		{"task of another project", &model.Task{ID: "task-1", UserID: "user-a", ProjectID: "project-b"}, nil},
		{"non-drama target", &model.Task{ID: "task-1", UserID: "user-a", ProjectID: "project-a"}, func(g *identity.Grant) {
			g.Target = identity.ResourceRef{Kind: "canvas", ID: "project-a"}
		}},
		{"empty target id", &model.Task{ID: "task-1", UserID: "user-a", ProjectID: "project-a"}, func(g *identity.Grant) {
			g.Target = identity.ResourceRef{Kind: KindDramaProject}
		}},
	}
	for _, tc := range cases {
		grantCopy := grant
		if tc.edit != nil {
			tc.edit(&grantCopy)
		}
		if _, err := Binding(tc.row, grantCopy, now); err == nil {
			t.Fatalf("%s: binding must fail closed", tc.name)
		}
	}
}

func TestDramaTargetLiteralsMatchDomainContract(t *testing.T) {
	if KindDramaProject != "drama_project" {
		t.Fatalf("kind = %q", KindDramaProject)
	}
	if ConsumerDrama != "drama" {
		t.Fatalf("consumer = %q", ConsumerDrama)
	}
}
