package drama

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// SegmentView is one segment: video prompt, references, generation mode and
// the produced clip.
type SegmentView struct {
	ID string `json:"id"`
	// Revision guards optimistic concurrency when adopting a canvas clip;
	// UpdatedAt is the segment row's last update (RFC3339) and is empty when the
	// segment has no row yet.
	Revision   int64    `json:"revision"`
	UpdatedAt  string   `json:"updatedAt,omitempty"`
	Index      int      `json:"index"`
	Title      string   `json:"title"`
	ShotIDs    []string `json:"shotIds"`
	DurationMs int64    `json:"durationMs"`
	// VideoPrompt is the effective prompt: a manual override wins over the
	// model-written Generated version.
	VideoPrompt string `json:"videoPrompt"`
	Generated   string `json:"generated"`
	Custom      bool   `json:"custom"`
	// PromptStatus: none, queued, running, ready, stale, failed.
	PromptStatus string `json:"promptStatus"`
	PromptError  string `json:"promptError,omitempty"`
	// VideoStatus: empty means not generated yet, then running, ready,
	// stale (prompt or previous segment changed) or failed.
	VideoStatus         string `json:"videoStatus"`
	VideoResourceID     string `json:"videoResourceId,omitempty"`
	TailFrameResourceID string `json:"tailFrameResourceId,omitempty"`
	// VideoSeconds is the clip length used in the final cut.
	VideoSeconds int    `json:"videoSeconds,omitempty"`
	VideoError   string `json:"videoError,omitempty"`
	// VideoReprocessable: the clip exists but result write-back (for example
	// tail frame extraction) failed; it can be reprocessed without generating
	// again.
	VideoReprocessable bool        `json:"videoReprocessable,omitempty"`
	VideoModel         ModelChoice `json:"videoModel"`
	// ReferenceMode: auto picks references from the shots, custom is a
	// user-specified list.
	ReferenceMode      string `json:"referenceMode"`
	AudioReferenceMode string `json:"audioReferenceMode"`
	// Request is what submitting this segment would send.
	Request   SegmentRequest `json:"request"`
	PromptJob *JobView       `json:"promptJob,omitempty"`
	VideoJob  *JobView       `json:"videoJob,omitempty"`
	// VideoWait is the actual scheduler blocker for a queued clip.
	VideoWait string `json:"videoWait,omitempty"`
}

// SegmentRequest is the preview of one segment video request. Submission
// computes it with the same function.
type SegmentRequest struct {
	// Operation: image_to_video (previous tail frame as first frame),
	// reference_to_video or text_to_video.
	Operation       string `json:"operation"`
	Seconds         int    `json:"seconds"`
	MaxVideoSeconds int    `json:"maxVideoSeconds"`
	// AspectRatio is the production ratio; Size / Resolution are the concrete
	// screen parameters actually sent.
	AspectRatio string `json:"aspectRatio"`
	Size        string `json:"size,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	// PromptMaxChars is the video model's prompt character limit including the
	// reference header; 0 means undeclared.
	PromptMaxChars int `json:"promptMaxChars,omitempty"`
	// GenerateAudio reports whether the video model renders dialogue and sound.
	GenerateAudio bool `json:"generateAudio"`
	// FirstFrame is the previous clip's last frame; empty for the first segment.
	// FirstFramePending means the previous segment is still generating.
	FirstFrameResourceID string             `json:"firstFrameResourceId,omitempty"`
	FirstFramePending    bool               `json:"firstFramePending"`
	References           []SegmentReference `json:"references"`
	// ReferenceCapacity is how many reference images this request may send
	// (first frame deducted and per-segment cap applied); ModelMaxImages is the
	// video model's declared limit.
	ReferenceCapacity int `json:"referenceCapacity"`
	ModelMaxImages    int `json:"modelMaxImages"`
	// ReferenceLimited reports that references were dropped by the
	// per-segment setting rather than the model limit.
	ReferenceLimited bool `json:"referenceLimited,omitempty"`
	// Header introduces the reference images at the top of the prompt.
	Header string `json:"header"`
	// Warning explains request limits (unsupported references, model cap).
	Warning string `json:"warning,omitempty"`
	// UnknownReferences are "参考图N" tokens outside this segment's reference
	// count; their presence blocks submission.
	UnknownReferences []string `json:"unknownReferences,omitempty"`
	// AudioReferences are the speaking cast whose voice samples are sent as
	// "参考音频N"; ModelMaxAudios is the video model's declared limit.
	AudioReferences []SegmentAudioReference `json:"audioReferences"`
	ModelMaxAudios  int                     `json:"modelMaxAudios,omitempty"`
}

// SegmentAudioReference is one speaking cast's voice sample. Note explains why
// it is not sent; the segment then uses the voice description.
type SegmentAudioReference struct {
	CastID     string `json:"castId"`
	Name       string `json:"name"`
	Label      string `json:"label,omitempty"`
	ResourceID string `json:"resourceId"`
	Sent       bool   `json:"sent"`
	Note       string `json:"note,omitempty"`
}

// SegmentReference is one cast/prop/scene reference image. Label matches the
// reference numbering used in the prompt.
type SegmentReference struct {
	ResourceID string `json:"resourceId,omitempty"`
	CastID     string `json:"castId"`
	Label      string `json:"label"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	// Sent reports whether the image goes with the request; false while it is
	// still generating or beyond the model limit.
	Sent bool `json:"sent"`
}

