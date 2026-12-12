package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type projectTestStore struct{ repo *repository.Repository }

var _ projectapp.Store = projectTestStore{}

type projectTestStoreFailure struct{ cause, domain error }

func (e projectTestStoreFailure) Error() string        { return e.cause.Error() }
func (e projectTestStoreFailure) Unwrap() error        { return e.cause }
func (e projectTestStoreFailure) Is(target error) bool { return target == e.domain }

func projectTestStoreError(err error) error {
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
	return projectTestStoreFailure{cause: err, domain: domain}
}

func (a projectTestStore) ValidateCanvasDocument(canvas *model.CanvasProject) error {
	_, _, err := a.repo.CanvasDocumentForProject(canvas)
	return projectTestStoreError(err)
}
func (a projectTestStore) CanvasProjectSnapshot(userID, canvasID string) (*model.CanvasProject, error) {
	canvas, _, _, err := a.repo.CanvasDocumentMap(userID, canvasID)
	return canvas, projectTestStoreError(err)
}
func (a projectTestStore) AssetFolders(projectID string) ([]model.ProjectAssetFolder, error) {
	rows, err := a.repo.ProjectAssetFolders(projectID)
	return rows, projectTestStoreError(err)
}
func (a projectTestStore) AssetFolder(projectID, folderID string) (*model.ProjectAssetFolder, error) {
	row, err := a.repo.ProjectAssetFolder(projectID, folderID)
	return row, projectTestStoreError(err)
}
func (a projectTestStore) CreateAssetFolder(folder *model.ProjectAssetFolder) error {
	return projectTestFolderError(a.repo.CreateProjectAssetFolder(folder))
}
func (a projectTestStore) UpdateAssetFolder(folder *model.ProjectAssetFolder) error {
	return projectTestFolderError(a.repo.UpdateProjectAssetFolder(folder))
}
func (a projectTestStore) DeleteAssetFolder(projectID, folderID string) error {
	err := a.repo.DeleteProjectAssetFolder(projectID, folderID)
	if errors.Is(err, repository.ErrProjectAssetFolderNotEmpty) {
		return projectTestStoreFailure{err, projectmod.ErrAssetFolderNotEmpty}
	}
	return projectTestStoreError(err)
}
func projectTestFolderError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "idx_project_asset_folders_sibling_name") || strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") {
		return projectTestStoreFailure{err, projectmod.ErrAssetFolderNameConflict}
	}
	return projectTestStoreError(err)
}

type projectTestHost struct {
	svc  *Host
	repo *repository.Repository
}

var projectTestCharacterLocker sync.Mutex

var _ projectapp.Host = projectTestHost{}

func (h projectTestHost) TasksWithOptions(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
	return h.svc.TasksWithOptions(userID, TaskListOptions{Limit: query.Limit, ProjectID: query.ProjectID, ActiveOnly: query.ActiveOnly, WorkbenchKind: query.WorkbenchKind})
}
func (h projectTestHost) DecryptTaskInputJSON(raw string) (string, error) {
	return h.svc.DecryptTaskInputJSON(raw)
}
func (h projectTestHost) EnsureDramaCanvasBudget(projectID string) error {
	if h.svc == nil || h.svc.DramaApplication == nil {
		return errors.New("drama runtime unavailable")
	}
	return h.svc.DramaApplication.CheckCanvasBudget(projectID)
}
func (h projectTestHost) CharacterTaskLocker() sync.Locker { return &projectTestCharacterLocker }
func (h projectTestHost) Log(userID, taskID, level, message, detail string) error {
	return h.svc.ProjectLog(userID, taskID, level, message, detail)
}
func (h projectTestHost) RepairResourceDimensions(ctx context.Context, resource *model.Resource) {
	h.svc.RepairResourceDimensions(ctx, resource)
}
func (h projectTestHost) ClientAssetPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetPayload(asset)
}

// Origin checks stay with the canvas host; no canvas document enters project ports.
func (h projectTestHost) ValidateCharacterRepresentationOrigin(userID, canvasID, nodeID, resourceID string) error {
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

func attachProjectTestRuntime(t *testing.T, svc *Host) *Host {
	t.Helper()
	runtime, err := projectapp.NewRuntime(projectTestStore{repo: svc.repo}, projectTestHost{svc: svc, repo: svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	svc.ProjectRuntime = runtime
	svc.ProjectLegacy = projectmod.NewService(svc.repo)
	return svc
}
func finalizeProjectImageForTest(t *testing.T, svc *Host, task model.Task, result map[string]any) (bool, error) {
	t.Helper()
	raw, err := json.Marshal(result)
	if err != nil {
		return false, err
	}
	finalized, err := svc.ProjectRuntime.FinalizeProjectAssetImageTask(task, raw)
	if err != nil {
		return false, err
	}
	var updated map[string]json.RawMessage
	if err := json.Unmarshal(finalized.Result, &updated); err != nil {
		return false, err
	}
	if status, exists := updated["projectAssetImageStatus"]; exists {
		var value string
		if err := json.Unmarshal(status, &value); err != nil {
			return false, err
		}
		result["projectAssetImageStatus"] = value
	}
	return finalized.Applied, nil
}
func projectRawFieldForTest(t *testing.T, raw json.RawMessage, key string) string {
	t.Helper()
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := json.Unmarshal(value[key], &text); err != nil {
		t.Fatal(err)
	}
	return text
}
