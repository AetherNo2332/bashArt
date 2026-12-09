package drama

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	taskmod "yingce/backend/internal/task"
)

func (r *Tick) ApplyScriptShots(episode *model.DramaEpisode, scripted []production.ScriptShot, hints []production.ScriptCast, info production.ScriptEpisode, imported bool) error {
	shotMs := r.settings.Storyboard.ShotMs
	if imported {
		shotMs = r.settings.Storyboard.ImportedShotMs
	}
	casts, err := r.repo.DramaCasts(r.project.ID)
	if err != nil {
		return err
	}
	// 本集对应的原著章节序号（从 1 起），用于按章节选默认造型。
	chapterNumbers, err := r.DramaEpisodeChapterNumbers(episode)
	if err != nil {
		return err
	}
	hintByKey := map[string]production.ScriptCast{}
	lookHints := map[string]production.ScriptCast{}
	for _, hint := range hints {
		if hint.Kind == "look" {
			lookHints[production.NormalizeName(hint.Name)+"|"+production.NormalizeName(hint.Look)] = hint
			continue
		}
		hintByKey[hint.Kind+"|"+production.NormalizeName(hint.Name)] = hint
	}
	characters, props, scenes := KindIndex(casts, "character"), KindIndex(casts, "prop"), KindIndex(casts, "scene")
	now := time.Now()
	var created []model.DramaCast
	position := len(casts)
	// looksByCharacter 既含作品圣经建的造型，也含本集剧本即时建的造型；按名称找本镜要用的造型行。
	looksByCharacter := map[string][]model.DramaCast{}
	for _, cast := range casts {
		if cast.Kind == "character" && cast.ParentID != "" {
			looksByCharacter[cast.ParentID] = append(looksByCharacter[cast.ParentID], cast)
		}
	}
	resolve := func(index *production.CastIndex, kind string, name string) string {
		name = strings.TrimSpace(name)
		if name == "" || production.IsNarrator(name) {
			return ""
		}
		if id, ok := index.Lookup(name); ok {
			return id
		}
		// 剧本里首次出现的人物或地点即时建档，后续集通过别名归并复用；剧本给了外观就一并写入，参考图才有依据。
		cast := model.DramaCast{ID: kernel.NewID(), ProjectID: r.project.ID, Kind: kind, Name: kernel.TruncateRunes(name, 60), AliasesJSON: "[]", Position: position, CreatedAt: now, UpdatedAt: now}
		if hint, ok := hintByKey[kind+"|"+production.NormalizeName(name)]; ok {
			cast.Appearance = kernel.TruncateRunes(hint.Appearance, 1000)
			if kind == "character" {
				cast.VoiceInstructions = kernel.TruncateRunes(hint.Voice, 500)
			}
		}
		position++
		created = append(created, cast)
		index.Add(cast.ID, cast.Name)
		return cast.ID
	}
	// resolveLook 为出镜角色挑出本镜造型行 ID：先看镜头指定的造型名，再看本集默认造型；
	// 剧本给了新造型名（looks 里有、设定表没有）时即时建一行造型。chapters 是本集章节序号。
	resolveLook := func(characterID, chosen string) string {
		if characterID == "" {
			return ""
		}
		existing := looksByCharacter[characterID]
		if id := ResolveShotLook(model.DramaCast{ID: characterID}, existing, chosen, chapterNumbers); id != "" {
			return id
		}
		name := strings.TrimSpace(chosen)
		if name == "" || production.IsBaseLookName(name) {
			return ""
		}
		hint, ok := lookHints[LookHintKey(casts, characterID)+"|"+production.NormalizeName(name)]
		if !ok || strings.TrimSpace(hint.Appearance) == "" {
			return ""
		}
		appearanceKey := production.NormalizeName(hint.Appearance)
		for _, cast := range append(append([]model.DramaCast{}, casts...), created...) {
			if cast.ID == characterID && production.NormalizeName(cast.Appearance) == appearanceKey {
				return ""
			}
			if cast.ParentID == characterID && production.NormalizeName(cast.Appearance) == appearanceKey {
				return cast.ID
			}
		}
		look := model.DramaCast{ID: kernel.NewID(), ProjectID: r.project.ID, Kind: "character", ParentID: characterID, Name: CastName(casts, created, characterID), LookName: kernel.TruncateRunes(name, 60), Appearance: kernel.TruncateRunes(hint.Appearance, 1000), Position: position, CreatedAt: now, UpdatedAt: now}
		position++
		created = append(created, look)
		looksByCharacter[characterID] = append(looksByCharacter[characterID], look)
		return look.ID
	}
	shots := make([]model.DramaShot, 0, len(scripted))
	for index, item := range scripted {
		// 剧本列出的人物与道具全部挂到镜头上；每段实际发几张参考图由“每段最多参考图”和模型上限决定，人物优先。
		castIDs := []string{}
		lookIDs := []string{}
		resolveCharacter := func(name string) {
			id := resolve(characters, "character", name)
			if id == "" || slices.Contains(castIDs, id) {
				return
			}
			castIDs = append(castIDs, id)
			if lookID := resolveLook(id, item.Looks[strings.TrimSpace(name)]); lookID != "" && !slices.Contains(lookIDs, lookID) {
				lookIDs = append(lookIDs, lookID)
			}
		}
		for _, name := range item.Characters {
			resolveCharacter(name)
		}
		resolveCharacter(item.Speaker)
		propIDs := []string{}
		for _, name := range item.Props {
			if id := resolve(props, "prop", name); id != "" && !slices.Contains(propIDs, id) {
				propIDs = append(propIDs, id)
			}
		}
		shot := model.DramaShot{ID: kernel.NewID(), ProjectID: r.project.ID, EpisodeID: episode.ID, Position: index, Scene: kernel.TruncateRunes(item.Scene, 120), SceneCastID: resolve(scenes, "scene", item.Scene), CastIDsJSON: EncodeStringList(castIDs), LookCastIDsJSON: EncodeStringList(lookIDs), PropIDsJSON: EncodeStringList(propIDs), Speaker: kernel.TruncateRunes(item.Speaker, 60), Dialogue: kernel.TruncateRunes(item.Dialogue, MaxDialogueRunes), Action: kernel.TruncateRunes(item.Action, 1000), ShotSize: kernel.TruncateRunes(item.ShotSize, 30), Camera: kernel.TruncateRunes(item.Camera, 60), DurationMs: shotMs(item.DurationSeconds, item.Dialogue), ImagePrompt: kernel.TruncateRunes(item.ImagePrompt, 2000), VideoPrompt: kernel.TruncateRunes(item.VideoPrompt, 2000), SourceQuote: kernel.TruncateRunes(item.SourceQuote, 300), Transition: production.NormalizeTransition(item.Transition), CreatedAt: now, UpdatedAt: now}
		shots = append(shots, shot)
	}
	return r.persistDramaScriptShots(episode, shots, created, info)
}

