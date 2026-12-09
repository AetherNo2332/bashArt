package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

func (s *Service) BrowserTaskMediaKey(userID, taskID, outputID string) (string, error) {
	if assets.ValidID(outputID) != outputID || outputID == "" || userID == "" {
		return "", NotFound("作品不存在")
	}
	task, err := s.userMediaTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", NotFound("作品不存在")
	}
	if err != nil {
		return "", err
	}
	descriptor := taskmod.TaskMediaOutput(task.ResultJSON, outputID)
	if task.Status != model.TaskStatusSucceeded || descriptor == nil {
		return "", NotFound("作品不存在")
	}
	if state, err := s.repo.TaskMediaState(userID, task.ID, outputID); err != nil {
		return "", err
	} else if state != "" {
		return "", assets.AccessError(410, "media_delivery_expired", "作品仅保留本机缓存或已清理")
	}
	master, err := s.settingsEncryptionKey()
	if err != nil {
		return "", err
	}
	if _, err := assets.TaskMediaPayload(master, userID, taskID, *descriptor, time.Now()); err != nil {
		return "", assets.AccessError(410, "media_delivery_expired", "作品交付地址已失效")
	}
	key, err := assets.TaskMediaDeliveryKey(master, userID, taskID, outputID)
	if err != nil {
		return "", errors.New("作品交付密钥不可用")
	}
	return base64.RawURLEncoding.EncodeToString(key), nil
}

func generationMediaAssetID(taskID string, index int) string {
	return taskmod.GenerationMediaAssetID(taskID, index)
}

func (s *Service) userMediaTask(userID, taskID string) (*model.Task, error) {
	rows, err := s.repo.TasksForControlOwnerIDs(string(identity.OwnerUser), userID, []string{taskID})
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	return &rows[0], nil
}

func (s *Service) TaskMediaScopes(userID, taskID string) (assets.MediaSyncScopes, error) {
	task, err := s.userMediaTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return assets.MediaSyncScopes{}, NotFound("作品不存在")
	}
	if err != nil {
		return assets.MediaSyncScopes{}, err
	}
	return s.mediaSyncScopes(task)
}

func (s *Service) mediaSyncScopes(task *model.Task) (assets.MediaSyncScopes, error) {
	if task.ProjectID == "" && task.CanvasID == "" {
		return assets.MediaSyncScopes{}, nil
	}
	canvas, err := s.repo.CanvasProjectForUser(task.UserID, firstNonEmpty(task.CanvasID, task.ProjectID))
	if err == nil {
		return assets.MediaSyncScopes{CanvasID: canvas.ID, ProjectID: canvas.ProjectID}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return assets.MediaSyncScopes{}, err
	}
	if task.ProjectID == "" || task.ProjectID == task.CanvasID {
		return assets.MediaSyncScopes{}, nil
	}
	project, err := s.repo.ProjectForUser(task.UserID, task.ProjectID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return assets.MediaSyncScopes{}, nil
	}
	if err != nil {
		return assets.MediaSyncScopes{}, err
	}
	return assets.MediaSyncScopes{ProjectID: project.ID}, nil
}

func (s *Service) TaskMediaSyncRule(userID, taskID string, rule assets.MediaSyncRule, update bool) (*bool, error) {
	key, err := rule.SettingKey(userID)
	if err != nil {
		return nil, BadAuthRequest("媒体同步范围无效")
	}
	task, err := s.userMediaTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("媒体同步范围不存在")
	}
	if err != nil {
		return nil, err
	}
	allowed, err := s.taskMediaSyncScopeAllowed(task, rule)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, NotFound("媒体同步范围不存在")
	}
	if update {
		return &rule.Enabled, s.repo.SaveSystemSetting(&model.SystemSetting{Key: key, ValueJSON: strconv.FormatBool(rule.Enabled), UpdatedAt: time.Now()})
	}
	return s.readMediaSyncRule(key)
}

func (s *Service) taskMediaSyncScopeAllowed(task *model.Task, rule assets.MediaSyncRule) (bool, error) {
	if rule.Scope == assets.MediaSyncResource {
		return task.Status == model.TaskStatusSucceeded && taskmod.TaskMediaOutput(task.ResultJSON, rule.ID) != nil, nil
	}
	scopes, err := s.mediaSyncScopes(task)
	return scopes.Includes(rule), err
}

