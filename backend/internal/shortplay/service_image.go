package shortplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/assets"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// 参考图出图 job：页面与 Agent 工具都只入队，提交、轮询与回写都在这里。
// 任务提交才是计费单位，所以 job 与任务分开。

// QueueAssetImages 按筛选条件批量入队出图，返回三档计数。
func (s *Service) QueueAssetImages(userID, idOrProject string, req QueueAssetImagesRequest) (ImageQueueResult, error) {
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return ImageQueueResult{}, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return ImageQueueResult{}, err
	}
	wanted := make(map[int]bool, len(req.AssetIDs))
	for _, id := range req.AssetIDs {
		wanted[id] = true
	}
	kind := strings.TrimSpace(req.Kind)
	result := ImageQueueResult{JobIDs: []string{}}
	for _, asset := range rows {
		if len(wanted) > 0 && !wanted[asset.ID] {
			result.Skipped++
			continue
		}
		if kind != "" && asset.Kind != kind {
			result.Skipped++
			continue
		}
		if asset.Locked || (req.OnlyMissing && asset.ImageStatus != "") || (req.OnlyFailed && asset.ImageStatus != ImageFailed) {
			result.Skipped++
			continue
		}
		job := &model.ShortplayJob{
			ID:          s.newID(),
			ShortplayID: owner.ID,
			Kind:        JobAssetImage,
			Status:      JobQueued,
			DedupeKey:   JobDedupeKey(JobAssetImage, owner.ID+"|"+strconv.Itoa(asset.ID)),
			PayloadJSON: AssetImageJobPayload{AssetID: asset.ID}.Encode(),
		}
		existing, created, enqueueErr := s.store.EnqueueShortplayJob(job)
		if enqueueErr != nil {
			return ImageQueueResult{}, enqueueErr
		}
		if created {
			result.Queued++
			result.JobIDs = append(result.JobIDs, job.ID)
			continue
		}
		if existing != nil {
			result.Reused++
			result.JobIDs = append(result.JobIDs, existing.ID)
		}
	}
	return result, nil
}

// TickAssetImages 推进至多若干条出图 job：先收口已提交任务，再领取新排队。
func (s *Service) TickAssetImages(ctx context.Context) {
	if !s.canDispatch(ctx) {
		return
	}
	for i := 0; i < ExtractPerTick; i++ {
		if !s.canDispatch(ctx) {
			return
		}
		job, err := s.takeOrphanedJob(ctx, JobAssetImage)
		if err != nil {
			slog.Warn("shortplay asset image orphan recovery failed", "error", err)
			return
		}
		if job == nil {
			job, err = s.store.RunningShortplayJob(JobAssetImage)
			if err != nil {
				slog.Warn("shortplay asset image running lookup failed", "error", err)
				return
			}
		}
		if job == nil {
			if !s.canDispatch(ctx) {
				return
			}
			job, err = s.store.ClaimShortplayJob(JobAssetImage)
			if err != nil {
				slog.Warn("shortplay asset image claim failed", "error", err)
				return
			}
		}
		if job == nil {
			return
		}
		run := s.RunAssetImageJob(ctx, job)
		if run.Status == "" {
			if strings.TrimSpace(job.TaskID) == "" {
				if err := s.store.ReleaseShortplayJob(job.ID); err != nil {
					slog.Warn("shortplay asset image release failed", "jobId", job.ID, "error", err)
				}
			}
			continue
		}
		if err := s.FinishJob(job, run.Status, run.LastError, run.Payload); err != nil {
			slog.Warn("shortplay asset image finish failed", "jobId", job.ID, "error", err)
		}
	}
}

// RunAssetImageJob 执行一轮：未提交就提交，已提交就读结果回写。
func (s *Service) RunAssetImageJob(ctx context.Context, job *model.ShortplayJob) JobRun {
	owner, project, asset, err := s.imageJobTargets(job)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	if strings.TrimSpace(job.TaskID) == "" {
		return s.submitAssetImage(project, owner, job, asset)
	}
	return s.applyAssetImage(project, owner, job, asset)
}

