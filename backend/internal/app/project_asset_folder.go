package app

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/repository"
)

// 资产的文件夹 CRUD 规则在 internal/project；这里的类型别名保持 HTTP 与 service
// 门面稳定，Service 只提供仓储端口并收敛业务错误。
type CreateProjectAssetFolderRequest = projectmod.CreateAssetFolderInput
type UpdateProjectAssetFolderRequest = projectmod.UpdateAssetFolderInput

func (s *Service) projectAssetFolders() *projectmod.AssetFolderService {
	return projectmod.NewAssetFolderService(projectAssetFolderStore{s: s})
}

func (s *Service) ProjectAssetFolders(userID string, projectID string) ([]model.ProjectAssetFolder, error) {
	folders, err := s.projectAssetFolders().List(userID, projectID)
	return folders, projectAssetFolderError(err)
}

func (s *Service) CreateProjectAssetFolder(userID string, projectID string, req CreateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.projectAssetFolders().Create(userID, projectID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Service) UpdateProjectAssetFolder(userID string, projectID string, folderID string, req UpdateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	folder, err := s.projectAssetFolders().Update(userID, projectID, folderID, req)
	return folder, projectAssetFolderError(err)
}

func (s *Service) DeleteProjectAssetFolder(userID string, projectID string, folderID string) error {
	return projectAssetFolderError(s.projectAssetFolders().Delete(userID, projectID, folderID))
}

func (s *Service) resolveProjectAssetFolderID(projectID string, requested *string) (string, error) {
	folderID, err := s.projectAssetFolders().ResolveID(projectID, requested)
	return folderID, projectAssetFolderError(err)
}

// projectAssetFolderError 把域内校验错误与存储端口归一冲突映射为 400；归属与存储错误原样返回。
func projectAssetFolderError(err error) error {
	var invalid *projectmod.ValidationError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &invalid):
		return BadAuthRequest(invalid.Error())
	case errors.Is(err, projectmod.ErrAssetFolderNameConflict):
		return BadAuthRequest("同级目录下已存在同名文件夹")
	case errors.Is(err, projectmod.ErrAssetFolderNotEmpty):
		return BadAuthRequest("文件夹非空，请先移动其中的素材和子文件夹")
	default:
		return err
	}
}

// projectAssetFolderStore 实现 project.AssetFolderStore：查询按用户过滤，唯一索引与
// 非空删除在这里归一为域内哨兵错误，域包不解释数据库错误文本。
type projectAssetFolderStore struct{ s *Service }

func (a projectAssetFolderStore) ProjectForUser(userID, projectID string) (*model.Project, error) {
	return a.s.repo.ProjectForUser(userID, projectID)
}

func (a projectAssetFolderStore) AssetFolders(projectID string) ([]model.ProjectAssetFolder, error) {
	return a.s.repo.ProjectAssetFolders(projectID)
}

func (a projectAssetFolderStore) AssetFolder(projectID, folderID string) (*model.ProjectAssetFolder, error) {
	return a.s.repo.ProjectAssetFolder(projectID, folderID)
}

func (a projectAssetFolderStore) CreateAssetFolder(folder *model.ProjectAssetFolder) error {
	if err := a.s.repo.CreateProjectAssetFolder(folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return projectmod.ErrAssetFolderNameConflict
		}
		return err
	}
	return nil
}

func (a projectAssetFolderStore) UpdateAssetFolder(folder *model.ProjectAssetFolder) error {
	if err := a.s.repo.UpdateProjectAssetFolder(folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return projectmod.ErrAssetFolderNameConflict
		}
		return err
	}
	return nil
}

func (a projectAssetFolderStore) DeleteAssetFolder(projectID, folderID string) error {
	err := a.s.repo.DeleteProjectAssetFolder(projectID, folderID)
	if errors.Is(err, repository.ErrProjectAssetFolderNotEmpty) {
		return projectmod.ErrAssetFolderNotEmpty
	}
	return err
}

func isProjectAssetFolderNameConflict(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "idx_project_asset_folders_sibling_name") || strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key")
}

func (s *Service) projectAssetSummary(userID string, projectID string, asset *model.Asset) (ProjectAssetSummary, error) {
	versions, err := s.repo.AssetVersions(asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	usages, err := s.repo.ProjectAssetUsageRoles(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	link, err := s.repo.ProjectAssetLink(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	storageKey, previewText, source, durationMs := projectmod.AssetPreview(asset.PayloadJSON)
	summary := ProjectAssetSummary{ID: asset.ID, Title: asset.Title, MediaType: asset.Kind, Category: asset.Category, Status: asset.Status, PrimaryVersionID: asset.PrimaryVersionID, VersionCount: len(versions), Usages: usages, FolderID: link.FolderID, Position: link.Position, StorageKey: storageKey, PreviewText: previewText, DurationMs: durationMs, UpdatedAt: asset.UpdatedAt, Source: source}
	if asset.Category == model.AssetCategoryCharacter && asset.PrimaryVersionID != "" {
		card, cardErr := s.characterCard(userID, asset)
		if cardErr != nil {
			return ProjectAssetSummary{}, cardErr
		}
		summary.Character = &card
	}
	if projectVisualCategory(asset.Category) && asset.PrimaryVersionID != "" {
		for _, version := range versions {
			if version.ID != asset.PrimaryVersionID {
				continue
			}
			var definition map[string]any
			if err := json.Unmarshal([]byte(version.DefinitionJSON), &definition); err != nil {
				return ProjectAssetSummary{}, err
			}
			if asset.Kind == "entity" || definition["prompt"] != nil {
				status := "missing"
				if asset.Kind == "image" && storageKey != "" {
					status = "ready"
				}
				summary.Visual = &ProjectAssetVisualSummary{Definition: definition, Status: status}
			}
			break
		}
	}
	return summary, nil
}
