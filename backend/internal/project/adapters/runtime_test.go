package adapters

import (
	"errors"
	"sync"
	"testing"

	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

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
