package shortplay

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// 短剧资产提取是普通文本任务：提交走任务控制面，结果从任务行读回。
// 调度只负责「领 job → 提交一次 → 读结果 → 落库」。

const (
	ExtractTickInterval = 5 * time.Second
	ExtractPerTick      = 4
	// ExtractMaxOutputTokens 是资产提取任务的输出预算。
	ExtractMaxOutputTokens = 8192
	// extractThinkingLevel 是资产提取固定的高档位思考。
	extractThinkingLevel = "high"
)

// StartWorker 是短剧后台调度：提取与出图共用一条循环。
func (s *Service) StartWorker() {
	if s == nil || nilDependency(s.runtime) {
		return
	}
	s.runtime.RunWorker(func(ctx context.Context) {
		ticker := time.NewTicker(ExtractTickInterval)
		defer ticker.Stop()
		for {
			s.TickExtract(ctx)
			s.TickAssetImages(ctx)
			s.TickAssetAudio(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

// TickExtract 领取并推进至多 ExtractPerTick 条提取 job。
func (s *Service) TickExtract(ctx context.Context) {
	if !s.canDispatch(ctx) {
		return
	}
	for i := 0; i < ExtractPerTick; i++ {
		if !s.canDispatch(ctx) {
			return
		}
		jobID, err := s.RunExtractOnce(ctx)
		if err != nil {
			slog.Warn("shortplay extract failed", "jobId", jobID, "error", err)
			return
		}
		if jobID == "" {
			return
		}
	}
}

// QueueExtract 入队一次提取；已有在途提取时返回那一条。
func (s *Service) QueueExtract(userID, idOrProject string) (ExtractQueueResult, error) {
	owner, err := s.RowForUser(userID, idOrProject)
	if err != nil {
		return ExtractQueueResult{}, err
	}
	if active, err := s.store.ActiveShortplayJob(owner.ID, JobExtract); err != nil {
		return ExtractQueueResult{}, err
	} else if active != nil {
		return ExtractQueueResult{JobID: active.ID, Cursor: ParseExtractCursor(active.PayloadJSON)}, nil
	}
	cursor := 0
	if last, err := s.store.LatestShortplayJob(owner.ID, JobExtract, JobSucceeded); err != nil {
		return ExtractQueueResult{}, err
	} else if last != nil {
		cursor = ParseExtractCursor(last.PayloadJSON)
	}
	job := &model.ShortplayJob{
		ID:          s.newID(),
		ShortplayID: owner.ID,
		Kind:        JobExtract,
		Status:      JobQueued,
		DedupeKey:   JobDedupeKey(JobExtract, owner.ID),
		PayloadJSON: ExtractCursorPayload(cursor),
	}
	if err := s.store.CreateShortplayJob(job); err != nil {
		if active, findErr := s.store.ActiveShortplayJob(owner.ID, JobExtract); findErr == nil && active != nil {
			return ExtractQueueResult{JobID: active.ID, Cursor: ParseExtractCursor(active.PayloadJSON)}, nil
		}
		return ExtractQueueResult{}, err
	}
	return ExtractQueueResult{JobID: job.ID, Queued: true, Cursor: cursor}, nil
}

// RunExtractOnce 推进一条提取 job：先收口已提交任务，再领取新排队。
func (s *Service) RunExtractOnce(ctx context.Context) (string, error) {
	if !s.canDispatch(ctx) {
		return "", nil
	}
	orphan, err := s.takeOrphanedJob(ctx, JobExtract)
	if err != nil {
		return "", err
	}
	if orphan != nil {
		return s.advanceExtract(orphan)
	}
	if active, err := s.store.RunningShortplayJob(JobExtract); err != nil {
		return "", err
	} else if active != nil {
		return s.advanceExtract(active)
	}
	if !s.canDispatch(ctx) {
		return "", nil
	}
	job, err := s.store.ClaimShortplayJob(JobExtract)
	if err != nil || job == nil {
		return "", err
	}
	return s.advanceExtract(job)
}

func (s *Service) advanceExtract(job *model.ShortplayJob) (string, error) {
	run := s.runExtractJob(job)
	if run.Status == "" {
		return job.ID, nil
	}
	return job.ID, s.FinishJob(job, run.Status, run.LastError, run.Payload)
}

// runExtractJob 按是否已提交分派：TaskID 为空 → 提交；非空 → 读结果落库。
func (s *Service) runExtractJob(job *model.ShortplayJob) JobRun {
	owner, err := s.store.ShortplayByID(job.ShortplayID)
	if errors.Is(err, ErrNotFound) {
		return JobRun{Status: JobFailed, LastError: "短剧不存在或已删除"}
	}
	if err != nil {
		return JobRun{}
	}
	project, err := s.store.ProjectForUser(owner.UserID, owner.ProjectID)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "作品容器行不存在，无法提交提取任务"}
	}
	if strings.TrimSpace(job.TaskID) == "" {
		return s.submitExtract(owner, project, job)
	}
	return s.applyExtract(owner, job)
}

// submitExtract 提交一次文本任务，把 taskId 与当前游标挂到 job 上。
func (s *Service) submitExtract(owner *model.Shortplay, project *model.Project, job *model.ShortplayJob) JobRun {
	episodes, err := s.store.ShortplayEpisodes(owner.ID)
	if err != nil {
		return JobRun{}
	}
	cursor := ParseExtractCursor(job.PayloadJSON)
	batch, next := NextEpisodeBatch(episodes, cursor, 0)
	if len(batch) == 0 {
		return JobRun{Status: JobSucceeded, Payload: ExtractCursorPayload(next)}
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return JobRun{}
	}
	settings := ParseSettings(owner.SettingsJSON)
	title := project.Name
	if strings.TrimSpace(title) == "" {
		title = owner.ProjectID
	}
	prompt := ExtractPrompt(title, settings.Settings, batch, len(episodes), AssetHints(rows), nil)
	choice, err := s.textModel(owner)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	input := ExtractTaskInput(choice, TaskMetadata{
		Source: "shortplay_extract", DomainProjectID: project.ID, JobID: job.ID,
	}, extractThinkingLevel, ExtractMaxOutputTokens)
	rawInput, err := json.Marshal(input)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交提取任务失败：" + err.Error()}
	}
	_, err = s.submitTaskForJob(job, project.UserID, TaskRequest{
		ProjectID:      project.ID,
		Type:           "canvas_text",
		Operation:      "text",
		Prompt:         prompt,
		LogicalModelID: choice.LogicalModelID,
		Model:          choice.ModelKey,
		Input:          rawInput,
	}, ExtractCursorPayload(cursor))
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "提交提取任务失败：" + err.Error()}
	}
	return JobRun{}
}

