package drama

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
)

func (r *Tick) Submit(job *model.DramaJob) (*model.Task, bool, error) {
	switch job.Kind {
	case model.DramaJobBible:
		return r.SubmitBible(job)
	case model.DramaJobPlan:
		return r.SubmitPlan(job)
	case model.DramaJobScript:
		episode, err := r.repo.DramaEpisode(r.project.ID, job.EpisodeID)
		if err != nil {
			return nil, false, err
		}
		job.PayloadJSON = encodeRevision(episode.Revision)
		return r.SubmitScript(job)
	case model.DramaJobCastImage:
		cast, err := r.repo.DramaCast(r.project.ID, job.CastID)
		if err != nil {
			return nil, false, err
		}
		job.PayloadJSON = encodeRevision(cast.Revision)
		return r.SubmitCastImage(job)
	case model.DramaJobSegmentVideo:
		return r.tasks.SubmitSegmentVideo(job)
	case model.DramaJobRender:
		return r.SubmitRender(job)
	case model.DramaJobSegmentPrompt:
		return r.SubmitSegmentPrompt(job)
	}
	return nil, true, nil
}

func (r *Tick) SubmitSegmentPrompt(job *model.DramaJob) (*model.Task, bool, error) {
	segment, err := r.repo.DramaSegment(r.project.ID, job.ShotID)
	if err != nil {
		return nil, false, err
	}
	job.PayloadJSON = encodeRevision(segment.Revision)
	if segment.PromptStatus != "" {
		return nil, true, nil
	}
	shots, err := r.repo.DramaShots(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	castByID := make(map[string]model.DramaCast, len(r.casts))
	for _, cast := range r.casts {
		castByID[cast.ID] = cast
	}
	rows, err := r.repo.DramaSegments(segment.EpisodeID)
	if err != nil {
		return nil, false, err
	}
	drafts := BuildSegmentDrafts(r.settings, *r.meta, shots, castByID, rows)
	for position, draft := range drafts {
		if draft.View.Index != segment.SegmentIndex {
			continue
		}
		previous := ""
		if position > 0 {
			last := drafts[position-1].Shots[len(drafts[position-1].Shots)-1]
			previous = strings.TrimSpace(strings.Join([]string{last.Action, last.VideoPrompt, last.Dialogue}, "；"))
		}
		profile, err := r.models.VideoProfile(segmentVideoChoice(*segment, r.settings.Models.Video))
		if err != nil {
			return nil, false, err
		}
		if draft.View.DurationMs > int64(profile.maxSeconds())*1000 {
			return nil, false, errors.New("剧情段时长超过所选模型上限")
		}
		seconds := production.SnapVideoSeconds(draft.View.DurationMs, profile.Durations)
		// 并行出片不带上一段尾帧，提示词不能写“首帧承接上一段”。
		draft.Input.FirstFrame = position > 0 && !r.settings.ParallelVideo()
		if len(draft.Input.Shots) > 0 {
			draft.Input.Shots[len(draft.Input.Shots)-1].DurationMs += int64(seconds)*1000 - draft.View.DurationMs
		}
		maxChars, err := r.segmentPromptBudget(profile, draft, segment, rows, castByID)
		if err != nil {
			return nil, false, err
		}
		// 文本模型数字数常常超出要求，写作目标比硬上限再留一成；硬上限在结果回写时校验。
		draft.Input.MaxChars = maxChars * 9 / 10
		payload, _ := json.Marshal(RevisionPayload{Revision: segment.Revision, Seconds: seconds, MaxChars: maxChars})
		job.PayloadJSON = string(payload)
		skill, err := r.models.WritingSkill(r.project.UserID, r.settings.PromptSkill, "视频提示词")
		if err != nil {
			return nil, false, err
		}
		prompt := production.SegmentWriterPrompt(draft.Input, production.SegmentVideoPrompt(draft.Input), previous, skill)
		task, err := r.createTaskWith(job, r.settings.Models.TextFor(StepPrompt), "text", "text", prompt, r.textInput(job, production.SegmentWriterSystemPrompt(), StepPrompt))
		return task, false, err
	}
	return nil, true, nil
}

const PromptCondenseAttempts = 2

func (r *Tick) segmentPromptBudget(profile VideoProfile, draft SegmentDraft, segment *model.DramaSegment, rows []model.DramaSegment, casts map[string]model.DramaCast) (int, error) {
	if profile.PromptMaxChars <= 0 {
		return 0, nil
	}
	var previous *model.DramaSegment
	for i := range rows {
		if rows[i].ID == segment.ID && i > 0 && !r.settings.ParallelVideo() {
			previous = &rows[i-1]
		}
	}
	// 预演失败（如画幅不符）不阻止撰写：提交视频时会报出同一原因，届时也会再核对一次字数。
	castRows := make([]model.DramaCast, 0, len(casts))
	for _, cast := range casts {
		castRows = append(castRows, cast)
	}
	header := r.models.SegmentHeader(r.settings, draft, *segment, previous, castRows)
	return production.SegmentPromptBodyBudget(profile.PromptMaxChars, header)
}

func (r *Tick) ApplySegmentPrompt(job *model.DramaJob, task *model.Task) error {
	text, err := TaskText(task)
	if err != nil {
		return err
	}
	prompt := production.CleanWrittenPrompt(text)
	if utf8.RuneCountInString(prompt) < 50 {
		return errors.New("模型返回的视频提示词过短")
	}
	var payload RevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if chars := utf8.RuneCountInString(prompt); payload.MaxChars > 0 && chars > payload.MaxChars {
		if payload.Condensed < PromptCondenseAttempts {
			return r.CondenseSegmentPrompt(job, payload, prompt, chars)
		}
		// 自动精简后仍超长：保存这一版供手动精简，本段标记失败；不截断，也不提交注定被拒的视频。
		if _, err := r.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_prompt": kernel.TruncateRunes(prompt, 12000), "prompt_seconds": payload.Seconds}); err != nil {
			return err
		}
		return &ResultIssue{Message: fmt.Sprintf("视频提示词 %d 个字符，自动精简 %d 次后仍超过本段上限 %d 个字符（视频模型上限减去开头的参考图说明）；请手动精简后保存，或重新撰写", chars, payload.Condensed, payload.MaxChars)}
	}
	_, err = r.repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_prompt": kernel.TruncateRunes(prompt, 12000), "prompt_status": model.DramaMediaReady, "prompt_error": "", "prompt_seconds": payload.Seconds})
	return err
}