// UpdateSegmentRequest edits one segment's prompt and reference selection.
type UpdateSegmentRequest struct {
	// VideoPromptOverride empty restores the model-written version.
	VideoPromptOverride *string `json:"videoPromptOverride"`
	// ReferenceCastIDs sets this segment's references (order is the numbering;
	// an empty array sends none); AutoReferences restores shot-derived picking.
	ReferenceCastIDs    *[]string                    `json:"referenceCastIds"`
	AutoReferences      bool                         `json:"autoReferences"`
	ReferenceImages     *[]model.DramaReferenceImage `json:"referenceImages"`
	AudioCastIDs        *[]string                    `json:"audioCastIds"`
	AutoAudioReferences bool                         `json:"autoAudioReferences"`
}

// HasChanges reports whether the request carries any editable field.
func (req UpdateSegmentRequest) HasChanges() bool {
	return req.VideoPromptOverride != nil || req.ReferenceCastIDs != nil || req.AutoReferences || req.ReferenceImages != nil || req.AudioCastIDs != nil || req.AutoAudioReferences
}

// SegmentDraft is one segment's shot grouping and writing material. The
// preview and the prompt-writing job share it.
type SegmentDraft struct {
	View  SegmentView
	Input production.SegmentPromptInput
	Shots []model.DramaShot
}

