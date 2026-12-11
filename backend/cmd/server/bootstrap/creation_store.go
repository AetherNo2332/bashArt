package bootstrap

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform/application"
	cpstore "yingce/backend/internal/creationplatform/store"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

func strictCanvasCommands(repo *repository.Repository, svc *Host) (*commands.Service, error) {
	host, err := newStep17CanvasHostForService(repo, svc)
	if err != nil {
		return nil, err
	}
	return host.strictCommands(repo)
}

func canvasComparable(doc commands.Document) commands.Document {
	out := commands.Document{}
	for k, v := range doc {
		switch k {
		case "updatedAt", "revision", "remoteContentHash":
		default:
			out[k] = v
		}
	}
	return out
}

type creationCanvas struct {
	svc      *Host
	validate func(string, json.RawMessage) error
}

func (h creationCanvas) TaskPrincipal(user string) (identity.Principal, error) {
	return h.svc.TaskPrincipal(user)
}
func (h creationCanvas) ValidateCanvasMediaAssets(user string, raw json.RawMessage) error {
	return h.validate(user, raw)
}

// Commands and Comparable bind the canvas wiring to the creation store without
// moving Host state into the store package.
func (h creationCanvas) Commands(repo *repository.Repository) (*commands.Service, error) {
	return strictCanvasCommands(repo, h.svc)
}
func (h creationCanvas) Comparable(doc commands.Document) commands.Document {
	return canvasComparable(doc)
}

func newCreationApplication(repo *repository.Repository, svc *Host, validate func(string, json.RawMessage) error) (*cp.Application, error) {
	if repo == nil || svc == nil || validate == nil {
		return nil, cp.ErrApplicationUnavailable
	}
	canvas := creationCanvas{svc: svc, validate: validate}
	store, err := cpstore.NewCreationStore(cpstore.CreationStoreOptions{
		Repository: repo, Principal: svc, Policy: svc.Platform(),
		Canvas: canvas, References: cpstore.NewResources(repo),
	})
	if err != nil {
		return nil, err
	}
	return cp.NewApplication(cp.ApplicationOptions{
		Store: store, Prepare: creationTasks{svc: svc, Runtime: func() *taskapp.Runtime { return svc.TaskApplication }},
		Secrets: svc, Policy: svc.Platform(), Canvas: canvas, Locker: svc.ResourceStorageLocker(),
		References: store.ReferenceService(), Wake: svc.WakeTaskDispatcher,
	})
}
