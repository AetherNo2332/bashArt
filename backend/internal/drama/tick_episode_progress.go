package drama

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func (r *Tick) ManualMedia() bool { return r.settings.MediaMode == MediaManual }

func (r *Tick) AssetsReleased() bool { return !r.ManualMedia() || r.production.AssetsReleased }

func (r *Tick) MediaHeld(episode *model.DramaEpisode) bool {
	return MediaHeld(r.settings, episode)
}

func (r *Tick) SampleBlocked(episode *model.DramaEpisode) bool {
	return SampleBlocked(r.settings, r.production, episode)
}

func (r *Tick) AdvanceEpisode(e *model.DramaEpisode, loadedStage string) error {
	label := fmt.Sprintf("第 %d 集", e.Number)
	segments, err := r.repo.dramaSegments(e.ID)
	if err != nil {
		return err
	}
	// 从画布采用的视频可能只写入了视频（Agent 在事务内采用不做存储 IO），尾帧在后台补抽，不阻塞调度循环；
	// 补抽结果按段版本写回，完成后唤醒调度，下一段在下一轮拿到首帧。
	segments, err = r.BackfillEpisodeTails(e, segments)
	if err != nil {
		return err
	}
	switch e.Stage {
	case model.DramaEpisodeScript:
		handled, err := r.AdvanceDramaScript(e, label)
		if err != nil || handled {
			return err
		}
	case model.DramaEpisodePrompts:
		if err := r.AdvanceDramaPrompts(e, segments); err != nil {
			return err
		}
	case model.DramaEpisodeReview:
		if err := r.AdvanceDramaReview(e, segments); err != nil {
			return err
		}
	case model.DramaEpisodeVideo:
		ready, err := r.EnqueueSegmentVideos(e, segments, false)
		if err != nil {
			return err
		}
		if ready {
			e.Stage = model.DramaEpisodeRender
		}
	case model.DramaEpisodeRender:
		if e.Error == "" {
			r.enqueue(model.DramaJobRender, e.ID, "", "", EpisodePriority(RankRender, e.Number), label+" 合成成片", nil)
		}
	case model.DramaEpisodeDone:
		if FinalStaleReopen(e) {
			e.Stage = model.DramaEpisodeVideo
		}
	}
	if e.Stage != loadedStage {
		_, err = r.repo.updateDramaEpisodeIfRevision(e.ID, e.Revision, map[string]any{"stage": e.Stage})
	}
	return err
}

func (r *Tick) AdvanceDramaReview(e *model.DramaEpisode, segments []model.DramaSegment) error {
	if ReviewCleared(r.settings, r.production, e) {
		e.Stage = model.DramaEpisodeVideo
		return nil
	}
	_, err := r.EnqueueSegmentVideos(e, segments, true)
	return err
}

func (r *Tick) EnqueueSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	if len(segments) == 0 {
		return false, nil
	}
	if r.settings.ParallelVideo() {
		return r.EnqueueParallelSegmentVideos(e, segments, requestedOnly)
	}
	var shots []model.DramaShot
	for i, seg := range segments {
		if SegmentVideoDone(seg) {
			continue
		}
		// Edits mark media stale; only an explicit request may regenerate it.
		wanted := SegmentVideoWanted(seg, requestedOnly)
		if !wanted {
			return false, nil
		}
		if shots == nil {
			loaded, err := r.repo.dramaShots(e.ID)
			if err != nil {
				return false, err
			}
			shots = loaded
		}
		if VideoWaitReason(r.settings, r.production, e, segments, i, shots, r.CastLookup) == "" {
			r.enqueue(model.DramaJobSegmentVideo, e.ID, seg.ID, "", SegmentPriority(RankVideo, e.Number, seg.SegmentIndex), fmt.Sprintf("第 %d 集 第 %d 段视频", e.Number, seg.SegmentIndex+1), nil)
		}
		return false, nil
	}
	return true, nil
}

func (r *Tick) AdvanceDramaPrompts(e *model.DramaEpisode, segments []model.DramaSegment) error {
	ready := len(segments) > 0
	for _, seg := range segments {
		if !PromptReady(seg) {
			ready = false
		}
	}
	if ready {
		e.Stage = model.DramaEpisodeReview
	} else if _, err := r.EnqueueSegmentVideos(e, segments, true); err != nil {
		// 用户逐段点了“生成视频”的段不必等全集提示词写完。
		return err
	}
	return nil
}