const MaxDialogueRunes = 500

func (r *Tick) DramaEpisodeChapterNumbers(episode *model.DramaEpisode) ([]int, error) {
	ids := DecodeStringList(episode.ChapterIDsJSON)
	if len(ids) == 0 {
		return nil, nil
	}
	units, err := r.repo.DramaChaptersByIDs(r.project.ID, ids)
	if err != nil {
		return nil, err
	}
	numbers := make([]int, 0, len(units))
	for _, unit := range units {
		numbers = append(numbers, unit.Position+1)
	}
	return numbers, nil
}

func LookHintKey(casts []model.DramaCast, characterID string) string {
	for _, cast := range casts {
		if cast.ID == characterID {
			return production.NormalizeName(cast.Name)
		}
	}
	return ""
}

func CastName(casts, created []model.DramaCast, characterID string) string {
	for _, cast := range append(append([]model.DramaCast{}, casts...), created...) {
		if cast.ID == characterID {
			return cast.Name
		}
	}
	return ""
}

func KindIndex(casts []model.DramaCast, kind string) *production.CastIndex {
	index := production.NewCastIndex()
	for _, cast := range casts {
		if cast.Kind == kind {
			index.Add(cast.ID, append([]string{cast.Name}, DecodeStringList(cast.AliasesJSON)...)...)
		}
	}
	return index
}

func TaskResource(task *model.Task) string {
	if id, _ := taskmod.OutputResource(task.ResultJSON, task.Type); id != "" {
		return id
	}
	var value any
	if json.Unmarshal([]byte(task.ResultJSON), &value) != nil {
		return ""
	}
	var find func(any) string
	find = func(node any) string {
		switch item := node.(type) {
		case map[string]any:
			if id, ok := item["resourceId"].(string); ok && strings.TrimSpace(id) != "" {
				return strings.TrimSpace(id)
			}
			for _, child := range item {
				if id := find(child); id != "" {
					return id
				}
			}
		case []any:
			for _, child := range item {
				if id := find(child); id != "" {
					return id
				}
			}
		}
		return ""
	}
	return find(value)
}

