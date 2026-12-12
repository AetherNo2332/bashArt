package bootstrap

import (
	"context"
	"reflect"
	"sync"

	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/repository"
)

// step17CanvasHost is a composition adapter, including when repo is an active tx.
// ModelRuntimeForStore and the storage lock come from the process authorities.
type step17CanvasHost struct {
	repo    *repository.Repository
	storage sync.Locker
	models  func(*repository.Repository) (*logicalmodel.Runtime, error)
}

var _ canvasapp.AgentDocumentPort = (*step17CanvasHost)(nil)

func newStep17CanvasHost(repo *repository.Repository, storage sync.Locker, models func(*repository.Repository) (*logicalmodel.Runtime, error)) (*step17CanvasHost, error) {
	if repo == nil || step17CanvasNil(storage) || models == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return &step17CanvasHost{repo: repo, storage: storage, models: models}, nil
}

func (h *step17CanvasHost) ReadDocument(ctx context.Context, ownerID, canvasID string) (canvasapp.AgentDocumentSnapshot, error) {
	if h == nil || h.repo == nil || ctx == nil {
		return canvasapp.AgentDocumentSnapshot{}, canvasapp.ErrUnavailable
	}
	return runops.ReadAgentDocument(h.repo, ctx, ownerID, canvasID)
}

// Principal facts and target authorization both use the exact transaction store.
func step17CanvasPrincipal(ctx context.Context, tx *repository.Repository, ownerID, canvasID string, requested identity.Capability) (identity.Principal, error) {
	return runops.CanvasPrincipal(ctx, tx, ownerID, canvasID, requested)
}

func step17CanvasPrincipalError(err error) error {
	return runops.CanvasPrincipalError(err)
}

func step17CanvasNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
