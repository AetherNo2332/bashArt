package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"

	dramadomain "yingce/backend/internal/drama"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// fillDramaSegmentViews 按当前设置预演每个镜头会发给模型的首帧与视频提示词、视频秒数和转场。
func (s *Service) fillDramaSegmentViews(projectID string, p *model.DramaProduction, detail *DramaEpisodeDetail) error {
	settings := parseDramaSettings(p.SettingsJSON)
	casts, err := s.repo.DramaCasts(projectID)
	if err != nil {
		return err
	}
	castByID := map[string]model.DramaCast{}
	for _, cast := range casts {
		castByID[cast.ID] = cast
	}
	rows, err := s.repo.DramaSegments(detail.Episode.ID)
	if err != nil {
		return err
	}
	detail.Segments = buildDramaSegmentViews(settings, parseDramaBibleMeta(p.BibleJSON), detail.Shots, castByID, rows)
	jobs, err := s.repo.RecentDramaSegmentJobs(projectID, detail.Episode.ID)
	if err != nil {
		return err
	}
	for i := range detail.Segments {
		view := &detail.Segments[i]
		for _, job := range jobs {
			if job.ShotID != view.ID {
				continue
			}
			j := dramaJobView(job)
			if job.Kind == model.DramaJobSegmentPrompt && view.PromptJob == nil {
				view.PromptJob = &j
			}
			if job.Kind == model.DramaJobSegmentVideo && view.VideoJob == nil {
				view.VideoJob = &j
				view.VideoReprocessable = view.VideoStatus == model.DramaMediaFailed && view.VideoResourceID != "" && dramaVideoJobReplayable(job)
			}
		}
	}
	if err := s.fillDramaSegmentProviderStages(p.UserID, detail); err != nil {
		return err
	}
	if err := s.fillDramaSegmentRequests(settings, p, detail, rows, castByID); err != nil {
		return err
	}
	return s.fillDramaSegmentWaits(settings, p, detail, rows, castByID)
}

// dramaSegmentDraft 是一个剧情段的镜头分组与撰写素材；分段规则本体在 internal/drama。
type dramaSegmentDraft = dramadomain.SegmentDraft

// Remaining app consumers use these legacy names; the rules are owned by drama.
var dramaTaskResource = dramadomain.TaskResource
var dramaRenderSize = dramadomain.RenderSize
var buildDramaTimeline = dramadomain.BuildTimeline
var dramaMediaHeld = dramadomain.MediaHeld

const dramaMaxDialogueRunes = dramadomain.MaxDialogueRunes

// buildDramaSegmentDrafts 按镜头的 SegmentIndex 分段。参考图编号依次为角色、道具、场景，各自按首次出场顺序排列；
// 用户为某段手动指定过参考图时（rows 里 reference_cast_ids_json 非空），按用户给的顺序与集合编号。
func buildDramaSegmentDrafts(settings DramaSettings, meta dramaBibleMeta, shots []model.DramaShot, castByID map[string]model.DramaCast, rows []model.DramaSegment) []dramaSegmentDraft {
	return dramadomain.BuildSegmentDrafts(settings, meta, shots, castByID, rows)
}

// buildDramaSegmentViews 合并分段与已保存的提示词：改写优先，其次是模型撰写的版本。
func buildDramaSegmentViews(settings DramaSettings, meta dramaBibleMeta, shots []model.DramaShot, castByID map[string]model.DramaCast, rows []model.DramaSegment) []DramaSegmentView {
	return dramadomain.BuildSegmentViews(settings, meta, shots, castByID, rows)
}

// RequestDramaSegmentPrompts 让文本模型（重新）撰写指定剧情段的完整视频提示词；不影响已有的手动改写。
func (s *Service) RequestDramaSegmentPrompts(userID string, projectID string, episodeID string, req GenerateDramaSegmentsRequest) (map[string]any, error) {
	project, productionRow, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	if len(req.Segments) == 0 || len(req.Segments) > 200 {
		return nil, BadAuthRequest("请选择要撰写的剧情段")
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return nil, err
	}
	shots, err := s.repo.DramaShots(episode.ID)
	if err != nil {
		return nil, err
	}
	known := map[int]bool{}
	for _, shot := range shots {
		known[shot.SegmentIndex] = true
	}
	indexes := []int{}
	for _, index := range req.Segments {
		if !known[index] {
			return nil, BadAuthRequest("剧情段不存在")
		}
		indexes = append(indexes, index)
	}
	queued, err := s.repo.RequestDramaSegmentPrompts(project.ID, episode.ID, indexes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"queued": queued}, s.requestDramaWork(productionRow)
}