// applyExtract 读任务结果：成功时解析并落库，失败时记录上游原因。
func (s *Service) applyExtract(owner *model.Shortplay, job *model.ShortplayJob) JobRun {
	task, err := s.store.Task(strings.TrimSpace(job.TaskID))
	if errors.Is(err, ErrNotFound) {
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
		return JobRun{Status: JobFailed, LastError: firstNonEmpty(outcome.LastError, task.Error, "生成失败")}
	}
	resultText := taskResultText(task.ResultJSON)
	if strings.TrimSpace(resultText) == "" {
		return JobRun{Status: JobFailed, LastError: "模型没有返回文本结果"}
	}
	parsed, err := ParseExtractAssets(resultText)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: "资产提取结果解析失败：" + err.Error()}
	}
	next, err := s.applyExtractAssets(owner, job, parsed)
	if err != nil {
		return JobRun{Status: JobFailed, LastError: err.Error()}
	}
	if next == 0 {
		if _, queueErr := s.QueueAssetImages(owner.UserID, owner.ID, QueueAssetImagesRequest{OnlyMissing: true}); queueErr != nil {
			slog.Warn("shortplay queue extracted asset images failed", "shortplayId", owner.ID, "error", queueErr)
		}
	}
	return JobRun{Status: JobSucceeded, Payload: ExtractCursorPayload(next)}
}

// applyExtractAssets 把一批解析结果落成资产行并回写每集的 assetIdsJSON。
func (s *Service) applyExtractAssets(owner *model.Shortplay, job *model.ShortplayJob, parsed []ExtractedAsset) (int, error) {
	episodes, err := s.store.ShortplayEpisodes(owner.ID)
	if err != nil {
		return 0, err
	}
	cursor := ParseExtractCursor(job.PayloadJSON)
	batch, next := NextEpisodeBatch(episodes, cursor, 0)
	if len(batch) == 0 {
		return next, nil
	}
	rows, err := s.store.ShortplayAssets(owner.ID)
	if err != nil {
		return 0, err
	}
	nextID, err := s.store.NextShortplayAssetID(owner.ID)
	if err != nil {
		return 0, err
	}
	plan := PlanExtractApply(owner.ID, rows, parsed, batch, nextID)
	existing := make(map[int]model.ShortplayAsset, len(rows))
	for _, row := range rows {
		existing[row.ID] = row
	}
	persisted := make([]model.ShortplayAsset, 0, len(plan.Rows))
	for _, row := range plan.Rows {
		if prior, ok := existing[row.ID]; ok {
			row.Revision = prior.Revision
			updated, updateErr := s.store.UpdateShortplayAsset(&row, prior.Revision)
			if updateErr != nil {
				return 0, updateErr
			}
			if !updated {
				return 0, errors.New("资产在提取过程中被其他操作修改，请稍后重试")
			}
			persisted = append(persisted, row)
			continue
		}
		if createErr := s.store.CreateShortplayAsset(&row); createErr != nil {
			return 0, createErr
		}
		persisted = append(persisted, row)
	}
	for _, episode := range batch {
		binding := MergeInts(SplitEpisodeNumbersJSON(episode.AssetIDsJSON), EpisodeAssetIDs(persisted, episode.Number))
		if err := s.store.UpdateShortplayEpisodeAssetIDs(episode.ID, EncodeInts(binding)); err != nil {
			return 0, err
		}
	}
	s.InjectAssetCards(owner.ID)
	return next, nil
}

// textModel 取提取实际使用的文本模型：bibleText 优先、其次 text，最后目录第一个可用项。
func (s *Service) textModel(owner *model.Shortplay) (ModelChoice, error) {
	models := ParseSettings(owner.SettingsJSON).Models
	if choice := models.ExtractText(); !choice.Empty() {
		return choice, nil
	}
	options, err := s.runtime.ModelOptions(owner.UserID, "text")
	if err != nil {
		return ModelChoice{}, errors.New("读取文本模型失败：" + err.Error())
	}
	if len(options) == 0 {
		return ModelChoice{}, errors.New("没有可用的文本模型，无法提取资产")
	}
	return options[0].Choice, nil
}

func taskResultText(raw string) string {
	var result struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return ""
	}
	return result.Text
}
