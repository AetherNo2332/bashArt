package drama

import (
	"encoding/json"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

func (r *Tick) enqueue(kind, episodeID, shotID, castID string, priority int, label string, payload any) bool {
	var raw json.RawMessage
	if payload != nil {
		raw, _ = json.Marshal(payload)
	}
	return r.tasks.Enqueue(JobTarget{Kind: kind, EpisodeID: episodeID, ShotID: shotID, CastID: castID, Priority: priority, Label: label, Payload: raw})
}
func (r *Tick) CreateTask(job *model.DramaJob, choice ModelChoice, capability, operation, prompt string, raw json.RawMessage) (*model.Task, error) {
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	return r.createTaskWith(job, choice, capability, operation, prompt, input)
}
func (r *Tick) Metadata(job *model.DramaJob) json.RawMessage {
	raw, _ := json.Marshal(r.metadata(job))
	return raw
}

func (r *Tick) ImageRequests() map[string]ImageRequest { return r.imageSizes }
func (r *Tick) TextInput(job *model.DramaJob, systemPrompt, step string) json.RawMessage {
	raw, _ := json.Marshal(r.textInput(job, systemPrompt, step))
	return raw
}

func (r *Tick) SegmentPromptBudget(profile VideoProfile, draft SegmentDraft, segment *model.DramaSegment, rows []model.DramaSegment, casts []model.DramaCast) (int, error) {
	byID := map[string]model.DramaCast{}
	for _, cast := range casts {
		byID[cast.ID] = cast
	}
	return r.segmentPromptBudget(profile, draft, segment, rows, byID)
}
func (r *Tick) PersistScriptShots(episode *model.DramaEpisode, shots []model.DramaShot, created []model.DramaCast, info production.ScriptEpisode) error {
	return r.persistDramaScriptShots(episode, shots, created, info)
}
