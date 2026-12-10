package drama

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func validateDramaSegmentDuration(draft dramaSegmentDraft, segment model.DramaSegment, request DramaSegmentRequest, profile dramaVideoProfile) error {
	if draft.View.DurationMs > int64(request.MaxVideoSeconds)*1000 {
		return errors.New("剧情段超过所选视频模型的时长上限，请调整分镜时长或重新改编")
	}
	if profile.video != nil {
		if err := dramaSegmentDurationError(segment.SegmentIndex, request.Seconds, profile.video.Duration); err != nil {
			return err
		}
	}
	return nil
}

// Select continuity mode and reserve image capacity before numbering references.
func (s *Runtime) prepareDramaSegmentOperation(settings DramaSettings, draft dramaSegmentDraft, previous *model.DramaSegment, profile dramaVideoProfile, request *DramaSegmentRequest) ([]any, []string, int, bool, error) {
	refs := []any{}
	header := []string{}
	if previous != nil {
		request.Operation = "image_to_video"
		request.FirstFramePending = previous.VideoStatus != model.DramaMediaReady || previous.TailFrameResourceID == ""
		if !request.FirstFramePending {
			request.FirstFrameResourceID = previous.TailFrameResourceID
			ref, err := s.dramaResourceReference(previous.TailFrameResourceID, "first-frame", "first_frame")
			if err != nil {
				return nil, nil, 0, false, err
			}
			refs = append(refs, ref)
		}
		header = append(header, "首帧图为上一段视频的最后一帧，不占参考图编号。")
	} else if profile.supports("reference_to_video") {
		request.Operation = "reference_to_video"
	} else {
		request.Operation = "text_to_video"
	}
	if !profile.supports(request.Operation) {
		if request.Operation == "image_to_video" {
			return nil, nil, 0, false, errors.New(profile.continuityIssue(settings))
		}
		return nil, nil, 0, false, fmt.Errorf("所选模型不支持本段所需的 %s", request.Operation)
	}
	capacity := profile.MaxImages
	if previous != nil {
		capacity--
	}
	if request.Operation == "text_to_video" {
		capacity = 0
	}
	// 自动取参考图时按“每段最多参考图”收紧，人物排在最前，优先保证角色一致；手动指定的段只受模型上限约束。
	settingLimited := draft.View.ReferenceMode != "custom" && settings.ReferenceLimit > 0 && settings.ReferenceLimit < capacity
	if settingLimited {
		capacity = settings.ReferenceLimit
	}
	request.ReferenceCapacity, request.ModelMaxImages = max(capacity, 0), profile.MaxImages
	if request.Operation == "text_to_video" && len(draft.View.Request.References) > 0 {
		request.Warning = "所选视频模型不支持参考图生视频，本段按文生视频生成，人物、道具与场景只按文字设定"
	}
	return refs, header, capacity, settingLimited, nil
}

// Keep preview warnings and provider prompt reference numbering identical.
func completeDramaSegmentDescription(request *DramaSegmentRequest, settings DramaSettings, draft dramaSegmentDraft, segment model.DramaSegment, profile dramaVideoProfile, header, missing, overflow []string) {
	for _, reference := range request.AudioReferences {
		if reference.Sent {
			header = append(header, reference.Label+"："+reference.Name+"的声音（本段"+reference.Name+"的对白音色、语气与说话方式以此为准）")
		}
	}
	if request.Warning == "" {
		notes := []string{}
		if len(missing) > 0 {
			notes = append(notes, "参考图未就绪，本段按文字设定生成："+strings.Join(missing, "、")+"；重新生成参考图后再生成本段，形象更一致")
		}
		if request.ReferenceLimited {
			notes = append(notes, fmt.Sprintf("本段引用 %d 个设定，按每段最多 %d 张参考图发送，其余按文字设定；可在生成依据里手动调整", len(draft.View.Request.References), settings.ReferenceLimit))
		}
		if len(overflow) > 0 {
			notes = append(notes, fmt.Sprintf("超出视频模型参考图上限（%d 张，含首帧），按文字设定生成：%s", profile.MaxImages, strings.Join(overflow, "、")))
		}
		request.Warning = strings.Join(notes, "；")
	}
	request.Header = strings.Join(header, "\n")
	// 正文里的“参考图N”必须对应本段的参考图；换参考图后手写的提示词可能还留着旧编号。
	if unknown := production.UnknownReferenceTokens(kernel.FirstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt), len(request.References)); len(unknown) > 0 {
		request.UnknownReferences = unknown
		request.Warning = fmt.Sprintf("提示词里的 %s 不是本段的参考图（本段共 %d 张），生成前请改成正确的编号", strings.Join(unknown, "、"), len(request.References))
	}
}