func (s *Service) TaskMediaSyncBatch(userID, taskID string, rule assets.MediaSyncRule, after string) (assets.MediaSyncBatch, error) {
	batch := assets.MediaSyncBatch{Items: []assets.MediaSyncItem{}}
	if rule.Scope == assets.MediaSyncResource || assets.ValidID(after) != after {
		return batch, BadAuthRequest("媒体同步范围无效")
	}
	if _, err := s.TaskMediaSyncRule(userID, taskID, rule, false); err != nil {
		return batch, err
	}
	var projectID, canvasID string
	if rule.Scope == assets.MediaSyncProject {
		projectID = rule.ID
	} else {
		canvasID = rule.ID
	}
	const pageSize = 40
	rows, err := s.repo.MediaSyncTasks(userID, projectID, canvasID, after, pageSize)
	if err != nil {
		return batch, err
	}
	for _, row := range rows {
		scopes, err := s.mediaSyncScopes(&row)
		if err != nil {
			return batch, err
		}
		if !scopes.Includes(rule) {
			continue
		}
		for _, id := range taskmod.TaskMediaOutputIDs(row.ResultJSON) {
			state, err := s.repo.TaskMediaState(userID, row.ID, id)
			if err != nil {
				return batch, err
			}
			if state != assets.MediaStateCleaned {
				batch.Items = append(batch.Items, assets.MediaSyncItem{TaskID: row.ID, OutputID: id})
			}
		}
	}
	if len(rows) == pageSize {
		batch.NextCursor = rows[len(rows)-1].ID
	}
	return batch, nil
}

func (s *Service) readMediaSyncRule(key string) (*bool, error) {
	setting, err := s.repo.SystemSettingOptional(key)
	if err != nil || setting == nil {
		return nil, err
	}
	var value bool
	if err := json.Unmarshal([]byte(setting.ValueJSON), &value); err != nil {
		return nil, err
	}
	return &value, nil
}

func (s *Service) taskMediaSyncEnabled(task *model.Task, outputID string) (bool, error) {
	scopes, err := s.mediaSyncScopes(task)
	if err != nil {
		return false, err
	}
	var values [3]*bool
	for i, rule := range scopes.Rules(outputID) {
		if rule.ID == "" {
			continue
		}
		key, err := rule.SettingKey(task.UserID)
		if err != nil {
			return false, err
		}
		values[i], err = s.readMediaSyncRule(key)
		if err != nil {
			return false, err
		}
	}
	return assets.ResolveMediaSync(values[0], values[1], values[2]), nil
}

func (s *Service) MirrorTaskMedia(userID, taskID, outputID string, file io.ReadSeeker, size int64) (*assets.MediaDescriptor, error) {
	task, err := s.userMediaTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, NotFound("作品不存在")
	}
	if err != nil {
		return nil, err
	}
	if task.Status != model.TaskStatusSucceeded || taskmod.TaskMediaOutput(task.ResultJSON, outputID) == nil {
		return nil, NotFound("作品不存在")
	}
	if state, err := s.repo.TaskMediaState(userID, task.ID, outputID); err != nil {
		return nil, err
	} else if state == assets.MediaStateCleaned {
		return nil, assets.AccessError(410, "media_cleaned", "作品已被用户清理")
	}
	enabled, err := s.taskMediaSyncEnabled(task, outputID)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, Forbidden("媒体云同步未开启")
	}
	if file == nil || size <= 0 {
		return nil, BadAuthRequest("请选择需要补传的图片")
	}
	mimeType, err := detectUploadedMimeType(file)
	if err != nil || uploadedResourceKind(mimeType) != "image" || !assets.InlineMediaType(mimeType) {
		return nil, BadAuthRequest("补传内容必须是有效的图片")
	}
	resource, err := s.uploadResourceFile(userID, "", "generated-image", size, "image", 0, 0, 0, file, assets.MediaMirrorUploadKey(task.ID, outputID))
	if errors.Is(err, repository.ErrTaskMediaCleaned) {
		return nil, assets.AccessError(410, "media_cleaned", "作品已被用户清理")
	}
	if err != nil {
		return nil, err
	}
	descriptor := assets.StoredMediaDescriptor(resource)
	return &descriptor, nil
}