func (r *Tick) AdvanceDramaScript(e *model.DramaEpisode, label string) (bool, error) {
	if e.Error != "" || r.active[jobKey(model.DramaJobScript, e.ID, "", "")] {
		return false, nil
	}
	handled, err := r.ApplyDirectStoryboard(e)
	if err != nil {
		return false, err
	}
	if handled {
		// 分镜已直接写入（阶段与版本由 ApplyDramaScript 更新）或已记录错误，本轮不再回写阶段。
		return true, nil
	}
	r.enqueue(model.DramaJobScript, e.ID, "", "", EpisodePriority(RankScript, e.Number), label+" 剧本与分镜", nil)
	return false, nil
}

func (r *Tick) BackfillEpisodeTails(e *model.DramaEpisode, segments []model.DramaSegment) ([]model.DramaSegment, error) {
	var err error
	started := false
	for _, segment := range segments {
		if segment.VideoStatus != model.DramaMediaReady || segment.VideoResourceID == "" || segment.TailFrameResourceID != "" {
			continue
		}
		tails, userID, segment := r.tails, r.project.UserID, segment
		started = tails.StartTail(segment.VideoResourceID, func() error {
			if err := tails.BackfillTail(userID, segment); err != nil {
				slog.Warn("drama tail backfill failed", "project", segment.ProjectID, "segment", segment.ID, "error", err)
			}
			return nil
		}) || started
	}
	if started {
		// 后台执行器可能已同步跑完（测试），按最新状态推进本集。
		if segments, err = r.repo.dramaSegments(e.ID); err != nil {
			return nil, err
		}
	}
	return segments, nil
}

func (r *Tick) EnqueueParallelSegmentVideos(e *model.DramaEpisode, segments []model.DramaSegment, requestedOnly bool) (bool, error) {
	var shots []model.DramaShot
	ready := true
	for i, seg := range segments {
		if SegmentVideoDone(seg) {
			continue
		}
		ready = false
		wanted := SegmentVideoWanted(seg, requestedOnly)
		if !wanted {
			continue
		}
		if shots == nil {
			loaded, err := r.repo.dramaShots(e.ID)
			if err != nil {
				return false, err
			}
			shots = loaded
		}
		if VideoWaitReason(r.settings, r.production, e, segments, i, shots, r.CastLookup) == "" {
			r.enqueue(model.DramaJobSegmentVideo, e.ID, seg.ID, "", SegmentPriority(RankVideo, e.Number, seg.SegmentIndex), fmt.Sprintf("第 %d 集 第 %d 段视频", e.Number, seg.SegmentIndex+1), nil)
		}
	}
	return ready, nil
}

func (r *Tick) CastLookup(id string) (model.DramaCast, bool) {
	cast := r.castByID[id]
	if cast == nil {
		return model.DramaCast{}, false
	}
	return *cast, true
}

func (r *Tick) MarkRunning(job *model.DramaJob) error {
	var err error
	switch job.Kind {
	case model.DramaJobSegmentPrompt:
		var payload RevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err = r.repo.updateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"prompt_status": model.DramaMediaRunning})
	case model.DramaJobCastImage:
		_, err = r.repo.updateDramaCastIf(job.CastID, []string{"", model.DramaMediaQueued}, map[string]any{"image_status": model.DramaMediaRunning})
	case model.DramaJobSegmentVideo:
		var payload RevisionPayload
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		_, err = r.repo.updateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaRunning})
	}
	return err
}

func (r *Tick) ApplyJob(job *model.DramaJob, task *model.Task) error {
	switch job.Kind {
	case model.DramaJobBible:
		return r.ApplyBible(task)
	case model.DramaJobPlan:
		return r.ApplyPlan(job, task)
	case model.DramaJobScript:
		return r.ApplyScript(job, task)
	case model.DramaJobCastImage:
		return r.ApplyCastImage(job, task)
	case model.DramaJobSegmentVideo:
		return r.tasks.ApplySegmentVideo(job, task)
	case model.DramaJobRender:
		return r.ApplyRender(job, task)
	case model.DramaJobSegmentPrompt:
		return r.ApplySegmentPrompt(job, task)
	}
	return nil
}

