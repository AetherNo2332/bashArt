package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/workbench"
)

var (
	ErrNotFound                   = errors.New("project object not found")
	ErrProjectNameConflict        = errors.New("project name conflict")
	ErrProjectHasActiveTasks      = errors.New("project has active tasks")
	ErrProjectAssetVersionChanged = errors.New("project asset version changed")
	ErrUnavailable                = errors.New("project runtime dependencies unavailable")
)

// Store preserves the atomic writes defined by each persistence port.
type Store interface {
	ProjectStore
	AssetStore
	CharacterStore
	WorkbenchStore
	WorkflowStore
	projectmod.AssetFolderStore
}

type TaskQuery struct {
	Limit         int
	ProjectID     string
	ActiveOnly    bool
	WorkbenchKind string
}

// Host supplies shared authorities and operations owned by other domains.
type Host interface {
	TasksWithOptions(string, TaskQuery) ([]taskmod.Summary, error)
	DecryptTaskInputJSON(string) (string, error)
	EnsureDramaCanvasBudget(string) error
	CharacterTaskLocker() sync.Locker
	ValidateCharacterRepresentationOrigin(userID, canvasID, nodeID, resourceID string) error
	RepairResourceDimensions(context.Context, *model.Resource)
	ClientAssetPayload(model.Asset) json.RawMessage
	Log(userID, taskID, level, message, detail string) error
}

type Runtime struct {
	store               Store
	host                Host
	folders             *projectmod.AssetFolderService
	characterTaskLocker sync.Locker
}

func NewRuntime(store Store, host Host) (*Runtime, error) {
	if isNil(store) || isNil(host) {
		return nil, ErrUnavailable
	}
	locker := host.CharacterTaskLocker()
	if isNil(locker) {
		return nil, ErrUnavailable
	}
	return &Runtime{store: store, host: host, folders: projectmod.NewAssetFolderService(store), characterTaskLocker: locker}, nil
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

type AssetImageReference struct{ AssetID, ResourceID string }
type AssetCountRow = workbench.AssetCountRow
type OverviewMetricRow = workbench.OverviewMetricRow
type OverviewUnitRow struct {
	model.ProjectUnit
	ShotCount      int64
	CandidateCount int64
	CanvasCount    int64
}