func (r *dramaRun) submitDramaSegmentDraft(job *model.DramaJob, segment *model.DramaSegment, shots []model.DramaShot, rows []model.DramaSegment) (*model.Task, bool, error) {
	casts := map[string]model.DramaCast{}
	for _, cast := range r.casts {
		casts[cast.ID] = cast
	}
	var previous *model.DramaSegment
	for i := range rows {
		if rows[i].ID == segment.ID && i > 0 && !r.settings.ParallelVideo() {
			previous = &rows[i-1]
		}
	}
	for _, draft := range buildDramaSegmentDrafts(r.settings, r.meta, shots, casts, rows) {
		if draft.View.Index != segment.SegmentIndex {
			continue
		}
		request, refs, audios, err := r.s.prepareDramaSegment(r.settings, draft, *segment, previous, casts)
		if err != nil {
			return nil, false, err
		}
		if segment.PromptSeconds > 0 && segment.PromptSeconds != request.Seconds {
			return nil, false, errors.New("所选模型时长档位与提示词不同，请先用该模型重新撰写提示词")
		}
		if len(request.UnknownReferences) > 0 {
			return nil, false, errors.New(request.Warning)
		}
		if request.FirstFramePending {
			return nil, true, nil
		}
		if err := r.validateDramaTaskMediaOwnership(refs, audios); err != nil {
			return nil, false, err
		}
		return r.submitPreparedDramaSegment(job, segment, request, refs, audios, previous)
	}
	return nil, false, errors.New("剧情段没有对应分镜")
}

// Build provider input only after preview and ownership checks have passed.
func (r *dramaRun) submitPreparedDramaSegment(job *model.DramaJob, segment *model.DramaSegment, request DramaSegmentRequest, refs, audios []any, previous *model.DramaSegment) (*model.Task, bool, error) {
	metadata := r.metadata(job)
	metadata["videoEditOperation"] = request.Operation
	if previous != nil {
		metadata["videoStartFrameNodeId"] = "first-frame"
	}
	// 画面参数与声音开关取自预演：比例或分辨率标签按模型能力合同换算，不出声的模型显式关闭声音。
	config := map[string]any{"videoSeconds": itoa(request.Seconds), "videoGenerateAudio": strconv.FormatBool(request.GenerateAudio)}
	dramaVideoScreen{Size: request.Size, Resolution: request.Resolution}.apply(config)
	prompt := strings.TrimSpace(request.Header + "\n\n" + kernel.FirstNonEmpty(segment.VideoPromptOverride, segment.VideoPrompt))
	if chars := utf8.RuneCountInString(prompt); request.PromptMaxChars > 0 && chars > request.PromptMaxChars {
		if strings.TrimSpace(segment.VideoPromptOverride) != "" {
			return nil, false, fmt.Errorf("手动改写的视频提示词加上开头的参考图说明共 %d 个字符，超过所选视频模型上限 %d 个字符；请精简改写内容，或恢复模型版本后按上限重新撰写", chars, request.PromptMaxChars)
		}
		// 模型撰写的版本放不下（换了上限更小的模型，或参考图说明变长）：退回待撰写，按当前上限重写后再提交，不截断。
		if _, err := r.s.repo.updateDramaSegmentRevision(segment.ID, segment.Revision, map[string]any{"prompt_status": "", "prompt_error": ""}); err != nil {
			return nil, false, err
		}
		return nil, true, nil
	}
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision, Seconds: request.Seconds})
	job.PayloadJSON = string(payload)
	input := map[string]any{"config": config, "referenceImages": refs, "metadata": metadata}
	if len(audios) > 0 {
		input["referenceAudios"] = audios
	}
	task, err := r.createTaskWith(job, segmentVideoChoice(*segment, r.settings.Models.Video), "video", request.Operation, prompt, input)
	return task, false, err
}
