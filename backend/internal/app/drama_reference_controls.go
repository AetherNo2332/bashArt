package app

import (
	"encoding/json"
	"fmt"
	"strings"
	dramadomain "yingce/backend/internal/drama"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/timeline"

	"yingce/backend/internal/model"
)

// 外部参考只接受当前用户已经入库的图片，不能直接把浏览器 URL 带入生成任务。
func (s *Service) dramaReferenceImages(userID string, images []model.DramaReferenceImage) ([]model.DramaReferenceImage, error) {
	if len(images) > dramaMaxReferenceLimit {
		return nil, BadAuthRequest(fmt.Sprintf("每段最多添加 %d 张图片", dramaMaxReferenceLimit))
	}
	result := []model.DramaReferenceImage{}
	seen := map[string]bool{}
	for _, image := range images {
		id := strings.TrimSpace(image.ResourceID)
		if id == "" {
			return nil, BadAuthRequest("请选择已上传的图片")
		}
		resource, err := s.repo.ResourceForUser(userID, id)
		if err != nil {
			return nil, err
		}
		if resource.Kind != "image" || resource.Status != model.ResourceStatusReady {
			return nil, BadAuthRequest("参考图片未就绪")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, model.DramaReferenceImage{ResourceID: id, Name: truncateRunes(kernel.FirstNonEmpty(strings.TrimSpace(image.Name), "自定义参考图"), 120)})
	}
	return result, nil
}

