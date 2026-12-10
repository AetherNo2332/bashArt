package bootstrap

import (
	"context"
	"encoding/json"
	"sync"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	projectstore "yingce/backend/internal/project/store"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
)

type step15ProjectHost struct {
	repo              *repository.Repository
	tasks             func(string, projectapp.TaskQuery) ([]taskmod.Summary, error)
	decrypt           func(string) (string, error)
	ensureDramaBudget func(string) error
	characterLocker   sync.Locker
	log               func(string, string, string, string, string) error
	repair            func(context.Context, *model.Resource) bool
}

var _ projectapp.Host = step15ProjectHost{}

func (h step15ProjectHost) TasksWithOptions(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
	if h.tasks == nil {
		return nil, projectapp.ErrUnavailable
	}
	return h.tasks(userID, query)
}
func (h step15ProjectHost) DecryptTaskInputJSON(raw string) (string, error) {
	if h.decrypt == nil {
		return "", projectapp.ErrUnavailable
	}
	return h.decrypt(raw)
}
func (h step15ProjectHost) EnsureDramaCanvasBudget(projectID string) error {
	if h.ensureDramaBudget == nil {
		return projectapp.ErrUnavailable
	}
	return h.ensureDramaBudget(projectID)
}
func (h step15ProjectHost) CharacterTaskLocker() sync.Locker {
	return h.characterLocker
}
func (h step15ProjectHost) Log(userID, taskID, level, message, detail string) error {
	if h.log == nil {
		return projectapp.ErrUnavailable
	}
	return h.log(userID, taskID, level, message, detail)
}
func (h step15ProjectHost) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	if h.repair != nil {
		h.repair(ctx, resource)
	}
}
func (h step15ProjectHost) ClientAssetPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetPayload(asset)
}

// Origin checks stay with the canvas host; no canvas document enters project ports.
func (h step15ProjectHost) ValidateCharacterRepresentationOrigin(userID, canvasID, nodeID, resourceID string) error {
	canvasProject, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil || nodeID == "" {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	raw, err := h.repo.CanvasDocumentJSON(canvasProject)
	if err != nil {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	var document struct {
		Nodes []struct {
			ID       string `json:"id"`
			Metadata struct {
				StorageKey string `json:"storageKey"`
			} `json:"metadata"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	for _, node := range document.Nodes {
		if node.ID == nodeID {
			if node.Metadata.StorageKey == "resource:"+resourceID {
				return nil
			}
			break
		}
	}
	return kernel.BadAuthRequest("角色形象来源节点与资源不一致")
}

func composeProjectRuntime(store projectapp.Store, ports projectapp.Host) (*projectapp.Runtime, error) {
	if store == nil || ports == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectapp.NewRuntime(store, ports)
}

func newStep15ProjectRuntime(repo *repository.Repository, svc *Host) (*projectapp.Runtime, error) {
	if repo == nil || svc == nil {
		return nil, projectapp.ErrUnavailable
	}
	host := step15ProjectHost{
		repo: repo,
		tasks: func(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
			return svc.TasksWithOptions(userID, service.TaskListOptions{Limit: query.Limit, ProjectID: query.ProjectID, ActiveOnly: query.ActiveOnly, WorkbenchKind: query.WorkbenchKind})
		},
		decrypt:           svc.ProjectDecryptTaskInputJSON,
		ensureDramaBudget: svc.ProjectEnsureDramaCanvasBudget,
		characterLocker:   svc.ProjectCharacterTaskLocker(),
		log:               svc.ProjectLog,
		repair:            svc.RepairResourceDimensions,
	}
	return composeProjectRuntime(projectstore.New(repo), host)
}

// The transaction store changes; the process-wide host authorities remain shared.
func newStep15ProjectWriterForStore(svc *Host) func(*repository.Repository) (*projectapp.Runtime, error) {
	return func(scoped *repository.Repository) (*projectapp.Runtime, error) {
		return newStep15ProjectRuntime(scoped, svc)
	}
}