// UpdateDramaSegment 保存或清除一个剧情段的整段视频提示词改写。
func (s *Service) UpdateDramaSegment(userID string, projectID string, episodeID string, index int, req UpdateDramaSegmentRequest) error {
	project, _, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return err
	}
	if !req.HasChanges() {
		return BadAuthRequest("没有要保存的修改")
	}
	shots, err := s.repo.DramaShots(episode.ID)
	if err != nil {
		return err
	}
	found := false
	for _, shot := range shots {
		if shot.SegmentIndex == index {
			found = true
			break
		}
	}
	if !found {
		return BadAuthRequest("剧情段不存在")
	}
	fields, err := s.dramaSegmentUpdateReferenceFields(userID, project.ID, episode.ID, index, req)
	if err != nil {
		return err
	}
	// 先完成全部校验，再写参考选择，避免一个无效字段使本次修改只保存一半。
	if req.VideoPromptOverride != nil && utf8.RuneCountInString(strings.TrimSpace(*req.VideoPromptOverride)) > 12000 {
		return BadAuthRequest("段提示词过长（最多 12000 字）")
	}
	if len(fields) > 0 {
		if err := s.repo.SaveDramaSegmentReferenceFields(episode.ID, index, fields); err != nil {
			return err
		}
	}
	if req.VideoPromptOverride != nil {
		prompt := production.NormalizeReferenceTokens(strings.TrimSpace(*req.VideoPromptOverride))
		if utf8.RuneCountInString(prompt) > 12000 {
			return BadAuthRequest("段提示词过长（最多 12000 字）")
		}
		if err := s.repo.SaveDramaSegmentOverride(model.DramaSegment{ProjectID: project.ID, EpisodeID: episode.ID, SegmentIndex: index, VideoPromptOverride: prompt}); err != nil {
			return err
		}
	}
	s.wakeDramaScheduler()
	return nil
}

// dramaSegmentReferenceIDs 校验用户指定的参考图：必须是本作品的设定，去重并保持顺序。
func (s *Service) dramaSegmentReferenceIDs(projectID string, ids []string) ([]string, error) {
	if len(ids) > dramaMaxReferenceLimit {
		return nil, BadAuthRequest(fmt.Sprintf("每段最多指定 %d 个参考设定", dramaMaxReferenceLimit))
	}
	casts, err := s.repo.DramaCasts(projectID)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, cast := range casts {
		known[cast.ID] = true
	}
	result := []string{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !known[id] {
			return nil, BadAuthRequest("参考设定不存在")
		}
		if !containsString(result, id) {
			result = append(result, id)
		}
	}
	return result, nil
}

// dramaShotCastIDs 返回镜头引用的全部设定：出场角色、关键道具与场景。
func dramaShotCastIDs(shot model.DramaShot) []string {
	return dramadomain.ShotCastIDs(shot)
}

func (s *Service) fillDramaSegmentProviderStages(userID string, detail *DramaEpisodeDetail) error {
	videoJobs := []DramaJobView{}
	for _, view := range detail.Segments {
		if view.VideoJob != nil {
			videoJobs = append(videoJobs, *view.VideoJob)
		}
	}
	if err := s.attachDramaProviderStages(userID, videoJobs); err != nil {
		return err
	}
	for i := range detail.Segments {
		for _, job := range videoJobs {
			if view := &detail.Segments[i]; view.VideoJob != nil && view.VideoJob.ID == job.ID {
				view.VideoJob.ProviderStage = job.ProviderStage
			}
		}
	}
	return nil
}

func (s *Service) fillDramaSegmentRequests(settings DramaSettings, p *model.DramaProduction, detail *DramaEpisodeDetail, rows []model.DramaSegment, castByID map[string]model.DramaCast) error {
	drafts := buildDramaSegmentDrafts(settings, parseDramaBibleMeta(p.BibleJSON), detail.Shots, castByID, rows)
	for i, draft := range drafts {
		if i >= len(rows) || rows[i].SegmentIndex != draft.View.Index {
			return errors.New("剧情段记录与镜头分组不一致")
		}
		var previous *model.DramaSegment
		if i > 0 {
			previous = &rows[i-1]
		}
		request, _, _, prepareErr := s.prepareDramaSegment(settings, draft, rows[i], previous, castByID)
		if prepareErr != nil {
			request.Warning = prepareErr.Error()
			// 视频模型下线、时长超限等会让预演在列参考图前返回。镜头里的设定引用仍在，照常列出并标为未发送；
			// 否则制作台看起来像资产引用丢了，在参考面板勾选候选还会把本段存成只含该项的手动列表。
			if len(request.References) < len(draft.View.Request.References) {
				request.References = make([]DramaSegmentReference, 0, len(draft.View.Request.References))
				for _, reference := range draft.View.Request.References {
					if reference.CastID != "" {
						reference.ResourceID = castByID[reference.CastID].ImageResourceID
					}
					reference.Sent = false
					request.References = append(request.References, reference)
				}
			}
		}
		detail.Segments[i].Request = request
	}
	return nil
}

