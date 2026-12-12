package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type ProjectAssetVisualSummary struct {
	Definition json.RawMessage `json:"definition"`
	Status     string          `json:"status"`
}

type BindProjectAssetImageRequest struct {
	ResourceID        string `json:"resourceId"`
	ExpectedVersionID string `json:"expectedVersionId"`
}

func projectVisualCategory(category model.AssetCategory) bool {
	return category == model.AssetCategoryEnvironment || category == model.AssetCategoryProp
}

func (s *Runtime) BindProjectAssetImage(userID, projectID, assetID string, req BindProjectAssetImageRequest) (ProjectAssetSummary, error) {
	_, err := s.bindProjectAssetImage(userID, projectID, assetID, req, kernel.NewID())
	if errors.Is(err, ErrProjectAssetVersionChanged) {
		return ProjectAssetSummary{}, kernel.BadAuthRequest("资产版本已变化，请刷新后重新绑定图片")
	}
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	asset, err := s.store.AssetForUser(userID, assetID)
	if err != nil {
		return ProjectAssetSummary{}, err
	}
	return s.projectAssetSummary(userID, projectID, asset)
}

func (s *Runtime) bindProjectAssetImage(userID, projectID, assetID string, req BindProjectAssetImageRequest, operationID string) (bool, error) {
	asset, resource, err := s.projectImageBindingSource(userID, projectID, assetID, req, operationID)
	if err != nil || asset == nil {
		return false, err
	}
	current, err := s.store.AssetVersion(asset.PrimaryVersionID)
	if err != nil {
		return false, err
	}
	if current.AssetID != asset.ID {
		return false, kernel.BadAuthRequest("资产主版本不属于当前资产")
	}
	versions, err := s.store.AssetVersions(asset.ID)
	if err != nil {
		return false, err
	}
	nextNumber := current.Version + 1
	if len(versions) > 0 {
		nextNumber = versions[0].Version + 1
	}
	now := time.Now()
	version := model.AssetVersion{ID: kernel.NewID(), AssetID: asset.ID, Version: nextNumber, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: current.DefinitionJSON, Prompt: current.Prompt, Note: current.Note, CreatedAt: now, UpdatedAt: now}
	encoded, err := s.projectImagePayload(userID, asset, resource, version, now)
	if err != nil {
		return false, err
	}
	asset.Kind, asset.PayloadJSON, asset.PrimaryVersionID, asset.Status, asset.UpdatedAt = "image", string(encoded), version.ID, model.AssetVersionStatusConfirmed, now
	representation := model.AssetRepresentation{ID: kernel.NewID(), AssetVersionID: version.ID, TaskID: operationID, ResourceID: resource.ID, MediaType: "image", Role: "primary", MetadataJSON: "{}", CreatedAt: now}
	applied, err := s.store.CommitProjectAssetImage(projectID, req.ExpectedVersionID, asset, &version, &representation)
	if err != nil {
		// 多实例对同一任务收尾时只允许一个提交；其他实例按重放处理。
		existing, readErr := s.store.AssetRepresentationsForTask(operationID)
		if readErr == nil {
			for _, item := range existing {
				if item.Role == "primary" {
					return false, nil
				}
			}
		}
	}
	return applied, err
}

func (s *Runtime) finalizeProjectAssetImageTask(task model.Task, result map[string]interface{}) (bool, error) {
	if !strings.Contains(task.InputJSON, "project_asset_image") {
		return false, nil
	}
	decrypted, err := s.host.DecryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return false, err
	}
	var input struct {
		Metadata struct {
			Operation string `json:"operation"`
			AssetID   string `json:"projectAssetId"`
			VersionID string `json:"projectAssetVersionId"`
		} `json:"metadata"`
	}
	if err := decodeJSON([]byte(decrypted), &input); err != nil {
		return false, err
	}
	if input.Metadata.Operation != "project_asset_image" {
		return false, nil
	}
	if task.ProjectID == "" || input.Metadata.AssetID == "" || input.Metadata.VersionID == "" {
		return false, kernel.BadAuthRequest("场景与道具出图任务缺少资产或版本标识")
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return false, err
	}
	var output struct {
		Images []struct {
			ResourceID string `json:"resourceId"`
		} `json:"images"`
	}
	if err := decodeJSON(encoded, &output); err != nil {
		return false, err
	}
	if len(output.Images) != 1 || output.Images[0].ResourceID == "" {
		return false, kernel.BadAuthRequest("资产出图任务必须返回一张已保存图片")
	}
	applied, err := s.bindProjectAssetImage(task.UserID, task.ProjectID, input.Metadata.AssetID, BindProjectAssetImageRequest{ResourceID: output.Images[0].ResourceID, ExpectedVersionID: input.Metadata.VersionID}, task.ID)
	if errors.Is(err, ErrProjectAssetVersionChanged) {
		// 出图期间设定或图片已有新版本：保留任务产物，不覆盖新版本，也不重发收费请求。
		result["projectAssetImageStatus"] = "stale"
		return false, nil
	}
	if err == nil {
		result["projectAssetImageStatus"] = "bound"
	}
	return applied, err
}