func (r *Tick) CondenseSegmentPrompt(job *model.DramaJob, payload RevisionPayload, prompt string, chars int) error {
	segment, err := r.repo.DramaSegment(r.project.ID, job.ShotID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if segment.Revision != payload.Revision {
		// 撰写期间镜头或参考图已改，这一版作废，调度会按新素材重写。
		return nil
	}
	// 计数随绑定一起落库；提交失败时恢复原值，不占用用户重试时的精简次数。
	previousPayload := job.PayloadJSON
	payload.Condensed++
	encoded, _ := json.Marshal(payload)
	job.PayloadJSON = string(encoded)
	task, err := r.createTaskWith(job, r.settings.Models.TextFor(StepPrompt), "text", "text", production.SegmentCondensePrompt(prompt, payload.MaxChars), r.textInput(job, production.SegmentCondenseSystemPrompt(), StepPrompt))
	if err != nil {
		job.PayloadJSON = previousPayload
		if errors.Is(err, repository.ErrDramaJobChanged) {
			return &SyncDeferred{cause: err}
		}
		return &ResultIssue{Message: fmt.Sprintf("视频提示词 %d 个字符，超过本段上限 %d 个字符，自动精简未能提交：%s", chars, payload.MaxChars, err.Error())}
	}
	return &JobContinued{TaskID: task.ID}
}

func (r *Tick) metadata(job *model.DramaJob) map[string]any {
	return map[string]any{"source": "drama_production", "dramaJobId": job.ID, "domainProjectId": r.project.ID, "episodeId": job.EpisodeID, "shotId": job.ShotID}
}

func (r *Tick) createTask(job *model.DramaJob, capability string, operation string, prompt string, input map[string]any) (*model.Task, error) {
	return r.createTaskWith(job, r.settings.Models.ChoiceFor(capability), capability, operation, prompt, input)
}

func (r *Tick) createTaskWith(job *model.DramaJob, choice ModelChoice, capability string, operation string, prompt string, input map[string]any) (*model.Task, error) {
	if choice.Empty() {
		return nil, fmt.Errorf("没有可用的%s模型", map[string]string{"text": "文本", "image": "图片", "video": "视频"}[capability])
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
	}
	if choice.ChannelID != "" {
		config["channelId"], config["model"], config["channelModelKey"] = choice.ChannelID, choice.ModelKey, choice.ModelKey
	}
	input["config"], input["mode"], input["prompt"] = config, capability, prompt
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req := TaskRequest{ProjectID: r.project.ID, Type: "canvas_" + capability, Operation: operation, Prompt: prompt, LogicalModelID: choice.LogicalModelID, Model: choice.ModelKey, Input: raw}
	task, err := r.tasks.SubmitTask(job, req)
	var modelErr *kernel.ModelError
	if !r.tasks.LegacyTaskHook() && errors.As(err, &modelErr) && modelErr.ErrorCode == kernel.ErrCodeInvalidModelSelection {
		return nil, r.models.ModelUnavailable(capability, choice, "不可用（"+modelErr.Error()+"）")
	}

	return task, err
}

func (r *Tick) ImageRequest(kind string) ImageRequest {
	if r.imageSizes == nil {
		r.imageSizes = map[string]ImageRequest{}
	}
	choice, ratio, tier := r.settings.Models.ImageFor(kind), r.CastImageRatio(kind), r.settings.Assets.ResolutionFor(kind)
	key := ChoiceCacheKey(choice) + "|" + ratio + "|" + tier
	request, cached := r.imageSizes[key]
	if !cached {
		request = r.models.ImageRequest(choice, ratio, tier)
		r.imageSizes[key] = request
	}
	return request
}

func ChoiceCacheKey(choice ModelChoice) string {
	if choice.LogicalModelID != "" {
		return "l:" + choice.LogicalModelID
	}
	return "c:" + choice.ChannelID + ":" + choice.ModelKey
}

func (r *Tick) CastImageRatio(kind string) string {
	if kind == "character" {
		return r.settings.Assets.CharacterRatio
	}
	return production.AssetImageRatio
}