func (s *Service) TaskMediaMirror(userID, taskID, outputID string, remove bool, keepLocal ...bool) (*assets.MediaDescriptor, error) {
	task, err := s.userMediaTask(userID, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (task.Status != model.TaskStatusSucceeded || taskmod.TaskMediaOutput(task.ResultJSON, outputID) == nil)) {
		return nil, NotFound("作品不存在")
	}
	if err != nil {
		return nil, err
	}
	state, err := s.repo.TaskMediaState(userID, task.ID, outputID)
	if err != nil {
		return nil, err
	}
	if state == assets.MediaStateCleaned {
		return cleanedTaskMedia(outputID), nil
	}
	resource, err := s.resourceForUploadKey(userID, assets.MediaMirrorUploadKey(task.ID, outputID))
	if err != nil {
		return nil, err
	}
	if !remove {
		if resource == nil || resource.Status != model.ResourceStatusReady || resource.IngestMode != model.ResourceIngestModeDirectMirror {
			return nil, nil
		}
		descriptor := assets.StoredMediaDescriptor(resource)
		return &descriptor, nil
	}
	keep := len(keepLocal) > 0 && keepLocal[0]
	if err := s.removeTaskMediaMirror(userID, task.ID, outputID, keep, resource); err != nil {
		return nil, err
	}
	if !keep {
		return cleanedTaskMedia(outputID), nil
	}
	return nil, nil
}

func cleanedTaskMedia(outputID string) *assets.MediaDescriptor {
	return &assets.MediaDescriptor{Origin: assets.MediaOriginCleaned, ResourceID: outputID}
}

func (s *Service) collectAssetDeletionResources(asset model.Asset, resourceIDs map[string]struct{}) error {
	if err := collectOwnedAssetDocumentReferences(asset.PayloadJSON, resourceIDs); err != nil {
		return BadAuthRequest("素材数据无法解析，已停止删除以避免误删文件")
	}
	if taskID := assets.GenerationAssetTaskID(asset); taskID != "" {
		resource, err := s.resourceForUploadKey(asset.UserID, assets.MediaMirrorUploadKey(taskID, asset.ID))
		if err != nil {
			return err
		}
		if resource != nil && resource.Status == model.ResourceStatusReady && resource.IngestMode == model.ResourceIngestModeDirectMirror {
			resourceIDs[resource.ID] = struct{}{}
		}
	}
	return nil
}

func (s *Service) DirectOutputMediaState(userID, outputID, taskID string) (assets.TaskMediaState, error) {
	state := assets.TaskMediaState{}
	if assets.ValidID(outputID) != outputID || outputID == "" {
		return state, NotFound("作品不存在")
	}
	if taskID == "" {
		task, err := s.repo.TaskForDirectOutput(userID, outputID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return state, NotFound("作品不存在")
		}
		if err != nil {
			return state, err
		}
		taskID = task.ID
	}
	descriptor, err := s.TaskMediaMirror(userID, taskID, outputID, false)
	if err != nil || descriptor != nil {
		return assets.TaskMediaState{TaskID: taskID, Descriptor: descriptor}, err
	}
	value, err := s.repo.TaskMediaState(userID, taskID, outputID)
	if err == nil && value == assets.MediaStateCleaned {
		descriptor = cleanedTaskMedia(outputID)
	}
	return assets.TaskMediaState{TaskID: taskID, Descriptor: descriptor, LocalOnly: value == assets.MediaStateLocalOnly}, err
}

func (s *Service) removeTaskMediaMirror(userID, taskID, outputID string, keepLocal bool, resource *model.Resource) error {
	if resource != nil && (resource.IngestMode != model.ResourceIngestModeDirectMirror || resource.Status != model.ResourceStatusReady) {
		return resourceUploadInProgress()
	}
	var jobs []model.ResourceDeletionJob
	if resource != nil {
		shared, err := s.repo.ResourceStorageReferenceCount(resource, []string{resource.ID})
		if err != nil {
			return err
		}
		if shared == 0 {
			jobs = resourceDeletionJobs(userID, map[string]*model.Resource{resourceStorageIdentity(resource): resource})
		}
	}
	if err := s.repo.DeleteTaskMediaMirror(userID, taskID, outputID, keepLocal, resource, jobs); err != nil {
		if errors.Is(err, repository.ErrResourceCleanupStillReferenced) {
			return BadAuthRequest("云端副本仍被引用")
		}
		if errors.Is(err, repository.ErrResourceCleanupSetChanged) {
			return resourceUploadInProgress()
		}
		return err
	}
	if len(jobs) != 0 {
		s.runWorkerTask(func() { s.drainResourceDeletionJobs(len(jobs)) })
	}
	return nil
}

