package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectmod "yingce/backend/internal/project"
)

const (
	AssetSourceUploaded = "uploaded"
	AssetSourceCanvas   = "canvas"
)

type LinkProjectAssetRequest struct {
	AssetID  string  `json:"assetId"`
	Category string  `json:"category"`
	FolderID *string `json:"folderId"`
	// Title 媒体导入场景下由前端携带原始文件名；已有资产时忽略。
	Title string `json:"title"`
	// Source 仅媒体导入合成时生效：uploaded（默认）或 canvas（画布产物自动同步）。
	Source string `json:"source"`
}

type UpdateProjectAssetRequest struct {
	Category *string `json:"category"`
	FolderID *string `json:"folderId"`
}

type CreateAssetVersionRequest struct {
	Prompt         string `json:"prompt"`
	DefinitionJSON string `json:"definitionJson"`
	Note           string `json:"note"`
}

type ProjectAssetSummary struct {
	ID               string                     `json:"id"`
	Title            string                     `json:"title"`
	MediaType        string                     `json:"mediaType"`
	Category         model.AssetCategory        `json:"category"`
	Status           model.AssetVersionStatus   `json:"status"`
	PrimaryVersionID string                     `json:"primaryVersionId,omitempty"`
	VersionCount     int                        `json:"versionCount"`
	Usages           []string                   `json:"usages"`
	FolderID         string                     `json:"folderId,omitempty"`
	Position         int                        `json:"position"`
	StorageKey       string                     `json:"storageKey,omitempty"`
	DurationMs       int64                      `json:"durationMs,omitempty"`
	PreviewText      string                     `json:"previewText,omitempty"`
	UpdatedAt        time.Time                  `json:"updatedAt"`
	Source           string                     `json:"source,omitempty"`
	Character        *CharacterCardSummary      `json:"character,omitempty"`
	Visual           *ProjectAssetVisualSummary `json:"visual,omitempty"`
}

type ProjectAssetFilter struct {
	Category  string
	MediaType string
	Status    string
	Usage     string
}

type ConfirmProjectAssetCandidateRequest struct {
	AssetID string `json:"assetId"`
}

func (s *Runtime) FilterProjectAssets(userID string, projectID string, filter ProjectAssetFilter) ([]ProjectAssetSummary, error) {
	assets, err := s.ProjectAssets(userID, projectID)
	if err != nil {
		return nil, err
	}
	result := make([]ProjectAssetSummary, 0, len(assets))
	for _, asset := range assets {
		if filter.Category != "" && string(asset.Category) != filter.Category {
			continue
		}
		if filter.MediaType != "" && asset.MediaType != filter.MediaType {
			continue
		}
		if filter.Status != "" && string(asset.Status) != filter.Status {
			continue
		}
		if filter.Usage != "" && !containsString(asset.Usages, filter.Usage) {
			continue
		}
		result = append(result, asset)
	}
	return result, nil
}

func (s *Runtime) ProjectAssets(userID string, projectID string) ([]ProjectAssetSummary, error) {
	assets, err := s.store.ProjectAssets(userID, projectID)
	if err != nil {
		return nil, err
	}
	result := make([]ProjectAssetSummary, 0, len(assets))
	for _, asset := range assets {
		summary, summaryErr := s.projectAssetSummary(userID, projectID, &asset)
		if summaryErr != nil {
			return nil, summaryErr
		}
		result = append(result, summary)
	}
	return result, nil
}