// BuildSegmentDrafts groups shots by SegmentIndex. Reference numbering is
// characters, then props, then scenes, each in first-appearance order; a
// segment with a stored custom reference list uses that order and set instead.
func BuildSegmentDrafts(settings Settings, meta BibleMeta, shots []model.DramaShot, castByID map[string]model.DramaCast, rows []model.DramaSegment) []SegmentDraft {
	overrides := map[int][]string{}
	images := map[int][]model.DramaReferenceImage{}
	for _, row := range rows {
		if strings.TrimSpace(row.ReferenceCastIDsJSON) != "" {
			overrides[row.SegmentIndex] = DecodeStringList(row.ReferenceCastIDsJSON)
		}
		var extra []model.DramaReferenceImage
		_ = json.Unmarshal([]byte(row.ReferenceImagesJSON), &extra)
		images[row.SegmentIndex] = extra
	}
	groups := [][]model.DramaShot{}
	for _, shot := range shots {
		if len(groups) > 0 && groups[len(groups)-1][0].SegmentIndex == shot.SegmentIndex {
			groups[len(groups)-1] = append(groups[len(groups)-1], shot)
			continue
		}
		groups = append(groups, []model.DramaShot{shot})
	}
	drafts := make([]SegmentDraft, 0, len(groups))
	for position, group := range groups {
		view := SegmentView{Index: group[0].SegmentIndex, Title: firstNonEmpty(group[0].SegmentTitle, group[0].Scene, "剧情段"), ShotIDs: []string{}, Request: SegmentRequest{References: []SegmentReference{}}}
		characterIDs, propIDs, sceneIDs := []string{}, []string{}, []string{}
		lookForCharacter := segmentCharacterLooks(group, castByID)
		input := production.SegmentPromptInput{Index: position, Count: len(groups), Title: view.Title, AspectRatio: settings.AspectRatio, Style: settings.StylePrompt, VisualRules: meta.VisualRules, Language: settings.Language, PauseMs: settings.Storyboard.DialoguePauseMs(), CharsPerSecond: settings.Storyboard.CharsPerSecond(), Independent: settings.ParallelVideo(), Performance: settings.Storyboard.Performance, CameraMotion: settings.Storyboard.CameraMotion}
		for _, shot := range group {
			view.ShotIDs = append(view.ShotIDs, shot.ID)
			view.DurationMs += shot.DurationMs
			for _, id := range DecodeStringList(shot.CastIDsJSON) {
				// A character with a chosen look uses the look row for both the
				// reference image and the appearance.
				if lookID, ok := lookForCharacter[id]; ok {
					id = lookID
				}
				if _, ok := castByID[id]; ok && !containsString(characterIDs, id) {
					characterIDs = append(characterIDs, id)
				}
			}
			for _, id := range DecodeStringList(shot.PropIDsJSON) {
				if _, ok := castByID[id]; ok && !containsString(propIDs, id) {
					propIDs = append(propIDs, id)
				}
			}
			if _, ok := castByID[shot.SceneCastID]; ok && !containsString(sceneIDs, shot.SceneCastID) {
				sceneIDs = append(sceneIDs, shot.SceneCastID)
			}
			input.Shots = append(input.Shots, production.SegmentShot{Scene: shot.Scene, ShotSize: shot.ShotSize, Camera: shot.Camera, ImagePrompt: shot.ImagePrompt, Action: shot.Action, VideoPrompt: shot.VideoPrompt, Speaker: shot.Speaker, Dialogue: shot.Dialogue, DurationMs: shot.DurationMs, Transition: settings.Storyboard.EffectiveTransition(shot.Transition, shot.Position == 0)})
		}
		referenceIDs := segmentReferenceSelection(&view, characterIDs, propIDs, sceneIDs, overrides, castByID)
		appendSegmentCastReferences(&view, &input, referenceIDs, castByID)
		for _, extra := range images[view.Index] {
			label := fmt.Sprintf("参考图%d", len(view.Request.References)+1)
			view.Request.References = append(view.Request.References, SegmentReference{ResourceID: extra.ResourceID, Label: label, Kind: "image", Name: extra.Name})
			input.References = append(input.References, production.SegmentReference{Label: label, Kind: "image", Name: extra.Name, Detail: "用户指定的参考图片"})
		}
		drafts = append(drafts, SegmentDraft{View: view, Input: input, Shots: group})
	}
	return drafts
}

// BuildSegmentViews merges segment grouping with stored prompts: a manual
// override wins over the model-written version.
func BuildSegmentViews(settings Settings, meta BibleMeta, shots []model.DramaShot, castByID map[string]model.DramaCast, rows []model.DramaSegment) []SegmentView {
	rowByIndex := map[int]model.DramaSegment{}
	for _, row := range rows {
		rowByIndex[row.SegmentIndex] = row
	}
	drafts := BuildSegmentDrafts(settings, meta, shots, castByID, rows)
	views := make([]SegmentView, 0, len(drafts))
	for _, draft := range drafts {
		view := draft.View
		view.AudioReferenceMode = "auto"
		view.PromptStatus = "none"
		if row, ok := rowByIndex[view.Index]; ok {
			if strings.TrimSpace(row.AudioCastIDsJSON) != "" {
				view.AudioReferenceMode = "custom"
			}
			view.ID, view.Revision, view.UpdatedAt = row.ID, row.Revision, row.UpdatedAt.Format(time.RFC3339)
			view.Generated, view.PromptError = strings.TrimSpace(row.VideoPrompt), row.PromptError
			view.VideoStatus, view.VideoResourceID, view.TailFrameResourceID, view.VideoError = row.VideoStatus, row.VideoResourceID, row.TailFrameResourceID, row.VideoError
			view.VideoSeconds = row.VideoSeconds
			view.VideoModel = SegmentVideoChoice(row, settings.Models.Video)
			view.PromptStatus = firstNonEmpty(row.PromptStatus, "queued")
			if override := strings.TrimSpace(row.VideoPromptOverride); override != "" {
				view.VideoPrompt, view.Custom = override, true
			} else {
				view.VideoPrompt = view.Generated
			}
		}
		views = append(views, view)
	}
	return views
}