func (s *Service) mediaTaskProject(task *model.Task) (string, error) {
	value, err := taskmod.MediaTaskProject(s.repo, task)
	return value, taskRuleError(err)
}

func (s *Service) AudioOutputDurationMs(task model.Task) (int64, error) {
	return taskmod.AudioOutputDuration(s.repo, task)
}

func (s *Service) registerRecoveredMediaAssets(task model.Task) error {
	return taskRuleError(taskmod.RegisterRecoveredMediaAssets(s.repo, mediaAssetHost{service: s}, task))
}

// mediaAssetHost 把检查点解密、资源策略与项目链接接到 task 的媒体素材端口。
type mediaAssetHost struct{ service *Service }

func (h mediaAssetHost) DecodeCheckpoint(value *model.Task) (*taskmod.MediaCheckpoint, error) {
	return h.service.decodeMediaCheckpoint(value)
}

func (h mediaAssetHost) ResourcePolicy() (RuntimeResourcePolicy, error) {
	policy, err := h.service.Platform().RuntimePolicy()
	return policy.Resource, err
}

func (h mediaAssetHost) LinkAssetToProject(asset *model.Asset, projectID string, now time.Time) error {
	return h.service.linkAssetToProject(asset, projectID, now)
}

func (s *Service) linkAssetToProject(asset *model.Asset, projectID string, now time.Time) error {
	position, err := s.repo.NextProjectAssetPosition(projectID, "")
	if err != nil {
		return err
	}
	_, err = s.repo.LinkProjectAsset(asset, nil, &model.ProjectAssetLink{ID: newID(), ProjectID: projectID, AssetID: asset.ID, Position: position, CreatedAt: now})
	return err
}

func (s *Service) planBrowserTaskMedia(ctx context.Context, task *model.Task, config providerConfig, mode string, refs []protocol.MediaReference) (map[string]interface{}, bool, error) {
	eligible, err := s.browserTaskMediaEligible(task, mode)
	if err != nil || !eligible {
		return nil, false, err
	}
	items := make([]map[string]any, 0, len(refs))
	for index, ref := range refs {
		if ref.DataURL != "" {
			return nil, false, nil
		}
		id := taskmod.GenerationMediaAssetID(task.ID, index)
		sync, err := s.taskMediaSyncEnabled(task, id)
		if err != nil || sync {
			return nil, false, err
		}
		candidate := assets.MediaCandidate{UpstreamURL: ref.URL, MimeType: ref.MIMEType, RequiresHeaders: provider.SameProviderOrigin(config.BaseURL, ref.URL)}
		plan := s.taskWorker().media.Plan(ctx, candidate, true, time.Now())
		if plan.Direct == nil {
			return nil, false, nil
		}
		descriptor, err := s.sealTaskMedia(task, assets.MediaDescriptor{ResourceID: id, MimeType: ref.MIMEType}, *plan.Direct)
		if err != nil {
			return nil, true, err
		}
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		items = append(items, map[string]any{"mediaDescriptor": descriptor})
	}
	return map[string]any{"mode": mode, "images": items}, true, nil
}

func (s *Service) browserTaskMediaEligible(task *model.Task, mode string) (bool, error) {
	if mode != "image" || task.Type != "canvas_image" || task.TargetID != "" || task.AgentRunID != "" || task.ConsumerKind != "" || task.WorkbenchKind != "" || task.CreationSubmissionID != nil {
		return false, nil
	}
	input, err := s.decryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return false, err
	}
	var request struct {
		WorkflowStepID string `json:"workflowStepId"`
		Metadata       struct {
			BrowserMediaV1 bool   `json:"browserMediaV1"`
			WorkflowStepID string `json:"workflowStepId"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(input), &request) != nil || !request.Metadata.BrowserMediaV1 || request.WorkflowStepID != "" || request.Metadata.WorkflowStepID != "" {
		return false, nil
	}
	if task.ProjectID != "" || task.CanvasID != "" {
		scopes, err := s.mediaSyncScopes(task)
		return scopes.CanvasID != "", err
	}
	return true, nil
}
