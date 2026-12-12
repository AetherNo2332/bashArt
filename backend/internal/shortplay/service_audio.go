package shortplay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
)

// 音色样本 job：与参考图出图逐层同构。
// 差别只有三处：产物落 shortplay_asset_audios、提示词来源是 voice、只有角色有音色槽。

// QueueAssetAudio 给角色资产排音色样本 job，返回三档计数。
func (s *Service) QueueAssetAudio(userID, idOrProject string, req QueueAssetAudioRequest) (AudioQueueResult, error) {
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return AudioQueueResult{}, err
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return AudioQueueResult{}, err
	}
	wanted := make(map[int]bool, len(req.AssetIDs))
	for _, id := range req.AssetIDs {
		if id > 0 {
			wanted[id] = true
		}
	}
	result := AudioQueueResult{JobIDs: []string{}}
	for index := range rows {
		asset := rows[index]
		if len(wanted) > 0 && !wanted[asset.ID] {
			result.Skipped++
			continue
		}
		if asset.Kind != AssetCharacter || asset.Locked || strings.TrimSpace(asset.Voice) == "" {
			result.Skipped++
			continue
		}
		if (req.OnlyMissing && asset.AudioStatus != "") || (req.OnlyFailed && asset.AudioStatus != ImageFailed) {
			result.Skipped++
			continue
		}
		job := &model.ShortplayJob{
			ID:          s.newID(),
			ShortplayID: owner.ID,
			Kind:        JobAssetAudio,
			Status:      JobQueued,
			DedupeKey:   JobDedupeKey(JobAssetAudio, owner.ID+"|"+strconv.Itoa(asset.ID)),
			PayloadJSON: AssetAudioJobPayload{AssetID: asset.ID}.Encode(),
		}
		existing, created, enqueueErr := s.store.EnqueueShortplayJob(job)
		if enqueueErr != nil {
			return AudioQueueResult{}, enqueueErr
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

// TickAssetAudio 与出图同构：先收口已提交任务，再领取新排队。
func (s *Service) TickAssetAudio(ctx context.Context) {
	if !s.canDispatch(ctx) {
		return
	}
	for i := 0; i < ExtractPerTick; i++ {
		if !s.canDispatch(ctx) {
			return
		}
		job, err := s.takeOrphanedJob(ctx, JobAssetAudio)
		if err != nil {
			slog.Warn("shortplay asset audio orphan recovery failed", "error", err)
			return
		}
		if job == nil {
			job, err = s.store.RunningShortplayJob(JobAssetAudio)
			if err != nil {
				slog.Warn("shortplay asset audio running lookup failed", "error", err)
				return
			}
		}
		if job == nil {
			if !s.canDispatch(ctx) {
				return
			}
			job, err = s.store.ClaimShortplayJob(JobAssetAudio)
			if err != nil {
				slog.Warn("shortplay asset audio claim failed", "error", err)
				return
			}
		}
		if job == nil {
			return
		}
		run := s.RunAssetAudioJob(job)
		if run.Status == "" {
			if strings.TrimSpace(job.TaskID) == "" {
				if err := s.store.ReleaseShortplayJob(job.ID); err != nil {
					slog.Warn("shortplay asset audio release failed", "jobId", job.ID, "error", err)
				}
			}
			continue
		}
		if err := s.FinishJob(job, run.Status, run.LastError, run.Payload); err != nil {
			slog.Warn("shortplay asset audio finish failed", "jobId", job.ID, "error", err)
		}
	}
}

// RunAssetAudioJob 执行一轮：未提交就提交，已提交就读结果回写。
func (s *Service) RunAssetAudioJob(job *model.ShortplayJob) JobRun {
	owner, project, asset, err := s.audioJobTargets(job)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	if strings.TrimSpace(job.TaskID) == "" {
		return s.submitAssetAudio(project, owner, job, asset)
	}
	return s.applyAssetAudio(project, owner, job, asset)
}

// audioJobTargets 读出作品、容器行与目标资产；任何缺失都让 job 明确失败。
func (s *Service) audioJobTargets(job *model.ShortplayJob) (*model.Shortplay, *model.Project, *model.ShortplayAsset, error) {
	payload := ParseAssetAudioJob(job.PayloadJSON)
	if payload.AssetID <= 0 {
		return nil, nil, nil, errors.New("音色任务缺少资产序号")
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
		return nil, nil, nil, errors.New("作品容器行不存在，无法提交音色任务")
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

func (s *Service) submitAssetAudio(project *model.Project, owner *model.Shortplay, job *model.ShortplayJob, asset *model.ShortplayAsset) JobRun {
	if asset.Kind != AssetCharacter {
		return JobRun{Status: JobFailed, LastError: "只有角色资产能生成音色样本"}
	}
	if asset.Locked {
		return JobRun{Status: JobFailed, LastError: "资产「" + asset.Name + "」已锁定，自动生成跳过；要重做先解除锁定"}
	}
	prompt := strings.TrimSpace(asset.Voice)
	if prompt == "" {
		return JobRun{Status: JobFailed, LastError: "该角色没有音色文本（voice）；先在资产设定里写一句声音描述再生成"}
	}
	choice, err := s.audioModel(owner)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	// 衍生形象先等父资产音色落定。
	if asset.DerivedFrom != 0 {
		parent, parentErr := s.store.ShortplayAssetByID(owner.ID, asset.DerivedFrom)
		if errors.Is(parentErr, ErrNotFound) {
			return JobRun{Status: JobFailed, LastError: "父资产已删除，无法生成衍生形象的音色样本"}
		}
		if parentErr != nil {
			return JobRun{}
		}
		if parent.AudioStatus == ImageQueued || parent.AudioStatus == ImageRunning {
			return JobRun{}
		}
	}
	input := AssetAudioTaskInput(choice, prompt, TaskMetadata{
		Source: "shortplay_asset_audio", DomainProjectID: project.ID,
		ShortplayID: owner.ID, JobID: job.ID, AssetID: asset.ID,
	})
	payload := AssetAudioJobPayload{AssetID: asset.ID, Prompt: prompt}
	job.PayloadJSON = payload.Encode()
	rawInput, err := json.Marshal(input)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交音频任务失败：" + err.Error()}
	}
	_, err = s.submitTaskForJob(job, project.UserID, TaskRequest{
		ProjectID:      project.ID,
		Type:           "canvas_audio",
		Operation:      AudioOperation,
		Prompt:         prompt,
		LogicalModelID: choice.LogicalModelID,
		Model:          choice.ModelKey,
		Input:          rawInput,
	}, payload.Encode())
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交音频任务失败：" + err.Error()}
	}
	job.LastError = ""
	return JobRun{}
}

func (s *Service) applyAssetAudio(project *model.Project, owner *model.Shortplay, job *model.ShortplayJob, asset *model.ShortplayAsset) JobRun {
	payload := ParseAssetAudioJob(job.PayloadJSON)
	task, err := s.store.Task(strings.TrimSpace(job.TaskID))
	if errors.Is(err, ErrNotFound) {
		s.markAssetAudioStatus(owner.ID, asset.ID, ImageFailed)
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
		s.recordAssetAudioFailure(owner.ID, asset.ID, AssetAudioWrite{
			SourceAudioID: payload.SourceAudioID, Prompt: payload.Prompt,
		})
		s.markAssetAudioStatus(owner.ID, asset.ID, AssetMediaStatusForOutcome(task.Status))
		return JobRun{Status: JobFailed, LastError: firstNonEmpty(outcome.LastError, task.Error, "生成失败")}
	}
	resourceID := taskResultResource(task)
	if resourceID == "" {
		s.recordAssetAudioFailure(owner.ID, asset.ID, AssetAudioWrite{
			SourceAudioID: payload.SourceAudioID, Prompt: payload.Prompt,
		})
		s.markAssetAudioStatus(owner.ID, asset.ID, ImageFailed)
		return JobRun{Status: JobFailed, LastError: "音频任务没有返回音频"}
	}
	if resource, resErr := s.store.ResourceForUser(project.UserID, resourceID); resErr == nil && resource != nil &&
		(resource.Kind != "audio" || !strings.HasPrefix(resource.MimeType, "audio/")) {
		s.recordAssetAudioFailure(owner.ID, asset.ID, AssetAudioWrite{
			SourceAudioID: payload.SourceAudioID, Prompt: payload.Prompt,
		})
		s.markAssetAudioStatus(owner.ID, asset.ID, ImageFailed)
		return JobRun{Status: JobFailed, LastError: "音频任务返回的不是音频资源，结果未采用"}
	}
	applied, err := s.store.ShortplayAssetAudioWrite(owner.ID, asset.ID, AssetAudioWrite{
		ResourceID: resourceID, SourceAudioID: payload.SourceAudioID, Prompt: payload.Prompt,
	}, AudioInFlight())
	if err != nil {
		return JobRun{}
	}
	if !applied {
		return JobRun{Status: JobSucceeded}
	}
	return JobRun{Status: JobSucceeded}
}

func (s *Service) markAssetAudioStatus(shortplayID string, assetID int, status string) {
	_ = s.store.UpdateShortplayAssetAudioStatus(shortplayID, assetID, status)
}

func (s *Service) recordAssetAudioFailure(shortplayID string, assetID int, write AssetAudioWrite) {
	_ = s.store.RecordShortplayAssetAudioFailure(shortplayID, assetID, write)
}

// audioModel 取音色样本使用的音频模型：设置里的 audio 槽优先，未选时目录第一个可用项。
func (s *Service) audioModel(owner *model.Shortplay) (ModelChoice, error) {
	if choice := ParseSettings(owner.SettingsJSON).Models.Audio; !choice.Empty() {
		return choice, nil
	}
	options, err := s.runtime.ModelOptions(owner.UserID, "audio")
	if err != nil {
		return ModelChoice{}, errors.New("读取音频模型失败：" + err.Error())
	}
	if len(options) == 0 {
		return ModelChoice{}, errors.New("没有可用的音频模型，无法生成音色样本")
	}
	return options[0].Choice, nil
}