func (s *Runtime) LinkProjectAsset(userID string, projectID string, req LinkProjectAssetRequest) (ProjectAssetSummary, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetSummary{}, err
	}
	assetID := strings.TrimSpace(req.AssetID)
	source := strings.TrimSpace(req.Source)
	if source != AssetSourceCanvas {
		source = AssetSourceUploaded
	}
	asset, err := s.store.AssetForUser(userID, assetID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ProjectAssetSummary{}, err
	}
	if asset == nil {
		// 媒体导入只落 resources 表；首次链接时按资源元数据合成资产记录，
		// 避免“资源存在但无资产记录”导致导入永远失败。
		asset, err = s.assetFromUploadedResource(userID, assetID, req.Title, source)
		if err != nil {
			return ProjectAssetSummary{}, err
		}
	}
	category := model.AssetCategory(strings.TrimSpace(req.Category))
	if category == "" {
		category = asset.Category
	}
	if err := projectmod.AssignableAssetCategory(category, asset.Category); err != nil {
		return ProjectAssetSummary{}, kernel.BadAuthRequest(err.Error())
	}
	folderID, err := s.resolveProjectAssetFolderID(projectID, req.FolderID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	linked, err := s.store.ProjectAssetLinked(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	if linked {
		return s.projectAssetSummary(userID, projectID, asset)
	}
	now := time.Now()
	asset.Category = category
	if asset.Status == "" {
		asset.Status = model.AssetVersionStatusConfirmed
	}
	versions, err := s.store.AssetVersions(asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	var initialVersion *model.AssetVersion
	if len(versions) == 0 {
		version := model.AssetVersion{ID: kernel.NewID(), AssetID: asset.ID, Version: 1, Status: asset.Status, DefinitionJSON: "{}", CreatedAt: now, UpdatedAt: now}
		initialVersion = &version
		asset.PrimaryVersionID = version.ID
		versions = append(versions, version)
	}
	asset.UpdatedAt = now
	position, err := s.store.NextProjectAssetPosition(projectID, folderID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	link := model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: projectID, AssetID: asset.ID, FolderID: folderID, Position: position, CreatedAt: now}
	created, err := s.store.LinkProjectAsset(asset, initialVersion, &link)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	if !created {
		current, currentErr := s.store.AssetForUser(userID, asset.ID)
		if currentErr != nil {
			return ProjectAssetSummary{}, currentErr
		}
		return s.projectAssetSummary(userID, projectID, current)
	}
	return s.projectAssetSummary(userID, projectID, asset)
}

func (s *Runtime) assetFromUploadedResource(userID string, resourceID string, title string, source string) (*model.Asset, error) {
	resource, err := s.store.ResourceForUser(userID, resourceID)
	if err != nil {
		return nil, err
	}
	if resource.Kind == "" {
		return nil, kernel.BadAuthRequest("资源缺少媒体类型，无法导入")
	}
	payload, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"storageKey": "resource:" + resource.ID,
			"mimeType":   resource.MimeType,
			"kind":       resource.Kind,
			"bytes":      resource.Size,
			"width":      resource.Width,
			"height":     resource.Height,
			"durationMs": resource.DurationMs,
			"status":     resource.Status,
			"mediaType":  resource.Kind,
			"source":     source,
		},
	})
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = mediaTitleFallback(resource)
	}
	asset := &model.Asset{
		ID:          resource.ID,
		UserID:      userID,
		Kind:        resource.Kind,
		Category:    model.NormalizeAssetCategory("", resource.Kind),
		Status:      model.AssetVersionStatusConfirmed,
		Title:       title,
		PayloadJSON: string(payload),
		CreatedAt:   resource.CreatedAt,
		UpdatedAt:   resource.UpdatedAt,
	}
	asset.PayloadJSON = string(s.host.ClientAssetPayload(*asset))
	// 不在此预落库：资产创建交给 LinkProjectAsset 的事务统一提交，
	// 事务失败时与链接一起回滚，避免留下“有资产无链接”的孤儿记录。
	return asset, nil
}

func mediaTitleFallback(resource *model.Resource) string {
	base := "未命名" + resource.Kind
	if resource.Width > 0 && resource.Height > 0 {
		base += fmt.Sprintf(" %dx%d", resource.Width, resource.Height)
	}
	return base
}

