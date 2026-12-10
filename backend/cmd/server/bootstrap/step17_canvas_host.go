package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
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
	var out canvasapp.AgentDocumentSnapshot
	read := func(tx *repository.Repository) error {
		if _, err := step17CanvasPrincipal(ctx, tx, ownerID, canvasID, identity.CapabilityRead); err != nil {
			return err
		}
		row, _, doc, err := tx.CanvasDocumentMap(ownerID, canvasID)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		out = step17CanvasSnapshot(row, raw)
		return nil
	}
	var err error
	if h.repo.InTransaction() {
		err = read(h.repo.WithContext(ctx))
	} else {
		err = h.repo.CanvasReadTransaction(ctx, read)
	}
	return out, err
}

// Principal facts and target authorization both use the exact transaction store.
func step17CanvasPrincipal(ctx context.Context, tx *repository.Repository, ownerID, canvasID string, requested identity.Capability) (identity.Principal, error) {
	if tx == nil || ctx == nil {
		return identity.Principal{}, canvasapp.ErrUnavailable
	}
	user, err := tx.User(ownerID)
	if err != nil {
		return identity.Principal{}, err
	}
	facts, err := modelaccess.AccountFacts(user, modelaccess.DefaultCapabilities())
	if err != nil {
		return identity.Principal{}, step17CanvasPrincipalError(err)
	}
	principal, err := authz.NewFactory().User(facts)
	if err != nil {
		return identity.Principal{}, step17CanvasPrincipalError(err)
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: tx})
	if err != nil {
		return identity.Principal{}, err
	}
	_, err = authorizer.Authorize(ctx, principal, requested, identity.ResourceRef{Kind: canvasadapter.KindCanvas, ID: canvasID})
	return principal, err
}

func step17CanvasPrincipalError(err error) error {
	if errors.Is(err, modelaccess.ErrAccountRequired) || errors.Is(err, modelaccess.ErrUnsupportedRole) || errors.Is(err, authz.ErrInvalidUserFacts) || errors.Is(err, authz.ErrAccountNotActive) {
		return kernel.WrapAppError(403, "当前账号无法访问画布", err)
	}
	return err
}

func step17CanvasSnapshot(row *model.CanvasProject, raw json.RawMessage) canvasapp.AgentDocumentSnapshot {
	return canvasapp.AgentDocumentSnapshot{
		OwnerID: row.UserID, CanvasID: row.ID, Title: row.Title, ProjectID: row.ProjectID,
		Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Document: raw,
	}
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
