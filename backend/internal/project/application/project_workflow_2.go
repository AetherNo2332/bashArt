package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
	"yingce/backend/internal/transcode"
)

func (s *Runtime) validateWorkflowStepCompletion(projectID string, instance *model.WorkflowInstance, step *model.WorkflowStepInstance) error {
	if instance == nil || strings.TrimSpace(instance.UnitID) == "" {
		return nil
	}
	unit, err := s.store.ProjectUnit(projectID, instance.UnitID)
	if err != nil {
		return err
	}
	switch step.StepKey {
	case "story":
		if strings.TrimSpace(unit.SourceText) == "" {
			return kernel.BadAuthRequest("章节正文为空，不能完成剧情阶段")
		}
	case "assets":
		candidates, candidateErr := s.store.ProjectAssetCandidates(projectID)
		if candidateErr != nil {
			return candidateErr
		}
		for _, candidate := range candidates {
			if candidate.UnitID == instance.UnitID && candidate.Status == "pending_confirmation" {
				return kernel.BadAuthRequest("仍有待确认资产，不能完成资产拆分阶段")
			}
		}
	case "storyboard", "previz", "video", "delivery":
		return s.validateWorkflowShotCompletion(projectID, instance.UnitID, step.StepKey)

	}
	return nil
}

func (s *Runtime) RegisterTaskOutputFromTask(task model.Task) error {
	if strings.TrimSpace(task.ProjectID) == "" || task.Status != model.TaskStatusSucceeded {
		return nil
	}
	if strings.TrimSpace(task.InputJSON) == "" {
		return nil
	}
	decrypted, err := s.host.DecryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return err
	}
	var input workflowTaskInput
	if err := decodeJSON([]byte(decrypted), &input); err != nil {
		return err
	}
	input.applyMetadata()
	if strings.TrimSpace(input.ResourceID) == "" {
		input.ResourceID, input.MediaType = taskOutputResource(task.ResultJSON, task.Type)
	}
	if strings.TrimSpace(input.MediaType) == "" && strings.TrimSpace(input.ResourceID) != "" {
		input.MediaType = taskOutputMediaType(task.Type)
	}
	if strings.TrimSpace(input.WorkflowStepID) == "" {
		return nil
	}
	projectID := strings.TrimSpace(input.DomainProjectID)
	if projectID == "" {
		if _, projectErr := s.store.ProjectForUser(task.UserID, task.ProjectID); projectErr == nil {
			projectID = task.ProjectID
		}
	}
	if projectID == "" {
		return errors.New("任务未提供短剧项目 ID，无法登记产物")
	}
	if strings.TrimSpace(input.ResourceID) != "" && strings.TrimSpace(input.AssetVersionID) == "" && strings.TrimSpace(input.ShotID) != "" {
		assetVersionID, assetErr := s.ensureGeneratedProjectAsset(task, projectID, input.ShotID, input.ResourceID, input.MediaType)
		if assetErr != nil {
			return assetErr
		}
		input.AssetVersionID = assetVersionID
	}
	_, err = s.RegisterTaskOutput(task.UserID, projectID, input.WorkflowStepID, RegisterTaskOutputRequest{TaskID: task.ID, CanvasID: input.CanvasID, UnitID: input.UnitID, ShotID: input.ShotID, ShotRevisionID: input.ShotRevisionID, ArtifactType: input.ArtifactType, AssetVersionID: input.AssetVersionID, ResourceID: input.ResourceID, MediaType: input.MediaType, Role: input.Role, MetadataJSON: input.MetadataJSON, OutputJSON: task.ResultJSON})
	return err
}

func taskOutputMediaType(taskType string) string {
	return taskmod.OutputMediaType(taskType)
}

func taskOutputResource(raw string, taskType string) (string, string) {
	return taskmod.OutputResource(raw, taskType)
}

func findTaskOutputResource(value any, mediaType string) (string, string) {
	return taskmod.FindOutputResource(value, mediaType)
}