func (s *Service) dramaSegmentAudioIDs(projectID, episodeID string, index int, ids []string) ([]string, error) {
	ids, err := s.dramaSegmentReferenceIDs(projectID, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		cast, err := s.repo.DramaCast(projectID, id)
		if err != nil {
			return nil, err
		}
		if cast.Kind != "character" || cast.ParentID != "" || cast.VoiceSampleResourceID == "" {
			return nil, BadAuthRequest("请选择已绑定音频的角色本体")
		}
	}
	if len(ids) == 0 {
		return ids, nil
	}
	productionRow, err := s.repo.DramaProduction(projectID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.DramaSegments(episodeID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.SegmentIndex != index {
			continue
		}
		settings := parseDramaSettings(productionRow.SettingsJSON)
		profile, err := s.dramaVideoProfile(segmentVideoChoice(row, settings.Models.Video))
		if err != nil {
			return nil, err
		}
		if len(ids) > profile.MaxAudios {
			return nil, BadAuthRequest(fmt.Sprintf("当前视频模型最多支持 %d 个参考音色", profile.MaxAudios))
		}
		return ids, nil
	}
	return nil, BadAuthRequest("剧情段不存在")
}

// dramaTick binds one authorized per-tick workset to the domain rules.
func (r *dramaRun) dramaTick() *dramadomain.Tick {
	cache := make(map[string]dramadomain.ImageRequest, len(r.imageSizes))
	for key, value := range r.imageSizes {
		cache[key] = dramadomain.ImageRequest{Size: value.Size, Resolution: value.Resolution, Issue: value.Issue}
	}
	host := dramaTickHost{run: r}
	return dramadomain.NewTick(r.s.repo, dramadomain.TickState{Production: r.production, Project: r.project, Settings: r.settings, Meta: &r.meta, Casts: r.casts, CastByID: r.castByID, Active: r.active, Running: r.running, ImageSizes: cache, Submitting: &r.submitting}, host, host, host)
}
func (r *dramaRun) syncDramaTick(tick *dramadomain.Tick) {
	for key, value := range tick.ImageRequests() {
		if r.imageSizes == nil {
			r.imageSizes = map[string]dramaImageRequest{}
		}
		r.imageSizes[key] = dramaImageRequest{Size: value.Size, Resolution: value.Resolution, Issue: value.Issue}
	}
}
func dramaTickError(err error) error {
	switch issue := err.(type) {
	case *dramadomain.ResultIssue:
		return &dramaResultIssue{message: issue.Message}
	case *dramadomain.SyncDeferred:
		return &dramaSyncDeferred{err: issue.Unwrap()}
	case *dramadomain.JobContinued:
		return &dramaJobContinued{taskID: issue.TaskID}
	}
	return err
}

type dramaTickHost struct{ run *dramaRun }

func (h dramaTickHost) VideoProfile(choice DramaModelChoice) (dramadomain.VideoProfile, error) {
	value, err := h.run.s.dramaVideoProfile(choice)
	return dramadomain.VideoProfile{Durations: value.Durations, PromptMaxChars: value.PromptMaxChars}, err
}
func (h dramaTickHost) WritingSkill(userID string, ref *DramaSkillRef, label string) (*production.WritingSkill, error) {
	return h.run.s.dramaWritingSkill(userID, ref, label)
}
func (h dramaTickHost) ImageRequest(choice DramaModelChoice, ratio, tier string) dramadomain.ImageRequest {
	value := h.run.s.dramaImageRequestFor(choice, ratio, tier)
	return dramadomain.ImageRequest{Size: value.Size, Resolution: value.Resolution, Issue: value.Issue}
}
func (h dramaTickHost) ResourceReference(id, name, role string) (json.RawMessage, error) {
	value, err := h.run.s.dramaResourceReference(id, name, role)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (h dramaTickHost) SegmentHeader(settings DramaSettings, draft dramaSegmentDraft, segment model.DramaSegment, previous *model.DramaSegment, rows []model.DramaCast) string {
	casts := make(map[string]model.DramaCast, len(rows))
	for _, cast := range rows {
		casts[cast.ID] = cast
	}
	request, _, _, _ := h.run.s.prepareDramaSegment(settings, draft, segment, previous, casts)
	return request.Header
}
func (h dramaTickHost) ImageRatioMismatch(width, height int, ratio string) bool {
	return dramaImageRatioMismatch(width, height, ratio)
}
func (h dramaTickHost) RatioLabel(value string) string { return dramaRatioLabel(value) }
func (h dramaTickHost) ModelUnavailable(capability string, choice DramaModelChoice, reason string) error {
	return dramaModelUnavailable(capability, choice, reason)
}
func (h dramaTickHost) SubmitTask(job *model.DramaJob, request dramadomain.TaskRequest) (*model.Task, error) {
	var input map[string]any
	if err := json.Unmarshal(request.Input, &input); err != nil {
		return nil, err
	}
	req := CreateTaskRequest{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: input}
	if h.run.s.dramaTaskHook != nil {
		return h.run.s.dramaTaskHook(h.run.project.UserID, req, nil)
	}
	h.run.submitting = job
	return h.run.submitDramaPlatformTask(req)
}
func (h dramaTickHost) SubmitSegmentVideo(job *model.DramaJob) (*model.Task, bool, error) {
	return h.run.submitSegmentVideo(job)
}
func (h dramaTickHost) ApplySegmentVideo(job *model.DramaJob, task *model.Task) error {
	return h.run.applySegmentVideo(job, task)
}
func (h dramaTickHost) CreateRenderTask(project *model.Project, plan timeline.RenderProject, job *model.DramaJob) (*model.Task, bool, error) {
	return h.run.s.createDramaRenderTask(project, plan, job)
}
func (h dramaTickHost) Enqueue(target dramadomain.JobTarget) bool {
	var payload any
	if target.Payload != nil {
		if json.Unmarshal(target.Payload, &payload) != nil {
			return false
		}
	}
	return h.run.enqueue(target.Kind, target.EpisodeID, target.ShotID, target.CastID, target.Priority, target.Label, payload)
}
func (h dramaTickHost) FailJob(job *model.DramaJob, message string) error {
	return h.run.failJob(job, message)
}
func (h dramaTickHost) RecordAttempt(job *model.DramaJob, taskID, status, reason string, cost int64) {
	recordDramaAttempt(job, taskID, status, reason, cost)
}
func (h dramaTickHost) BillingTotals(row *model.DramaProduction) (repository.DramaBillingTotals, error) {
	return h.run.s.dramaBillingTotals(row)
}
func (h dramaTickHost) LegacyTaskHook() bool { return h.run.s.dramaTaskHook != nil }
func (h dramaTickHost) StartTail(id string, work func() error) bool {
	return h.run.s.startDramaTail(id, work)
}
func (h dramaTickHost) BackfillTail(userID string, segment model.DramaSegment) error {
	return h.run.s.backfillDramaSegmentTail(userID, segment)
}

func (r *dramaRun) submitDramaPlatformTask(req CreateTaskRequest) (*model.Task, error) {
	business, _ := dramadomain.PlatformJobIdentity(r.project.ID, nil, 0)
	submission := adapterSubmission{UserID: r.project.UserID, Business: business, TaskReq: req}
	if job := r.submitting; job != nil {
		submission.DramaJob = job
		settled, err := r.s.repo.PlatformSettledSubmissionCount(r.project.UserID, "drama", job.ID+":")
		if err != nil {
			return nil, err
		}
		submission.Business, submission.Key = dramadomain.PlatformJobIdentity(r.project.ID, job, settled)

	}
	task, replayed, err := (&creationPlatform{s: r.s}).submitResolved(submission)
	if err != nil {
		return nil, err
	}
	if replayed && r.submitting != nil {
		bound, err := r.s.repo.DramaJob(r.project.ID, r.submitting.ID)
		if err != nil {
			return nil, err
		}
		*r.submitting = *bound
	}
	r.s.wakeTaskDispatcher()
	return task, nil
}

// taskFor 读取作业当前任务，并把作业设为提交身份：同步阶段触发的续作（自动精简）也带作业身份提交。
func (r *dramaRun) taskFor(job *model.DramaJob) (*model.Task, error) {
	r.submitting = job
	return r.s.repo.Task(job.TaskID)
}

func (r *dramaRun) applyBible(task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyBible(task))
}
func (r *dramaRun) applyPlan(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyPlan(job, task))
}
func (r *dramaRun) groupRemainingChapters(chapters []model.ProjectUnit) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.GroupRemainingChapters(chapters))
}
func (r *dramaRun) applyScript(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyScript(job, task))
}
func (r *dramaRun) applyDirectStoryboard(e *model.DramaEpisode) (bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.ApplyDirectStoryboard(e)
	return value, dramaTickError(err)
}
func (r *dramaRun) loadChapters(ids []string) ([]production.Chapter, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.LoadChapters(ids)
	return value, dramaTickError(err)
}
func (r *dramaRun) submitBible(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitBible(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) bibleSummary() string {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.BibleSummary()
}
func (r *dramaRun) castSummary(kind string, limit int) string {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.CastSummary(kind, limit)
}
func (r *dramaRun) submitPlan(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitPlan(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) submitScript(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitScript(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) submitCastImage(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitCastImage(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) submitRender(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitRender(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) submit(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.Submit(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) submitSegmentPrompt(job *model.DramaJob) (*model.Task, bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, flag, err := tick.SubmitSegmentPrompt(job)
	return value, flag, dramaTickError(err)
}
func (r *dramaRun) applySegmentPrompt(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplySegmentPrompt(job, task))
}
func (r *dramaRun) castImageRatio(kind string) string {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.CastImageRatio(kind)
}
func (r *dramaRun) applyScriptShots(episode *model.DramaEpisode, scripted []production.ScriptShot, hints []production.ScriptCast, info production.ScriptEpisode, imported bool) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyScriptShots(episode, scripted, hints, info, imported))
}
func (r *dramaRun) dramaEpisodeChapterNumbers(episode *model.DramaEpisode) ([]int, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.DramaEpisodeChapterNumbers(episode)
	return value, dramaTickError(err)
}
func (r *dramaRun) applyCastImage(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyCastImage(job, task))
}
func (r *dramaRun) applyRender(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyRender(job, task))
}
func (r *dramaRun) metadata(job *model.DramaJob) map[string]any {
	var value map[string]any
	_ = json.Unmarshal(r.dramaTick().Metadata(job), &value)
	return value
}
func (r *dramaRun) textInput(job *model.DramaJob, systemPrompt, step string) map[string]any {
	var value map[string]any
	_ = json.Unmarshal(r.dramaTick().TextInput(job, systemPrompt, step), &value)
	return value
}
func (r *dramaRun) createTask(job *model.DramaJob, capability, operation, prompt string, input map[string]any) (*model.Task, error) {
	return r.createTaskWith(job, r.settings.Models.ChoiceFor(capability), capability, operation, prompt, input)
}
func (r *dramaRun) createTaskWith(job *model.DramaJob, choice DramaModelChoice, capability, operation, prompt string, input map[string]any) (*model.Task, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.CreateTask(job, choice, capability, operation, prompt, raw)
	return value, dramaTickError(err)
}
func (r *dramaRun) imageRequest(kind string) dramaImageRequest {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value := tick.ImageRequest(kind)
	return dramaImageRequest{Size: value.Size, Resolution: value.Resolution, Issue: value.Issue}
}
func (r *dramaRun) condenseSegmentPrompt(job *model.DramaJob, payload dramaRevisionPayload, prompt string, chars int) error {
	return dramaTickError(r.dramaTick().CondenseSegmentPrompt(job, dramadomain.RevisionPayload{Revision: payload.Revision, Seconds: payload.Seconds, MaxChars: payload.MaxChars, Condensed: payload.Condensed}, prompt, chars))
}
func (r *dramaRun) segmentPromptBudget(profile dramaVideoProfile, draft dramaSegmentDraft, segment *model.DramaSegment, rows []model.DramaSegment, casts map[string]model.DramaCast) (int, error) {
	castRows := make([]model.DramaCast, 0, len(casts))
	for _, cast := range casts {
		castRows = append(castRows, cast)
	}
	return r.dramaTick().SegmentPromptBudget(dramadomain.VideoProfile{Durations: profile.Durations, PromptMaxChars: profile.PromptMaxChars}, draft, segment, rows, castRows)
}
func (r *dramaRun) persistDramaScriptShots(episode *model.DramaEpisode, shots []model.DramaShot, created []model.DramaCast, info production.ScriptEpisode) error {
	return dramaTickError(r.dramaTick().PersistScriptShots(episode, shots, created, info))
}
