package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
	"yingce/backend/internal/repository"
)

type CreateProjectAssetFolderRequest struct {
	Name     string `json:"name"`
	ParentID string `json:"parentId"`
	Style    string `json:"style"`
	Theme    string `json:"theme"`
}

type UpdateProjectAssetFolderRequest struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
	Style    *string `json:"style"`
	Theme    *string `json:"theme"`
}

func (s *Service) ProjectAssetFolders(userID string, projectID string) ([]model.ProjectAssetFolder, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return nil, err
	}
	return s.repo.ProjectAssetFolders(projectID)
}

func (s *Service) CreateProjectAssetFolder(userID string, projectID string, req CreateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folders, err := s.repo.ProjectAssetFolders(projectID)
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	name, err := projectmod.ValidateAssetFolderName(req.Name)
	if err != nil {
		return model.ProjectAssetFolder{}, BadAuthRequest(err.Error())
	}
	parentID := strings.TrimSpace(req.ParentID)
	if err := projectmod.ValidateAssetFolderParent(folders, "", parentID); err != nil {
		return model.ProjectAssetFolder{}, BadAuthRequest(err.Error())
	}
	if projectmod.AssetFolderNameExists(folders, parentID, name, "") {
		return model.ProjectAssetFolder{}, BadAuthRequest("同级目录下已存在同名文件夹")
	}
	position := projectmod.NextAssetFolderPosition(folders, parentID)
	now := time.Now()
	style, err := projectmod.ValidateAssetFolderStyle(req.Style)
	if err != nil {
		return model.ProjectAssetFolder{}, BadAuthRequest(err.Error())
	}
	theme, err := projectmod.ValidateAssetFolderTheme(req.Theme)
	if err != nil {
		return model.ProjectAssetFolder{}, BadAuthRequest(err.Error())
	}
	folder := model.ProjectAssetFolder{ID: newID(), ProjectID: projectID, ParentID: parentID, Name: name, NameKey: projectmod.AssetFolderNameKey(name), Style: style, Theme: theme, Position: position, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.CreateProjectAssetFolder(&folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return model.ProjectAssetFolder{}, BadAuthRequest("同级目录下已存在同名文件夹")
		}
		return model.ProjectAssetFolder{}, err
	}
	return folder, nil
}

func (s *Service) UpdateProjectAssetFolder(userID string, projectID string, folderID string, req UpdateProjectAssetFolderRequest) (model.ProjectAssetFolder, error) {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folder, err := s.repo.ProjectAssetFolder(projectID, strings.TrimSpace(folderID))
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	folders, err := s.repo.ProjectAssetFolders(projectID)
	if err != nil {
		return model.ProjectAssetFolder{}, err
	}
	if req.Name != nil {
		name, nameErr := projectmod.ValidateAssetFolderName(*req.Name)
		if nameErr != nil {
			return model.ProjectAssetFolder{}, BadAuthRequest(nameErr.Error())
		}
		folder.Name = name
		folder.NameKey = projectmod.AssetFolderNameKey(name)
	}
	if req.ParentID != nil {
		parentID := strings.TrimSpace(*req.ParentID)
		if err := projectmod.ValidateAssetFolderParent(folders, folder.ID, parentID); err != nil {
			return model.ProjectAssetFolder{}, BadAuthRequest(err.Error())
		}
		if parentID != folder.ParentID {
			folder.ParentID = parentID
			folder.Position = projectmod.NextAssetFolderPosition(folders, parentID)
		}
	}
	if req.Style != nil {
		style, styleErr := projectmod.ValidateAssetFolderStyle(*req.Style)
		if styleErr != nil {
			return model.ProjectAssetFolder{}, BadAuthRequest(styleErr.Error())
		}
		folder.Style = style
	}
	if req.Theme != nil {
		theme, themeErr := projectmod.ValidateAssetFolderTheme(*req.Theme)
		if themeErr != nil {
			return model.ProjectAssetFolder{}, BadAuthRequest(themeErr.Error())
		}
		folder.Theme = theme
	}
	if projectmod.AssetFolderNameExists(folders, folder.ParentID, folder.Name, folder.ID) {
		return model.ProjectAssetFolder{}, BadAuthRequest("同级目录下已存在同名文件夹")
	}
	folder.UpdatedAt = time.Now()
	if err := s.repo.UpdateProjectAssetFolder(folder); err != nil {
		if isProjectAssetFolderNameConflict(err) {
			return model.ProjectAssetFolder{}, BadAuthRequest("同级目录下已存在同名文件夹")
		}
		return model.ProjectAssetFolder{}, err
	}
	return *folder, nil
}

func (s *Service) DeleteProjectAssetFolder(userID string, projectID string, folderID string) error {
	if _, err := s.repo.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	err := s.repo.DeleteProjectAssetFolder(projectID, strings.TrimSpace(folderID))
	if errors.Is(err, repository.ErrProjectAssetFolderNotEmpty) {
		return BadAuthRequest("文件夹非空，请先移动其中的素材和子文件夹")
	}
	return err
}

func (s *Service) resolveProjectAssetFolderID(projectID string, requested *string) (string, error) {
	if requested == nil || strings.TrimSpace(*requested) == "" {
		return "", nil
	}
	folderID := strings.TrimSpace(*requested)
	if _, err := s.repo.ProjectAssetFolder(projectID, folderID); err != nil {
		return "", BadAuthRequest("目标文件夹不存在或不属于当前素材库")
	}
	return folderID, nil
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
