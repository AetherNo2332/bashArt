package bootstrap

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// step17CanvasHost is a composition adapter, including when repo is an active tx.
// ModelRuntimeForStore and the storage lock come from the process authorities.
type legacyFixtureStep17CanvasHost struct {
	repo    *repository.Repository
	storage sync.Locker
	models  func(*repository.Repository) (*logicalmodel.Runtime, error)
}

var _ canvasapp.AgentDocumentPort = (*legacyFixtureStep17CanvasHost)(nil)

func legacyFixtureNewStep17CanvasHost(repo *repository.Repository, storage sync.Locker, models func(*repository.Repository) (*logicalmodel.Runtime, error)) (*legacyFixtureStep17CanvasHost, error) {
	if repo == nil || legacyFixtureStep17CanvasNil(storage) || models == nil {
		return nil, canvasapp.ErrUnavailable
	}
	return &legacyFixtureStep17CanvasHost{repo: repo, storage: storage, models: models}, nil
}

func (h *legacyFixtureStep17CanvasHost) ReadDocument(ctx context.Context, ownerID, canvasID string) (canvasapp.AgentDocumentSnapshot, error) {
	if h == nil || h.repo == nil || ctx == nil {
		return canvasapp.AgentDocumentSnapshot{}, canvasapp.ErrUnavailable
	}
	var out canvasapp.AgentDocumentSnapshot
	read := func(tx *repository.Repository) error {
		if _, err := legacyFixtureStep17CanvasPrincipal(ctx, tx, ownerID, canvasID, identity.CapabilityRead); err != nil {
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
		out = legacyFixtureStep17CanvasSnapshot(row, raw)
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
func legacyFixtureStep17CanvasPrincipal(ctx context.Context, tx *repository.Repository, ownerID, canvasID string, requested identity.Capability) (identity.Principal, error) {
	if tx == nil || ctx == nil {
		return identity.Principal{}, canvasapp.ErrUnavailable
	}
	user, err := tx.User(ownerID)
	if err != nil {
		return identity.Principal{}, err
	}
	facts, err := modelaccess.AccountFacts(user, modelaccess.DefaultCapabilities())
	if err != nil {
		return identity.Principal{}, err
	}
	principal, err := authz.NewFactory().User(facts)
	if err != nil {
		return identity.Principal{}, err
	}
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: tx})
	if err != nil {
		return identity.Principal{}, err
	}
	_, err = authorizer.Authorize(ctx, principal, requested, identity.ResourceRef{Kind: canvasadapter.KindCanvas, ID: canvasID})
	return principal, err
}

func legacyFixtureStep17CanvasSnapshot(row *model.CanvasProject, raw json.RawMessage) canvasapp.AgentDocumentSnapshot {
	return canvasapp.AgentDocumentSnapshot{
		OwnerID: row.UserID, CanvasID: row.ID, Title: row.Title, ProjectID: row.ProjectID,
		Revision: row.Revision, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Document: raw,
	}
}

func legacyFixtureStep17CanvasNil(value any) bool {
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
