package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
)

type step15ProjectStore struct{ repo *repository.Repository }

var _ projectapp.Store = step15ProjectStore{}

type step15ProjectStoreFailure struct{ cause, domain error }

func (e step15ProjectStoreFailure) Error() string        { return e.cause.Error() }
func (e step15ProjectStoreFailure) Unwrap() error        { return e.cause }
func (e step15ProjectStoreFailure) Is(target error) bool { return target == e.domain }

func step15ProjectStoreError(err error) error {
	var domain error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		domain = projectapp.ErrNotFound
	case errors.Is(err, repository.ErrProjectNameConflict):
		domain = projectapp.ErrProjectNameConflict
	case errors.Is(err, repository.ErrProjectHasActiveTasks):
		domain = projectapp.ErrProjectHasActiveTasks
	case errors.Is(err, repository.ErrProjectAssetVersionChanged):
		domain = projectapp.ErrProjectAssetVersionChanged
	default:
		return err
	}
	return step15ProjectStoreFailure{cause: err, domain: domain}
}

func (a step15ProjectStore) ValidateCanvasDocument(canvas *model.CanvasProject) error {
	_, _, err := a.repo.CanvasDocumentForProject(canvas)
	return step15ProjectStoreError(err)
}
func (a step15ProjectStore) CanvasProjectSnapshot(userID, canvasID string) (*model.CanvasProject, error) {
	canvas, _, _, err := a.repo.CanvasDocumentMap(userID, canvasID)
	return canvas, step15ProjectStoreError(err)
}
func (a step15ProjectStore) AssetFolders(projectID string) ([]model.ProjectAssetFolder, error) {
	rows, err := a.repo.ProjectAssetFolders(projectID)
	return rows, step15ProjectStoreError(err)
}
func (a step15ProjectStore) AssetFolder(projectID, folderID string) (*model.ProjectAssetFolder, error) {
	row, err := a.repo.ProjectAssetFolder(projectID, folderID)
	return row, step15ProjectStoreError(err)
}
func (a step15ProjectStore) CreateAssetFolder(folder *model.ProjectAssetFolder) error {
	return step15ProjectFolderError(a.repo.CreateProjectAssetFolder(folder))
}
func (a step15ProjectStore) UpdateAssetFolder(folder *model.ProjectAssetFolder) error {
	return step15ProjectFolderError(a.repo.UpdateProjectAssetFolder(folder))
}
func (a step15ProjectStore) DeleteAssetFolder(projectID, folderID string) error {
	err := a.repo.DeleteProjectAssetFolder(projectID, folderID)
	if errors.Is(err, repository.ErrProjectAssetFolderNotEmpty) {
		return step15ProjectStoreFailure{err, projectmod.ErrAssetFolderNotEmpty}
	}
	return step15ProjectStoreError(err)
}
func step15ProjectFolderError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "idx_project_asset_folders_sibling_name") || strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") {
		return step15ProjectStoreFailure{err, projectmod.ErrAssetFolderNameConflict}
	}
	return step15ProjectStoreError(err)
}

type step15ProjectHost struct {
	svc  *service.Service
	repo *repository.Repository
}

var _ projectapp.Host = step15ProjectHost{}

func (h step15ProjectHost) TasksWithOptions(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
	return h.svc.TasksWithOptions(userID, service.TaskListOptions{Limit: query.Limit, ProjectID: query.ProjectID, ActiveOnly: query.ActiveOnly, WorkbenchKind: query.WorkbenchKind})
}
func (h step15ProjectHost) DecryptTaskInputJSON(raw string) (string, error) {
	return h.svc.ProjectDecryptTaskInputJSON(raw)
}
func (h step15ProjectHost) EnsureDramaCanvasBudget(projectID string) error {
	return h.svc.ProjectEnsureDramaCanvasBudget(projectID)
}
func (h step15ProjectHost) CharacterTaskLocker() sync.Locker {
	return h.svc.ProjectCharacterTaskLocker()
}
func (h step15ProjectHost) Log(userID, taskID, level, message, detail string) error {
	return h.svc.ProjectLog(userID, taskID, level, message, detail)
}
func (h step15ProjectHost) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	h.svc.RepairResourceDimensions(ctx, resource)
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

func newStep15ProjectRuntime(repo *repository.Repository, svc *service.Service) (*projectapp.Runtime, error) {
	if repo == nil || svc == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectapp.NewRuntime(step15ProjectStore{repo: repo}, step15ProjectHost{svc: svc, repo: repo})
}

// The transaction store changes; the process-wide host authorities remain shared.
func newStep15ProjectWriterForStore(svc *service.Service) func(*repository.Repository) (*projectapp.Runtime, error) {
	return func(scoped *repository.Repository) (*projectapp.Runtime, error) {
		return newStep15ProjectRuntime(scoped, svc)
	}
}