func (r *Tick) ApplyCastImage(job *model.DramaJob, task *model.Task) error {
	resourceID := TaskResource(task)
	if resourceID == "" {
		return errors.New("参考图任务没有返回图片")
	}
	// 版本始终入库；只有槽位仍在等待本任务时才切换当前参考图，用户期间发起的重做不会被旧结果覆盖。
	if err := r.repo.CreateDramaTake(&model.DramaTake{ID: kernel.NewID(), ProjectID: r.project.ID, OwnerID: job.CastID, Kind: "cast", ResourceID: resourceID, TaskID: task.ID, Prompt: kernel.TruncateRunes(task.Prompt, 2000), CreatedAt: time.Now()}); err != nil {
		return err
	}
	// 有的模型会无视尺寸参数出方图：画幅明显不符时不设为当前参考图（否则会带进每个剧情段），
	// 结果保留在版本记录里，设定标记失败并写明实际尺寸。
	if cast, err := r.repo.DramaCast(r.project.ID, job.CastID); err == nil {
		ratio := r.CastImageRatio(cast.Kind)
		if resource, err := r.repo.ResourceForUser(r.project.UserID, resourceID); err == nil && resource != nil && r.models.ImageRatioMismatch(resource.Width, resource.Height, ratio) {
			return &ResultIssue{Message: fmt.Sprintf("图片模型返回了 %d×%d（%s）的参考图，与要求的 %s 不符；结果已保留在版本记录中，请换用支持 %s 的图片模型后重新生成", resource.Width, resource.Height, r.models.RatioLabel(fmt.Sprintf("%dx%d", resource.Width, resource.Height)), ratio, ratio)}
		}
	}
	_, err := r.repo.UpdateDramaCastIf(job.CastID, []string{model.DramaMediaRunning, model.DramaMediaQueued}, map[string]any{"image_resource_id": resourceID, "image_status": model.DramaMediaReady, "image_version": gorm.Expr("image_version + 1")})
	return err
}

func (r *Tick) ApplyRender(job *model.DramaJob, task *model.Task) error {
	var result struct {
		ResourceID  string `json:"resourceId"`
		DurationMs  int64  `json:"durationMs"`
		SubtitleSRT string `json:"subtitleSrt"`
	}
	if err := json.Unmarshal([]byte(task.ResultJSON), &result); err != nil || result.ResourceID == "" {
		return errors.New("成片渲染没有返回视频")
	}
	episode, err := r.repo.DramaEpisode(r.project.ID, job.EpisodeID)
	if err != nil {
		return err
	}
	if err := r.repo.CreateDramaTake(&model.DramaTake{ID: kernel.NewID(), ProjectID: r.project.ID, OwnerID: episode.ID, Kind: "final", ResourceID: result.ResourceID, TaskID: task.ID, DurationMs: result.DurationMs, CreatedAt: time.Now()}); err != nil {
		return err
	}
	var payload RevisionPayload
	_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
	if episode.Stage != model.DramaEpisodeRender || episode.Revision != payload.Revision {
		return nil
	}
	_, err = r.repo.UpdateDramaEpisodeIfRevision(episode.ID, episode.Revision, map[string]any{"final_resource_id": result.ResourceID, "subtitle_srt": result.SubtitleSRT, "final_stale": false, "duration_ms": result.DurationMs, "stage": model.DramaEpisodeDone, "error": ""})
	return err
}

func (r *Tick) persistDramaScriptShots(episode *model.DramaEpisode, shots []model.DramaShot, created []model.DramaCast, info production.ScriptEpisode) error {
	profile, err := r.models.VideoProfile(r.settings.Models.Video)
	if err != nil {
		return err
	}
	// 说完长台词的镜头可能超过视频模型单次上限：夹到上限而不是整集失败，台词保持原样，用户可在剧本里拆镜。
	limit := int64(profile.maxSeconds()) * 1000
	var total int64
	for i := range shots {
		if limit > 0 && shots[i].DurationMs > limit {
			shots[i].DurationMs = limit
		}
		total += shots[i].DurationMs
	}
	AssignSegments(shots, r.settings.Storyboard.SegmentLimits(profile.Durations))
	if err := r.repo.CreateDramaCasts(created); err != nil {
		return err
	}
	fields := map[string]any{"shot_count": len(shots), "duration_ms": total, "stage": model.DramaEpisodePrompts, "error": "", "approved": false}
	if strings.TrimSpace(episode.Synopsis) == "" && info.Synopsis != "" {
		fields["synopsis"], fields["hook"], fields["cliffhanger"] = kernel.TruncateRunes(info.Synopsis, 1000), kernel.TruncateRunes(info.Hook, 300), kernel.TruncateRunes(info.Cliffhanger, 300)
	}
	revision := episode.Revision
	_, err = r.repo.ApplyDramaScript(episode.ID, &revision, fields, shots)
	return err
}
