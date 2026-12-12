package adapters

import (
	"context"
	"errors"
	"sync"
	"testing"

	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type lateTaskOwner struct{}

func (lateTaskOwner) TasksWithOptions(string, taskapp.TaskListOptions) ([]taskmod.Summary, error) {
	return nil, nil
}

type lateDramaOwner struct{}

func (lateDramaOwner) CheckCanvasBudget(string) error { return nil }

type lateRepairOwner struct{}

func (lateRepairOwner) RepairResourceDimensions(context.Context, *model.Resource) bool {
	return true
}

func TestProjectRuntimeFailsClosedWithoutRepository(t *testing.T) {
	runtime, err := NewRuntime(nil, RuntimeOptions{CharacterLocker: &sync.Mutex{}})
	if runtime != nil || !errors.Is(err, projectapp.ErrUnavailable) {
		t.Fatalf("nil repository = (%v, %v), want (nil, ErrUnavailable)", runtime, err)
	}
}

func TestProjectRuntimeFailsClosedWithoutCharacterLocker(t *testing.T) {
	runtime, err := NewRuntime(&repository.Repository{}, RuntimeOptions{Root: &repository.Repository{}})
	if runtime != nil || !errors.Is(err, projectapp.ErrUnavailable) {
		t.Fatalf("nil locker = (%v, %v), want (nil, ErrUnavailable)", runtime, err)
	}
}

func TestProjectRuntimeDefaultsOriginToScopedRepositoryAndLogsToRoot(t *testing.T) {
	scoped, root := &repository.Repository{}, &repository.Repository{}
	options := RuntimeOptions{Root: root}.hostOptions(scoped)
	if options.Origin != scoped {
		t.Fatal("origin did not default to the transaction repository")
	}
	if options.LogPorts.Task == nil || options.LogPorts.Append == nil {
		t.Fatal("root repository did not supply project log ports")
	}
	if ports := projectLogPorts(nil); ports.Task != nil || ports.Append != nil {
		t.Fatal("nil root must not fabricate log ports")
	}
}

func TestProjectRuntimeResolvesLateOwnersAtCallTime(t *testing.T) {
	var tasks TaskSummaryOwner
	var drama DramaBudgetOwner
	var repair ResourceRepairOwner
	options := RuntimeOptions{
		TasksFunc:       func() TaskSummaryOwner { return tasks },
		DramaBudgetFunc: func() DramaBudgetOwner { return drama },
		RepairFunc:      func() ResourceRepairOwner { return repair },
	}.hostOptions(&repository.Repository{})

	if _, err := options.Tasks("user", projectapp.TaskQuery{}); !errors.Is(err, taskapp.ErrUnavailable) {
		t.Fatalf("nil late task owner = %v, want ErrUnavailable", err)
	}
	if err := options.EnsureDramaBudget("project"); err == nil {
		t.Fatal("nil late drama owner must fail closed")
	}
	if options.Repair(context.Background(), &model.Resource{}) {
		t.Fatal("nil late repair owner must not grant repair")
	}

	tasks, drama, repair = lateTaskOwner{}, lateDramaOwner{}, lateRepairOwner{}
	if _, err := options.Tasks("user", projectapp.TaskQuery{}); err != nil {
		t.Fatalf("late task owner: %v", err)
	}
	if err := options.EnsureDramaBudget("project"); err != nil {
		t.Fatalf("late drama owner: %v", err)
	}
	if !options.Repair(context.Background(), &model.Resource{}) {
		t.Fatal("late repair owner was not used")
	}
}

func TestProjectWriterForStoreBuildsFreshRuntimePerRepository(t *testing.T) {
	writer := WriterForStore(RuntimeOptions{
		CharacterLocker: &sync.Mutex{},
		Root:            &repository.Repository{},
	})
	first, err := writer(&repository.Repository{})
	if err != nil || first == nil {
		t.Fatalf("first runtime = (%v, %v)", first, err)
	}
	second, err := writer(&repository.Repository{})
	if err != nil || second == nil {
		t.Fatalf("second runtime = (%v, %v)", second, err)
	}
	if first == second {
		t.Fatal("writer reused one runtime across scoped repositories")
	}
	runtime, err := writer(nil)
	if runtime != nil || !errors.Is(err, projectapp.ErrUnavailable) {
		t.Fatalf("nil scoped repository = (%v, %v), want (nil, ErrUnavailable)", runtime, err)
	}
}