func (s *Runtime) projectImageBindingSource(userID, projectID, assetID string, req BindProjectAssetImageRequest, operationID string) (*model.Asset, *model.Resource, error) {
	if strings.TrimSpace(req.ResourceID) == "" || strings.TrimSpace(req.ExpectedVersionID) == "" {
		return nil, nil, kernel.BadAuthRequest("图片资源与预期资产版本不能为空")
	}
	if _, err := s.store.ProjectForUser(userID, projectID); err != nil {
		return nil, nil, err
	}
	asset, err := s.store.AssetForUser(userID, assetID)
	if err != nil {
		return nil, nil, err
	}
	linked, err := s.store.ProjectAssetLinked(projectID, assetID)
	if err != nil {
		return nil, nil, err
	}
	if !linked || !projectVisualCategory(asset.Category) || (asset.Kind != "entity" && asset.Kind != "text" && asset.Kind != "image") {
		return nil, nil, kernel.BadAuthRequest("请选择当前项目的场景或道具图片资产")
	}
	representations, err := s.store.AssetRepresentationsForTask(operationID)
	if err != nil {
		return nil, nil, err
	}
	for _, representation := range representations {
		if representation.Role == "primary" {
			return nil, nil, nil
		}
	}
	if asset.PrimaryVersionID != req.ExpectedVersionID {
		return nil, nil, ErrProjectAssetVersionChanged
	}
	resource, err := s.projectBindingImageResource(userID, req.ResourceID)
	if err != nil {
		return nil, nil, err
	}
	return asset, resource, nil
}

func (s *Runtime) projectImagePayload(userID string, asset *model.Asset, resource *model.Resource, version model.AssetVersion, now time.Time) ([]byte, error) {
	// 在已有 payload 上更新媒体字段，保留标签、来源及其他非媒体元数据。
	var payload map[string]any
	if err := decodeJSON([]byte(asset.PayloadJSON), &payload); err != nil || payload == nil {
		return nil, kernel.BadAuthRequest("资产内容无效")
	}
	payload["kind"], payload["primaryVersionId"], payload["status"] = "image", version.ID, model.AssetVersionStatusConfirmed
	payload["coverUrl"], payload["updatedAt"] = assets.FileURL(resource.ID), now.Format(time.RFC3339Nano)
	payload["data"] = map[string]any{"dataUrl": assets.FileURL(resource.ID), "storageKey": "resource:" + resource.ID, "width": resource.Width, "height": resource.Height, "bytes": resource.Size, "mimeType": resource.MimeType}
	imageReferences, err := s.store.ProjectAssetImageReferences(userID, []string{asset.ID})
	if err != nil {
		return nil, err
	}
	history := []string{}
	seen := map[string]bool{}
	for _, ref := range imageReferences {
		key := "resource:" + ref.ResourceID
		if !seen[key] {
			history = append(history, key)
			seen[key] = true
		}
	}
	metadata, _ := payload["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["projectAssetImageHistory"] = history
	payload["metadata"] = metadata
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func (s *Runtime) projectBindingImageResource(userID, resourceID string) (*model.Resource, error) {
	resource, err := s.store.ResourceForUser(userID, resourceID)
	if err != nil {
		return nil, err
	}
	if resource == nil || resource.Kind != "image" || resource.Status != model.ResourceStatusReady || resource.Width <= 0 || resource.Height <= 0 || !strings.HasPrefix(resource.MimeType, "image/") {
		return nil, kernel.BadAuthRequest("图片资源未就绪或缺少有效图片尺寸")
	}
	return resource, nil
}