// imageJobTargets 读出作品、容器行与目标资产；任何缺失都让 job 明确失败。
func (s *Service) imageJobTargets(job *model.ShortplayJob) (*model.Shortplay, *model.Project, *model.ShortplayAsset, error) {
	payload := ParseAssetImageJob(job.PayloadJSON)
	if payload.AssetID <= 0 {
		return nil, nil, nil, errors.New("出图任务缺少资产序号")
	}
	owner, err := s.store.ShortplayByID(job.ShortplayID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, nil, errors.New("短剧不存在或已删除")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	project, err := s.store.ProjectForUser(owner.UserID, owner.ProjectID)
	if err != nil {
		return nil, nil, nil, errors.New("作品容器行不存在，无法提交出图任务")
	}
	asset, err := s.store.ShortplayAssetByID(owner.ID, payload.AssetID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, nil, fmt.Errorf("资产 %d 不属于这部短剧", payload.AssetID)
	}
	if err != nil {
		return nil, nil, nil, err
	}
	return owner, project, asset, nil
}

func (s *Service) submitAssetImage(project *model.Project, owner *model.Shortplay, job *model.ShortplayJob, asset *model.ShortplayAsset) JobRun {
	if asset.Locked {
		return JobRun{Status: JobFailed, LastError: "资产「" + asset.Name + "」的参考图已锁定，自动出图跳过；要重做先解除锁定"}
	}
	settings := ParseSettings(owner.SettingsJSON).Normalized()
	prompt, appearance, operation, parent, err := s.imagePrompt(owner, asset, settings)
	if err != nil {
		if errors.Is(err, errImagePending) {
			return JobRun{}
		}
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	choice, err := s.imageModel(owner, asset.Kind)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	ratio := AssetImageRatio(settings.Settings.Assets, asset.Kind)
	request := s.runtime.ImageRequest(choice, ratio, settings.Settings.Assets.ResolutionFor(asset.Kind))
	if request.Issue != "" {
		return JobRun{Status: JobFailed, LastError: request.Issue}
	}
	config := map[string]any{"count": "1"}
	request.Apply(config)
	input := AssetImageTaskInput(choice, prompt, config, TaskMetadata{
		Source: "shortplay_asset_image", DomainProjectID: project.ID,
		ShortplayID: owner.ID, JobID: job.ID, AssetID: asset.ID,
	})
	sourceImageID := 0
	if parent != nil {
		reference, refErr := s.assetImageReference(project.UserID, parent.ImageResourceID)
		if refErr != nil {
			return JobRun{Status: JobFailed, LastError: refErr.Error()}
		}
		input["referenceImages"] = []any{reference}
		sourceImageID = parent.CurrentImageID
	}
	payload := AssetImageJobPayload{AssetID: asset.ID, SourceImageID: sourceImageID, Prompt: prompt, Appearance: appearance}
	rawInput, err := json.Marshal(input)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交出图任务失败：" + err.Error()}
	}
	_, err = s.submitTaskForJob(job, project.UserID, TaskRequest{
		ProjectID:      project.ID,
		Type:           "canvas_image",
		Operation:      operation,
		Prompt:         prompt,
		LogicalModelID: choice.LogicalModelID,
		Model:          choice.ModelKey,
		Input:          rawInput,
	}, payload.Encode())
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交出图任务失败：" + err.Error()}
	}
	job.LastError = ""
	return JobRun{}
}

// errImagePending 表示本轮不排队（父图在换或尚未就绪），下一轮再看。
var errImagePending = errors.New("父资产参考图尚未就绪，等待下一轮")