func TaskText(task *model.Task) (string, error) {
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || strings.TrimSpace(result.Text) == "" {
		return "", errors.New("模型没有返回文本结果")
	}
	return result.Text, nil
}

func (r *Tick) ApplyBible(task *model.Task) error {
	text, err := TaskText(task)
	if err != nil {
		return err
	}
	bible, err := production.ParseBible(text)
	if err != nil {
		return fmt.Errorf("作品圣经解析失败：%w", err)
	}
	existing, err := r.repo.dramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	if len(existing) == 0 {
		now := time.Now()
		casts := make([]model.DramaCast, 0, len(bible.Characters)+len(bible.Props)+len(bible.Scenes))
		for index, character := range bible.Characters {
			instructions := strings.TrimSpace(strings.Join(NonEmpty(character.Gender, character.Age, character.Voice), "，"))
			characterID := kernel.NewID()
			casts = append(casts, model.DramaCast{ID: characterID, ProjectID: r.project.ID, Kind: "character", Name: kernel.TruncateRunes(character.Name, 60), AliasesJSON: EncodeStringList(character.Aliases), Role: kernel.TruncateRunes(character.Role, 60), Description: kernel.TruncateRunes(character.Description, 1000), Appearance: kernel.TruncateRunes(strings.Join(NonEmpty(character.Gender, character.Age, character.Appearance), "，"), 1000), VoiceInstructions: kernel.TruncateRunes(instructions, 500), Importance: len(bible.Characters) - index, Position: index, CreatedAt: now, UpdatedAt: now})
			// 造型是角色的子行：承载这套造型的名称、外观与默认适用章节，名称/别名/声音沿用所属角色。
			for lookIndex, look := range character.Looks {
				casts = append(casts, model.DramaCast{ID: kernel.NewID(), ProjectID: r.project.ID, Kind: "character", ParentID: characterID, Name: kernel.TruncateRunes(character.Name, 60), LookName: kernel.TruncateRunes(look.Name, 60), Appearance: kernel.TruncateRunes(look.Appearance, 1000), LookFromChapter: int(look.FromChapter), LookToChapter: int(look.ToChapter), Position: index*100 + lookIndex + 1, CreatedAt: now, UpdatedAt: now})
			}
		}
		for index, prop := range bible.Props {
			casts = append(casts, model.DramaCast{ID: kernel.NewID(), ProjectID: r.project.ID, Kind: "prop", Name: kernel.TruncateRunes(prop.Name, 60), AliasesJSON: "[]", Description: kernel.TruncateRunes(prop.Description, 1000), Appearance: kernel.TruncateRunes(prop.Appearance, 1000), Position: index, CreatedAt: now, UpdatedAt: now})
		}
		for index, scene := range bible.Scenes {
			casts = append(casts, model.DramaCast{ID: kernel.NewID(), ProjectID: r.project.ID, Kind: "scene", Name: kernel.TruncateRunes(scene.Name, 60), AliasesJSON: "[]", Description: kernel.TruncateRunes(scene.Description, 1000), Appearance: kernel.TruncateRunes(scene.Appearance, 1000), Position: index, CreatedAt: now, UpdatedAt: now})
		}
		if err := r.repo.createDramaCasts(casts); err != nil {
			return err
		}
	}
	meta, _ := json.Marshal(BibleMeta{Logline: bible.Logline, Tone: bible.Tone, VisualRules: bible.VisualRules})
	r.production.BibleJSON = string(meta)
	*r.meta = ParseBibleMeta(string(meta))
	r.production.Stage = model.DramaStageProduce
	return nil
}

