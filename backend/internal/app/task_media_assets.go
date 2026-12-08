package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	taskmod "yingce/backend/internal/task"
)

func (s *Service) BrowserTaskMediaKey(userID, taskID, outputID string) (string, error) {
	if assets.ValidID(outputID) != outputID || outputID == "" || userID == "" {
		return "", NotFound("作品不存在")
	}
	task, err := s.Task(userID, taskID)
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
	policy, err := h.service.RuntimePolicy()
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
	if mode != "image" || task.Type != "canvas_image" || task.ProjectID != "" || task.CanvasID != "" || task.TargetID != "" || task.AgentRunID != "" || task.ConsumerKind != "" || task.WorkbenchKind != "" || task.CreationSubmissionID != nil {
		return nil, false, nil
	}
	input, err := s.decryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return nil, false, err
	}
	var request struct {
		Metadata struct {
			BrowserMediaV1 bool `json:"browserMediaV1"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(input), &request) != nil || !request.Metadata.BrowserMediaV1 {
		return nil, false, nil
	}
	items := make([]map[string]any, 0, len(refs))
	for index, ref := range refs {
		if ref.DataURL != "" {
			return nil, false, nil
		}
		candidate := assets.MediaCandidate{UpstreamURL: ref.URL, MimeType: ref.MIMEType, RequiresHeaders: provider.SameProviderOrigin(config.BaseURL, ref.URL)}
		plan := s.taskWorker().media.Plan(ctx, candidate, true, time.Now())
		if plan.Direct == nil {
			return nil, false, nil
		}
		id := taskmod.GenerationMediaAssetID(task.ID, index)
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