func (s *Runtime) ensureGeneratedProjectAsset(task model.Task, projectID string, shotID string, resourceID string, mediaType string) (string, error) {
	representations, err := s.store.AssetRepresentationsForTask(task.ID)
	if err != nil {
		return "", err
	}
	for _, representation := range representations {
		if representation.Role == "output" && representation.ResourceID == resourceID && representation.AssetVersionID != "" {
			return representation.AssetVersionID, nil
		}
	}
	resource, err := s.store.ResourceForUser(task.UserID, resourceID)
	if err != nil {
		return "", err
	}
	if resource.Status != model.ResourceStatusReady {
		return "", kernel.BadAuthRequest("生成资源尚未就绪，无法登记项目素材")
	}
	shot, err := s.store.ShotForProject(projectID, shotID)
	if err != nil {
		return "", err
	}
	now := time.Now()
	assetID := workflowGeneratedEntityID("asset", task.ID)
	versionID := workflowGeneratedEntityID("version", task.ID)
	label := "图片"
	if mediaType == "video" {
		label = "视频"
	}
	title := strings.TrimSpace(shot.Title)
	if title == "" {
		title = "镜头产物"
	}
	title += " · " + label
	// 尺寸未知时先补探测已保存的文件；仍未知就如实写 0，不再伪造 1×1。
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), transcode.ProbeTimeout)
	s.host.RepairResourceDimensions(probeCtx, resource)
	cancelProbe()
	resourceURL := "/api/resources/" + resourceID + "/file"
	data := map[string]any{
		"storageKey": "resource:" + resourceID,
		"mimeType":   resource.MimeType,
		"bytes":      resource.Size,
		"width":      max(resource.Width, 0),
		"height":     max(resource.Height, 0),
	}
	if mediaType == "image" {
		data["dataUrl"] = resourceURL
	} else {
		data["url"] = resourceURL
		if resource.DurationMs > 0 {
			data["durationMs"] = resource.DurationMs
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"id": assetID, "kind": mediaType, "category": model.AssetCategoryMaterial, "status": model.AssetVersionStatusConfirmed,
		"primaryVersionId": versionID, "title": title, "coverUrl": resourceURL, "tags": []string{},
		"createdAt": now.UTC().Format(time.RFC3339Nano), "updatedAt": now.UTC().Format(time.RFC3339Nano),
		"data": data, "metadata": map[string]any{"source": "short-drama-workflow", "taskId": task.ID, "shotId": shot.ID, "projectIds": []string{projectID}},
	})
	asset := &model.Asset{ID: assetID, UserID: task.UserID, Kind: mediaType, Category: model.AssetCategoryMaterial, Status: model.AssetVersionStatusConfirmed, PrimaryVersionID: versionID, Title: title, PayloadJSON: string(payload), CreatedAt: now, UpdatedAt: now}
	version := &model.AssetVersion{ID: versionID, AssetID: assetID, Version: 1, Status: model.AssetVersionStatusConfirmed, DefinitionJSON: "{}", Prompt: task.Prompt, Note: "工作流生成产物", CreatedAt: now, UpdatedAt: now}
	folderID, err := s.resolveProjectAssetFolderID(projectID, nil)
	if err != nil {
		return "", err
	}
	position, err := s.store.NextProjectAssetPosition(projectID, folderID)
	if err != nil {
		return "", err
	}
	link := &model.ProjectAssetLink{ID: kernel.NewID(), ProjectID: projectID, AssetID: assetID, FolderID: folderID, Position: position, CreatedAt: now}
	if err := s.store.UpsertAsset(asset); err != nil {
		return "", err
	}
	if _, err := s.store.LinkProjectAsset(asset, version, link); err != nil {
		return "", err
	}
	return versionID, nil
}

func workflowGeneratedEntityID(namespace string, taskID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(namespace) + ":" + strings.TrimSpace(taskID)))
	return hex.EncodeToString(sum[:16])
}

func (s *Runtime) validateWorkflowShotCompletion(projectID, unitID, stepKey string) error {
	shots, shotErr := s.store.ProjectShots(projectID)
	if shotErr != nil {
		return shotErr
	}
	unitShots := make([]model.Shot, 0, len(shots))
	for _, shot := range shots {
		if shot.UnitID == unitID {
			unitShots = append(unitShots, shot)
		}
	}
	if len(unitShots) == 0 {
		return kernel.BadAuthRequest("当前章节还没有分镜，不能完成本阶段")
	}
	if stepKey == "storyboard" {
		for _, shot := range unitShots {
			if strings.TrimSpace(shot.CurrentRevisionID) == "" {
				return kernel.BadAuthRequest("存在没有分镜版本的镜头，不能完成分镜阶段")
			}
		}
		return nil
	}
	return s.validateWorkflowArtifactCompletion(projectID, unitID, stepKey, unitShots)
}

func (s *Runtime) validateWorkflowArtifactCompletion(projectID, unitID, stepKey string, unitShots []model.Shot) error {
	artifactType := "action_board"
	if stepKey == "video" || stepKey == "delivery" {
		artifactType = "video"
	}
	artifacts, artifactErr := s.store.ProjectShotArtifacts(projectID)
	if artifactErr != nil {
		return artifactErr
	}
	readyShots := make(map[string]struct{}, len(unitShots))
	for _, artifact := range artifacts {
		if artifact.UnitID == unitID && artifact.Type == artifactType && artifact.Selected && artifact.Status == "ready" {
			readyShots[artifact.ShotID] = struct{}{}
		}
	}
	if len(readyShots) != len(unitShots) {
		if artifactType == "action_board" {
			return kernel.BadAuthRequest("仍有镜头缺少已通过的动作预演，不能完成本阶段")
		}
		return kernel.BadAuthRequest("仍有镜头缺少可交付视频，不能完成本阶段")
	}
	return nil
}

type workflowTaskInput struct {
	WorkflowStepID  string         `json:"workflowStepId"`
	DomainProjectID string         `json:"domainProjectId"`
	CanvasID        string         `json:"canvasId"`
	UnitID          string         `json:"unitId"`
	ShotID          string         `json:"shotId"`
	ShotRevisionID  string         `json:"shotRevisionId"`
	ArtifactType    string         `json:"artifactType"`
	AssetVersionID  string         `json:"assetVersionId"`
	ResourceID      string         `json:"resourceId"`
	MediaType       string         `json:"mediaType"`
	Role            string         `json:"role"`
	MetadataJSON    string         `json:"metadataJson"`
	Metadata        map[string]any `json:"metadata"`
}

func (input *workflowTaskInput) applyMetadata() {
	fields := []struct {
		target *string
		key    string
	}{
		{&input.WorkflowStepID, "workflowStepId"},
		{&input.DomainProjectID, "domainProjectId"},
		{&input.AssetVersionID, "assetVersionId"},
		{&input.CanvasID, "canvasId"},
		{&input.UnitID, "unitId"},
		{&input.ShotID, "shotId"},
		{&input.ShotRevisionID, "shotRevisionId"},
		{&input.ArtifactType, "artifactType"},
		{&input.ResourceID, "resourceId"},
		{&input.MediaType, "mediaType"},
		{&input.Role, "role"},
	}
	for _, field := range fields {
		if *field.target == "" {
			*field.target, _ = input.Metadata[field.key].(string)
		}
	}
	if input.MetadataJSON == "" {
		if metadata, ok := input.Metadata["artifactMetadata"]; ok {
			if encoded, err := json.Marshal(metadata); err == nil {
				input.MetadataJSON = string(encoded)
			}
		}
	}
}