func (s *Service) dramaSegmentUpdateReferenceFields(userID, projectID, episodeID string, index int, req UpdateDramaSegmentRequest) (map[string]any, error) {
	fields := map[string]any{}
	if req.AutoReferences || req.ReferenceCastIDs != nil {
		// 参考图编号写在提示词里，换参考图后模型撰写的提示词标记过期；手写的提示词保留，由用户自行核对编号。
		encoded := ""
		if !req.AutoReferences {
			ids, err := s.dramaSegmentReferenceIDs(projectID, *req.ReferenceCastIDs)
			if err != nil {
				return nil, err
			}
			encoded = encodeStringList(ids)
		}
		fields["reference_cast_ids_json"] = encoded
	}
	if req.ReferenceImages != nil {
		images, err := s.dramaReferenceImages(userID, *req.ReferenceImages)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(images)
		if err != nil {
			return nil, err
		}
		fields["reference_images_json"] = string(encoded)
	}
	if req.AutoAudioReferences {
		fields["audio_cast_ids_json"] = ""
	} else if req.AudioCastIDs != nil {
		ids, err := s.dramaSegmentAudioIDs(projectID, episodeID, index, *req.AudioCastIDs)
		if err != nil {
			return nil, err
		}
		fields["audio_cast_ids_json"] = encodeStringList(ids)
	}
	return fields, nil
}

func (s *Service) fillDramaSegmentWaits(settings DramaSettings, p *model.DramaProduction, detail *DramaEpisodeDetail, rows []model.DramaSegment, castByID map[string]model.DramaCast) error {
	lookup := func(id string) (model.DramaCast, bool) {
		cast, ok := castByID[id]
		return cast, ok
	}
	// 排队作业的等待原因一次算好：本集作业、剧本作业与各段的提示词、视频作业。
	waiting := []*DramaJobView{detail.ScriptJob}
	for i := range detail.Jobs {
		waiting = append(waiting, &detail.Jobs[i])
	}
	for i := range detail.Segments {
		waiting = append(waiting, detail.Segments[i].PromptJob, detail.Segments[i].VideoJob)
	}
	if err := s.fillDramaJobWaits(p, waiting...); err != nil {
		return err
	}
	for i := range detail.Segments {
		view := &detail.Segments[i]
		if view.VideoStatus != model.DramaMediaQueued || i >= len(rows) {
			continue
		}
		if job := view.VideoJob; job != nil && job.Status == model.DramaJobRunning {
			continue
		}
		// 作业已排队、还没提交：原因是作品暂停、账号或本池同时生成数已满；下一轮就会提交时为空，显示“排队提交中”。
		if job := view.VideoJob; job != nil && job.Status == model.DramaJobQueued {
			view.VideoWait = job.Wait
			continue
		}
		view.VideoWait = kernel.FirstNonEmpty(dramaVideoWaitReason(settings, p, &detail.Episode, rows, i, detail.Shots, lookup), "排队中，等待调度提交")
	}
	return nil
}

func (r *dramaRun) dispatch() error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.Dispatch())
}
func (r *dramaRun) handleDramaDispatchError(job *model.DramaJob, err error) (bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.HandleDramaDispatchError(job, err)
	return value, dramaTickError(err)
}
func (r *dramaRun) manualMedia() bool {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.ManualMedia()
}
func (r *dramaRun) assetsReleased() bool {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.AssetsReleased()
}
func (r *dramaRun) mediaHeld(episode *model.DramaEpisode) bool {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.MediaHeld(episode)
}
func (r *dramaRun) sampleBlocked(episode *model.DramaEpisode) bool {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.SampleBlocked(episode)
}
func (r *dramaRun) advanceEpisode(e *model.DramaEpisode, loadedStage string) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.AdvanceEpisode(e, loadedStage))
}
func (r *dramaRun) advanceDramaReview(e *model.DramaEpisode, segments []model.DramaSegment) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.AdvanceDramaReview(e, segments))
}
func (r *dramaRun) enqueueSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.EnqueueSegmentVideos(e, segments, requestedOnly)
	return value, dramaTickError(err)
}
func (r *dramaRun) advanceDramaPrompts(e *model.DramaEpisode, segments []model.DramaSegment) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.AdvanceDramaPrompts(e, segments))
}
func (r *dramaRun) advanceDramaScript(e *model.DramaEpisode, label string) (bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.AdvanceDramaScript(e, label)
	return value, dramaTickError(err)
}
func (r *dramaRun) backfillEpisodeTails(e *model.DramaEpisode, segments []model.DramaSegment) ([]model.DramaSegment, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.BackfillEpisodeTails(e, segments)
	return value, dramaTickError(err)
}
func (r *dramaRun) enqueueParallelSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	value, err := tick.EnqueueParallelSegmentVideos(e, segments, requestedOnly)
	return value, dramaTickError(err)
}
func (r *dramaRun) castLookup(id string) (model.DramaCast, bool) {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return tick.CastLookup(id)
}
func (r *dramaRun) markRunning(job *model.DramaJob) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.MarkRunning(job))
}
func (r *dramaRun) applyJob(job *model.DramaJob, task *model.Task) error {
	tick := r.dramaTick()
	defer r.syncDramaTick(tick)
	return dramaTickError(tick.ApplyJob(job, task))
}
