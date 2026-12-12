package application

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type workbenchGateStub struct {
	projectID, taskType, kind string
}

func (s *workbenchGateStub) RequireOwnedEcommerceProject(userID, projectID string) error {
	s.projectID = projectID
	return nil
}
func (s *workbenchGateStub) RequireTaskGenerationFeaturesRaw(userID, projectID, taskType, operation, kind string, raw json.RawMessage) error {
	s.projectID, s.taskType, s.kind = projectID, taskType, kind
	return nil
}

type workbenchTasksStub struct {
	user, kind string
	active     bool
	limit      int
}

func (s *workbenchTasksStub) TasksWithOptions(user string, options taskapp.TaskListOptions) ([]taskmod.Summary, error) {
	s.user, s.kind, s.active, s.limit = user, options.WorkbenchKind, options.ActiveOnly, options.Limit
	return []taskmod.Summary{{ID: "task"}}, nil
}

func TestWorkbenchAdapterDelegatesOwners(t *testing.T) {
	gate := &workbenchGateStub{}
	tasks := &workbenchTasksStub{}
	adapter, err := NewWorkbench(WorkbenchOptions{
		Repository: &repository.Repository{},
		Ecommerce:  func() EcommerceGate { return gate },
		Tasks:      func() TaskSummaryOwner { return tasks },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.RequireOwnedEcommerceProject("user", "project"); err != nil {
		t.Fatal(err)
	}
	if gate.projectID != "project" {
		t.Fatalf("ecommerce project not delegated: %+v", gate)
	}
	if err := adapter.RequireTaskGenerationFeaturesRaw("user", "project", "canvas_image", "", "image", nil); err != nil {
		t.Fatal(err)
	}
	if gate.taskType != "canvas_image" || gate.kind != "image" {
		t.Fatalf("feature admission not delegated: %+v", gate)
	}
	items, err := adapter.WorkbenchTasks("user", "video", true, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "task" || tasks.kind != "video" || !tasks.active || tasks.limit != 12 {
		t.Fatalf("task summary request not delegated: %+v, %+v", items, tasks)
	}
	if _, err := NewWorkbench(WorkbenchOptions{Repository: &repository.Repository{}}); err == nil {
		t.Fatal("missing deferred owners accepted")
	}
}

var _ WorkbenchPort = (*Workbench)(nil)
var _ EcommerceGate = (*workbenchGateStub)(nil)
var _ TaskSummaryOwner = (*workbenchTasksStub)(nil)
