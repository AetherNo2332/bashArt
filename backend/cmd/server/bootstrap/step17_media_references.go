package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	projectagent "yingce/backend/internal/project/agentadapter"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

type step17MediaCharacterHost struct{}

func (step17MediaCharacterHost) CardVersion(tx *repository.Repository, userID, id string) (projectagent.CharacterCardSummary, error) {
	if tx == nil {
		return projectagent.CharacterCardSummary{}, mediaflow.ErrUnavailable
	}
	version, err := tx.AssetVersion(id)
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	card, err := projectapp.ReadCharacterCardVersion(tx, userID, version, tx.IsMissing)
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return projectagent.CharacterCardSummary{}, err
	}
	var result projectagent.CharacterCardSummary
	err = json.Unmarshal(raw, &result)
	return result, err
}
func (step17MediaCharacterHost) Create(*repository.Repository, string, projectagent.CreateRequest) (projectagent.Created, error) {
	return projectagent.Created{}, mediaflow.ErrUnavailable
}
func (step17MediaCharacterHost) VoiceSampleSupported(mime string) bool {
	return projectapp.IsSupportedVoiceSampleMimeType(mime)
}

type step17MediaReferences struct{ repo *repository.Repository }
type step17MediaSelection struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
}
type step17MediaPrepared = canvasruntime.PreparedMedia[logicalmodel.PinnedRoute, step17MediaSelection, map[string]any]

func step17Prepared(prepared *mediaflow.Prepared) (*step17MediaPrepared, error) {
	if prepared == nil {
		return nil, mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(prepared)
	if err != nil {
		return nil, err
	}
	var result step17MediaPrepared
	err = json.Unmarshal(raw, &result)
	return &result, err
}
func step17MediaDependency(a mediaflow.Args) canvasruntime.MediaDependencyInput {
	result := canvasruntime.MediaDependencyInput{Mode: a.Mode, Prompt: a.Prompt, NodeID: a.NodeID, Intent: a.Intent, SourceNodeID: a.SourceNodeID, ReferenceNodeIDs: a.ReferenceNodeIDs, ReferenceTransientIDs: a.ReferenceTransientIDs, StoryboardNodeID: a.StoryboardNodeID, StoryboardRowID: a.StoryboardRowID, Size: a.Size, Quality: a.Quality, Duration: a.Duration, ResolvedBindings: a.ResolvedBindings, SnapshotHash: a.SnapshotHash, DraftRunID: a.DraftRunID, VideoGenerateAudio: a.VideoGenerateAudio, VideoStartFrameNodeID: a.VideoStartFrameNodeID, VideoEndFrameNodeID: a.VideoEndFrameNodeID, ImageResolution: a.ImageResolution, ImageParameters: a.ImageParameters, VideoWatermark: a.VideoWatermark, VideoArkPrivateAssetUpload: a.VideoArkPrivateAssetUpload}
	result.CharacterVersions = map[string]string{}
	for _, c := range a.Characters {
		result.CharacterVersions[c.NodeID] = c.VersionID
	}
	return result
}
func (h *step17MediaReferences) Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	if h == nil || h.repo == nil || !json.Valid(node) {
		return nil, "", mediaflow.ErrUnavailable
	}
	return canvasruntime.MediaReference(h.repo, userID, projectID, node, step17MediaCharacterHost{})
}
func (h *step17MediaReferences) PreparedReferences(userID string, prepared *mediaflow.Prepared) (json.RawMessage, error) {
	p, err := step17Prepared(prepared)
	if err != nil {
		return nil, err
	}
	return canvasruntime.PreparedMediaReferences(h.repo, userID, p)
}
func (h *step17MediaReferences) Dependency(userID, canvasID string, document json.RawMessage, a mediaflow.Args) (string, error) {
	if !json.Valid(document) {
		return "", mediaflow.ErrUnavailable
	}
	return canvasruntime.ScopedMediaDependency(h.repo, userID, canvasID, document, step17MediaDependency(a))
}
func (h *step17MediaReferences) Characters(userID, projectID string, document json.RawMessage, a mediaflow.Args) ([]mediaflow.Character, error) {
	if h == nil || h.repo == nil || !json.Valid(document) {
		return nil, mediaflow.ErrUnavailable
	}
	values, err := canvasruntime.MediaCharacters(h.repo, userID, projectID, document, step17MediaDependency(a), step17MediaCharacterHost{})
	if err != nil {
		return nil, err
	}
	out := make([]mediaflow.Character, 0, len(values))
	for nodeID, c := range values {
		if c == nil {
			continue
		}
		v := mediaflow.Character{NodeID: nodeID, Name: c.Name, VersionID: c.Card.VersionID, Version: c.Card.Version, Prompt: c.Prompt()}
		if c.Card.Voice != nil {
			v.VoiceKey = c.Card.Voice.Profile.VoiceKey
			v.VoiceInstructions = c.Card.Voice.Instructions
		}
		out = append(out, v)
	}
	return out, nil
}
func (h *step17MediaReferences) ValidatePrepared(userID string, prepared *mediaflow.Prepared, task *model.Task, order *model.BillingOrder, document json.RawMessage, a mediaflow.Args) error {
	if h == nil || h.repo == nil || task == nil || !json.Valid(document) {
		return mediaflow.ErrUnavailable
	}
	p, err := step17Prepared(prepared)
	if err != nil {
		return err
	}
	return canvasruntime.ValidatePreparedMediaAdmission(h.repo, userID, p, task, order, document, step17MediaDependency(a), step17MediaCharacterHost{})
}

var _ mediaflow.ReferencePort = (*step17MediaReferences)(nil)