func NonEmpty(values ...string) []string {
	result := []string{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}

func (r *Tick) ApplyPlan(job *model.DramaJob, task *model.Task) error {
	var payload planPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if payload.Start != r.production.PlanCursor {
		// 游标已被其他回写推进，本次结果作废。
		return nil
	}
	text, err := TaskText(task)
	if err != nil {
		return err
	}
	chapters, err := r.repo.dramaChapterSummaries(r.project.ID)
	if err != nil {
		return err
	}
	if payload.End > len(chapters) {
		payload.End = len(chapters)
	}
	batch := make([]production.Chapter, 0, payload.End-payload.Start)
	for index := payload.Start; index < payload.End; index++ {
		batch = append(batch, production.Chapter{ID: chapters[index].ID, Index: index + 1, Title: chapters[index].Title})
	}
	planned, err := production.ParsePlan(text, batch)
	if err != nil {
		return fmt.Errorf("分集规划解析失败：%w", err)
	}
	next, err := r.repo.maxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	now := time.Now()
	episodes := make([]model.DramaEpisode, 0, len(planned))
	for _, item := range planned {
		next++
		ids := make([]string, 0, len(item.Chapters))
		for _, index := range item.Chapters {
			ids = append(ids, chapters[index-1].ID)
		}
		episodes = append(episodes, model.DramaEpisode{ID: kernel.NewID(), ProjectID: r.project.ID, Number: next, Title: kernel.TruncateRunes(item.Title, 60), Synopsis: kernel.TruncateRunes(item.Synopsis, 1000), Hook: kernel.TruncateRunes(item.Hook, 300), Cliffhanger: kernel.TruncateRunes(item.Cliffhanger, 300), ChapterIDsJSON: EncodeStringList(ids), SourceFormat: model.DramaSourceNovel, Stage: model.DramaEpisodeQueued, Revision: 1, CreatedAt: now, UpdatedAt: now})
	}
	expected := r.production.PlanCursor
	r.production.PlanCursor = payload.End
	r.production.PlanDone = payload.End >= len(chapters)
	return r.repo.appendDramaEpisodes(r.production, episodes, expected)
}

func (r *Tick) GroupRemainingChapters(chapters []model.ProjectUnit) error {
	next, err := r.repo.maxDramaEpisodeNumber(r.project.ID)
	if err != nil {
		return err
	}
	episodes, err := GroupChapterEpisodes(r.project.ID, next+1, chapters[r.production.PlanCursor:], r.settings.ChaptersPerEpisode, model.DramaSourceNovel, time.Now(), kernel.NewID)
	if err != nil {
		r.production.Status, r.production.PauseReason = model.DramaStatusPaused, "分集失败："+err.Error()
		return nil
	}
	expected := r.production.PlanCursor
	r.production.PlanCursor, r.production.PlanDone = len(chapters), true
	return r.repo.appendDramaEpisodes(r.production, episodes, expected)
}

func (r *Tick) ApplyScript(job *model.DramaJob, task *model.Task) error {
	text, err := TaskText(task)
	if err != nil {
		return err
	}
	scripted, err := production.ParseScript(text)
	if err != nil {
		return fmt.Errorf("分镜脚本解析失败：%w", err)
	}
	episode, err := r.repo.dramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		return err
	}
	var payload RevisionPayload
	_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
	if episode.Stage != model.DramaEpisodeScript || episode.Revision != payload.Revision {
		return nil
	}
	return r.ApplyScriptShots(episode, scripted, production.ParseScriptCast(text), production.ParseScriptEpisode(text), false)
}

func (r *Tick) ApplyDirectStoryboard(e *model.DramaEpisode) (bool, error) {
	if production.NormalizeSourceFormat(e.SourceFormat) != production.SourceStoryboard {
		return false, nil
	}
	chapters, err := r.LoadChapters(DecodeStringList(e.ChapterIDsJSON))
	if err != nil || len(chapters) == 0 {
		return false, err
	}
	texts := make([]string, 0, len(chapters))
	for _, chapter := range chapters {
		texts = append(texts, chapter.Text)
	}
	scripted, ok := production.ParseStoryboardSource(strings.Join(texts, "\n"))
	if !ok {
		return false, nil
	}
	if err := r.ApplyScriptShots(e, scripted, nil, production.ScriptEpisode{}, true); err != nil {
		return true, r.repo.updateDramaEpisodeUser(e.ID, map[string]any{"error": "分镜导入失败：" + err.Error()})
	}
	return true, nil
}