// imagePrompt 渲染一次出图提示词；衍生形象以父资产当前图为底模。
func (s *Service) imagePrompt(owner *model.Shortplay, asset *model.ShortplayAsset, settings Settings) (string, string, string, *model.ShortplayAsset, error) {
	appearance := firstNonEmpty(asset.Appearance, asset.DisplayDescription(), asset.Name)
	prompt := production.CastImagePrompt(settings.Settings.Assets, asset.Kind, asset.Name, appearance, settings.Settings.StylePrompt, "")
	if asset.DerivedFrom == 0 {
		return prompt, appearance, cp.DeriveImageOperation(0), nil, nil
	}
	parent, err := s.store.ShortplayAssetByID(owner.ID, asset.DerivedFrom)
	if errors.Is(err, ErrNotFound) {
		return "", "", "", nil, errors.New("父资产已删除，无法生成衍生形象；请重新创建这套形象")
	}
	if err != nil {
		return "", "", "", nil, err
	}
	if parent.ImageStatus == ImageQueued || parent.ImageStatus == ImageRunning {
		return "", "", "", nil, errImagePending
	}
	if parent.CurrentImageID == 0 || strings.TrimSpace(parent.ImageResourceID) == "" {
		if parent.ImageStatus == ImageFailed {
			return "", "", "", nil, errors.New("父资产参考图生成失败，请先重试父资产")
		}
		return "", "", "", nil, errImagePending
	}
	resolvedParent := ResolveAsset(parent, parent)
	appearance = firstNonEmpty(asset.Appearance, asset.DisplayDescription(), resolvedParent.Appearance, resolvedParent.Description, asset.Name)
	rule := firstNonEmpty(asset.DisplayRenderRule(), DefaultRenderRule)
	parts := make([]string, 0, 3)
	for _, part := range []string{rule, appearance, settings.Settings.StylePrompt} {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n"), appearance, cp.DeriveImageOperation(1), parent, nil
}

func (s *Service) applyAssetImage(project *model.Project, owner *model.Shortplay, job *model.ShortplayJob, asset *model.ShortplayAsset) JobRun {
	payload := ParseAssetImageJob(job.PayloadJSON)
	task, err := s.store.Task(strings.TrimSpace(job.TaskID))
	if errors.Is(err, ErrNotFound) {
		s.markAssetImageStatus(owner.ID, asset.ID, ImageFailed)
		return JobRun{Status: JobFailed, LastError: "任务记录丢失"}
	}
	if err != nil {
		return JobRun{}
	}
	outcome, terminal := TaskOutcome(task.Status)
	if !terminal {
		return JobRun{}
	}
	if outcome.Status == JobFailed {
		s.recordAssetImageFailure(owner.ID, asset.ID, AssetImageWrite{
			SourceImageID: payload.SourceImageID, Prompt: payload.Prompt, Appearance: payload.Appearance,
		})
		s.markAssetImageStatus(owner.ID, asset.ID, AssetMediaStatusForOutcome(task.Status))
		return JobRun{Status: JobFailed, LastError: firstNonEmpty(outcome.LastError, task.Error, "生成失败")}
	}
	resourceID := taskResultResource(task)
	if resourceID == "" {
		s.recordAssetImageFailure(owner.ID, asset.ID, AssetImageWrite{
			SourceImageID: payload.SourceImageID, Prompt: payload.Prompt, Appearance: payload.Appearance,
		})
		s.markAssetImageStatus(owner.ID, asset.ID, ImageFailed)
		return JobRun{Status: JobFailed, LastError: "出图任务没有返回图片"}
	}
	settings := ParseSettings(owner.SettingsJSON).Normalized()
	ratio := AssetImageRatio(settings.Settings.Assets, asset.Kind)
	if resource, err := s.store.ResourceForUser(project.UserID, resourceID); err == nil && resource != nil &&
		imageRatioMismatch(resource.Width, resource.Height, ratio) {
		s.recordAssetImageFailure(owner.ID, asset.ID, AssetImageWrite{
			SourceImageID: payload.SourceImageID, Prompt: payload.Prompt, Appearance: payload.Appearance,
		})
		s.markAssetImageStatus(owner.ID, asset.ID, ImageFailed)
		return JobRun{Status: JobFailed, LastError: fmt.Sprintf(
			"图片模型返回了 %d×%d 的参考图，与要求的 %s 不符；结果未采用，请换用支持 %s 的图片模型后重新出图",
			resource.Width, resource.Height, ratioLabel(ratio), ratio)}
	}
	applied, err := s.store.ShortplayAssetImageWrite(owner.ID, asset.ID, AssetImageWrite{
		ResourceID: resourceID, SourceImageID: payload.SourceImageID,
		Prompt: payload.Prompt, Appearance: payload.Appearance,
	}, ImageInFlight())
	if err != nil {
		return JobRun{}
	}
	if !applied {
		return JobRun{Status: JobSucceeded}
	}
	return JobRun{Status: JobSucceeded}
}

func (s *Service) markAssetImageStatus(shortplayID string, assetID int, status string) {
	_ = s.store.UpdateShortplayAssetImageStatus(shortplayID, assetID, status)
}

func (s *Service) recordAssetImageFailure(shortplayID string, assetID int, write AssetImageWrite) {
	_ = s.store.RecordShortplayAssetImageFailure(shortplayID, assetID, write)
}

// assetImageReference 把父资产当前图构造成任务输入里的参考图对象。
func (s *Service) assetImageReference(userID, resourceID string) (map[string]any, error) {
	resource, err := s.store.ResourceForUser(userID, strings.TrimSpace(resourceID))
	if errors.Is(err, ErrNotFound) {
		return nil, errors.New("父资产参考图不可用：参考素材不存在或不属于当前账号")
	}
	if err != nil {
		return nil, errors.New("父资产参考图不可用：" + err.Error())
	}
	if resource.Status != model.ResourceStatusReady || resource.Kind != "image" {
		return nil, errors.New("父资产参考图不可用：参考素材尚未就绪或类型不符")
	}
	if !strings.HasPrefix(resource.MimeType, "image/") {
		return nil, errors.New("父资产参考图不可用：不是图片资源")
	}
	return map[string]any{
		"id": "参考图1", "name": "参考图1", "type": resource.MimeType, "mimeType": resource.MimeType,
		"storageKey": "resource:" + resource.ID, "bytes": resource.Size,
		"width": resource.Width, "height": resource.Height, "role": "reference_image",
	}, nil
}

// imageModel 取某类参考图实际使用的图片模型：按类别覆盖优先，未选时跟随默认，
// 两者都没有就按平台目录第一个可用项兜底。
func (s *Service) imageModel(owner *model.Shortplay, kind string) (ModelChoice, error) {
	models := ParseSettings(owner.SettingsJSON).Models
	if choice := models.ImageFor(kind); !choice.Empty() {
		return choice, nil
	}
	options, err := s.runtime.ModelOptions(owner.UserID, "image")
	if err != nil {
		return ModelChoice{}, errors.New("读取图片模型失败：" + err.Error())
	}
	if len(options) == 0 {
		return ModelChoice{}, errors.New("没有可用的图片模型，无法出参考图")
	}
	return options[0].Choice, nil
}

// taskResultResource 从任务结果里取资源 ID；短剧只关心「有没有一张资源」。
func taskResultResource(task *model.Task) string {
	if task == nil {
		return ""
	}
	var value any
	if json.Unmarshal([]byte(task.ResultJSON), &value) != nil {
		return ""
	}
	if id := findOutputResource(value); id != "" {
		return id
	}
	return findResourceID(value)
}

// findOutputResource 优先读输出键；与任务控制面的键集合保持一致。
func findOutputResource(value any) string {
	switch item := value.(type) {
	case []any:
		for _, child := range item {
			if id := findOutputResource(child); id != "" {
				return id
			}
		}
	case map[string]any:
		for _, key := range []string{"resourceId", "storageKey", "url", "dataUrl", "resultUrl", "outputUrl"} {
			if raw, ok := item[key].(string); ok {
				if id := resourceIDFromText(raw); id != "" {
					return id
				}
			}
		}
		for _, child := range item {
			if id := findOutputResource(child); id != "" {
				return id
			}
		}
	}
	return ""
}

func findResourceID(value any) string {
	switch item := value.(type) {
	case map[string]any:
		if id, ok := item["resourceId"].(string); ok && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
		for _, child := range item {
			if id := findResourceID(child); id != "" {
				return id
			}
		}
	case []any:
		for _, child := range item {
			if id := findResourceID(child); id != "" {
				return id
			}
		}
	}
	return ""
}

func resourceIDFromText(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "resource:") {
		return strings.TrimPrefix(value, "resource:")
	}
	return assets.IDFromFileURL(value)
}

// 参考图画幅允许的偏差：宽高比的对数差不超过 0.18（约 ±20%）。
const imageRatioTolerance = 0.18

func ratioLabel(value string) string {
	ratio, ok := ratioValue(value)
	if !ok {
		return value
	}
	for _, label := range []string{"21:9", "16:9", "3:2", "4:3", "1:1", "3:4", "2:3", "9:16"} {
		if known, _ := ratioValue(label); math.Abs(math.Log(known)-math.Log(ratio)) < 0.02 {
			return label
		}
	}
	return value
}

func imageRatioMismatch(width, height int, ratio string) bool {
	target, ok := ratioValue(ratio)
	if !ok || width <= 0 || height <= 0 {
		return false
	}
	return math.Abs(math.Log(float64(width)/float64(height))-math.Log(target)) > imageRatioTolerance
}

func ratioValue(value string) (float64, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	separator := ":"
	if !strings.Contains(value, ":") {
		separator = "x"
	}
	left, right, found := strings.Cut(value, separator)
	if !found {
		return 0, false
	}
	width, widthErr := strconv.ParseFloat(strings.TrimSpace(left), 64)
	height, heightErr := strconv.ParseFloat(strings.TrimSpace(right), 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0, false
	}
	return width / height, true
}