// SegmentVideoChoice is the segment's own video model when one was saved,
// otherwise the production default.
func SegmentVideoChoice(segment model.DramaSegment, fallback ModelChoice) ModelChoice {
	var choice ModelChoice
	if json.Unmarshal([]byte(segment.VideoModelJSON), &choice) == nil && !choice.Empty() {
		return choice
	}
	return fallback
}

// ShotCastIDs is every setting a shot references: characters, props and scene.
func ShotCastIDs(shot model.DramaShot) []string {
	ids := append(DecodeStringList(shot.CastIDsJSON), DecodeStringList(shot.PropIDsJSON)...)
	if shot.SceneCastID != "" {
		ids = append(ids, shot.SceneCastID)
	}
	return ids
}

// DecodeStringList decodes a JSON string list; a malformed blob yields nil.
func DecodeStringList(raw string) []string {
	var values []string
	_ = json.Unmarshal([]byte(raw), &values)
	return values
}

// EncodeStringList encodes a JSON string list; nil encodes as [].
func EncodeStringList(values []string) string {
	if values == nil {
		values = []string{}
	}
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func segmentCharacterLooks(group []model.DramaShot, castByID map[string]model.DramaCast) map[string]string {
	// lookForCharacter maps a character to the look row used by this segment;
	// the first look appearing in the segment wins.
	lookForCharacter := map[string]string{}
	for _, shot := range group {
		for _, lookID := range DecodeStringList(shot.LookCastIDsJSON) {
			look, ok := castByID[lookID]
			if ok && look.ParentID != "" {
				if _, set := lookForCharacter[look.ParentID]; !set {
					lookForCharacter[look.ParentID] = lookID
				}
			}
		}
	}
	return lookForCharacter
}

func segmentReferenceSelection(view *SegmentView, characterIDs, propIDs, sceneIDs []string, overrides map[int][]string, castByID map[string]model.DramaCast) []string {
	referenceIDs := make([]string, 0, len(characterIDs)+len(propIDs)+len(sceneIDs))
	referenceIDs = append(referenceIDs, characterIDs...)
	referenceIDs = append(referenceIDs, propIDs...)
	referenceIDs = append(referenceIDs, sceneIDs...)
	view.ReferenceMode = "auto"
	if custom, ok := overrides[view.Index]; ok {
		view.ReferenceMode = "custom"
		referenceIDs = []string{}
		for _, id := range custom {
			if _, exists := castByID[id]; exists && !containsString(referenceIDs, id) {
				referenceIDs = append(referenceIDs, id)
			}
		}
	}
	return referenceIDs
}

func appendSegmentCastReferences(view *SegmentView, input *production.SegmentPromptInput, referenceIDs []string, castByID map[string]model.DramaCast) {
	for _, id := range referenceIDs {
		cast := castByID[id]
		label := fmt.Sprintf("参考图%d", len(view.Request.References)+1)
		// Look rows are named "character·look" and inherit the character's voice.
		name, voice := cast.Name, cast.VoiceInstructions
		if cast.ParentID != "" {
			if base, ok := castByID[cast.ParentID]; ok {
				voice = base.VoiceInstructions
			}
			if cast.LookName != "" {
				name = cast.Name + "·" + cast.LookName
			}
		}
		view.Request.References = append(view.Request.References, SegmentReference{CastID: cast.ID, Label: label, Kind: cast.Kind, Name: name})
		input.References = append(input.References, production.SegmentReference{Label: label, Kind: cast.Kind, Name: name, Detail: firstNonEmpty(cast.Appearance, cast.Description), Voice: voice})
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