func (s *Runtime) UnlinkProjectAsset(userID string, projectID string, assetID string) error {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return err
	}
	asset, err := s.store.AssetForUser(userID, assetID)
	if err != nil {
		return err
	}
	if asset.Category == model.AssetCategoryCharacter {
		canvases, canvasErr := s.store.ProjectCanvasDocuments(userID, projectID)
		if canvasErr != nil {
			return canvasErr
		}
		for _, canvas := range canvases {
			rawCanvas, err := s.store.CanvasDocumentJSON(&canvas)
			if err == nil {
				var referenced bool
				if referenced, err = canvasReferencesCharacterAsset(string(rawCanvas), assetID); err == nil && referenced {
					return kernel.BadAuthRequest("角色仍被项目画布引用，请先删除对应角色卡节点")
				}
			}
			if err != nil {
				return kernel.BadAuthRequest("画布数据格式错误，无法确认角色引用")
			}
		}
	}
	references, err := s.store.ProjectAssetShotReferenceCount(projectID, assetID)
	if err != nil {
		return err
	}
	if references > 0 {
		return kernel.BadAuthRequest("素材仍被项目镜头引用，请先解除镜头用途")
	}
	if err := s.store.DeleteProjectAssetLink(projectID, assetID); err != nil {
		return err
	}
	return s.store.BumpProjectRevision(projectID)
}

func canvasReferencesCharacterAsset(payloadJSON string, assetID string) (bool, error) {
	var payload struct {
		Nodes []struct {
			Metadata struct {
				WorkflowKind     string `json:"workflowKind"`
				CharacterAssetID string `json:"characterAssetId"`
			} `json:"metadata"`
		} `json:"nodes"`
	}
	if err := decodeJSON([]byte(payloadJSON), &payload); err != nil {
		return false, err
	}
	for _, node := range payload.Nodes {
		if node.Metadata.WorkflowKind == "character" && node.Metadata.CharacterAssetID == assetID {
			return true, nil
		}
	}
	return false, nil
}

func (s *Runtime) UpdateProjectAsset(userID string, projectID string, assetID string, req UpdateProjectAssetRequest) (ProjectAssetSummary, error) {
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return ProjectAssetSummary{}, err
	}
	asset, err := s.store.AssetForUser(userID, strings.TrimSpace(assetID))
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	linked, err := s.store.ProjectAssetLinked(projectID, asset.ID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	if !linked {
		return ProjectAssetSummary{}, kernel.BadAuthRequest("素材尚未加入当前项目")
	}
	if req.Category != nil && req.FolderID != nil {
		return ProjectAssetSummary{}, kernel.BadAuthRequest("一次只能修改素材分类或所在文件夹")
	}
	if req.Category != nil {
		category := model.AssetCategory(strings.TrimSpace(*req.Category))
		if err := projectmod.AssignableAssetCategory(category, asset.Category); err != nil {
			return ProjectAssetSummary{}, kernel.BadAuthRequest(err.Error())
		}
		asset.Category = category
		asset.UpdatedAt = time.Now()
		if err := s.store.UpdateAssetDomain(asset); err != nil {
			return ProjectAssetSummary{}, err
		}
		if err := s.store.BumpProjectRevision(projectID); err != nil {
			return ProjectAssetSummary{}, err
		}
	} else if req.FolderID != nil {
		folderID, folderErr := s.resolveProjectAssetFolderID(projectID, req.FolderID)
		if folderErr != nil {
			return ProjectAssetSummary{}, folderErr
		}
		position, positionErr := s.store.NextProjectAssetPosition(projectID, folderID)
		if positionErr != nil {
			return ProjectAssetSummary{}, positionErr
		}
		if err := s.store.MoveProjectAsset(projectID, asset.ID, folderID, position); err != nil {
			return ProjectAssetSummary{}, err
		}
	} else {
		return ProjectAssetSummary{}, kernel.BadAuthRequest("没有可更新的素材字段")
	}
	return s.projectAssetSummary(userID, projectID, asset)
}
