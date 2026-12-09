package canvasruntime

import (
	"encoding/json"
	"errors"
	"reflect"
	"yingce/backend/internal/canvas/mediaversions"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/repository"
)

// ReadProjection joins character/media facts to the exact delivered document.
// The host is read-only; it never creates a character or replaces a checkpoint.
type ReadProjection struct {
	Characters MediaCharacterHost
	Observed   func(json.RawMessage) bool
}

func (h ReadProjection) CharacterView(repo *repository.Repository, userID, canvasID string, document, rawNode json.RawMessage, precise bool, view string) (json.RawMessage, error) {
	if repo == nil || readProjectionMissing(h.Characters) {
		return nil, errors.New("canvas: read projection is unavailable")
	}
	canvas, err := repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	if canvas == nil {
		return nil, errors.New("canvas: read snapshot is unavailable")
	}
	character, err := ResolveMediaCharacter(repo, userID, rawNode, h.Characters)
	if err != nil {
		return mediaRaw(map[string]any{"available": false, "issue": CloudAgentSafeToolError(err)}), nil
	}
	if character == nil {
		return nil, errors.New("canvas: character is unavailable")
	}
	_ = canvas // Preserve the owned canvas read before resolving the card.
	result := mediaObject(character.Read(precise && view != "catalog"))
	if precise && view != "catalog" {
		var fields struct {
			Roles           []string         `json:"representationRoles"`
			Representations []map[string]any `json:"representations"`
		}
		if err := json.Unmarshal(character.Read(true), &fields); err != nil {
			return nil, err
		}
		result["representationRoles"], result["representations"] = fields.Roles, fields.Representations
	}
	if view == "references" {
		delete(result, "definition")
	}
	cloudAgentCharacterSourceCandidates(result, mediaObject(document))
	if precise {
		_, imageErr := projectagent.ImageReference(repo, userID, stringValue(mediaObject(rawNode)["id"]), character)
		result["imageReference"] = readReferenceStatus("ready", imageErr)
		_, audioErr := projectagent.AudioReference(repo, userID, stringValue(mediaObject(rawNode)["id"]), character)
		result["audioReference"] = readReferenceStatus("ready", audioErr)
	}
	return mediaRaw(result), nil
}
func readReferenceStatus(key string, err error) map[string]any {
	value := map[string]any{key: err == nil}
	if err != nil {
		value["issue"] = CloudAgentSafeToolError(err)
	}
	return value
}
func (h ReadProjection) GenerationIssue(repo *repository.Repository, userID, canvasID string, node json.RawMessage, nodeType, mode string) (string, string) {
	if mediaversions.Supported(mode) {
		return MediaVersionTargetIssue(repo, userID, canvasID, node, MediaDependencyInput{Mode: mode, NodeID: stringValue(mediaObject(node)["id"])})
	}
	return MediaTargetIssue(node, nodeType)
}
func (h ReadProjection) OutputReference(repo *repository.Repository, userID string, node json.RawMessage) (json.RawMessage, error) {
	if repo == nil {
		return nil, errors.New("canvas: read projection is unavailable")
	}
	raw, _, err := MediaPlainReference(repo, userID, node)
	return raw, err
}
func (h ReadProjection) ReferenceView(repo *repository.Repository, userID, canvasID string, doc, node json.RawMessage) json.RawMessage {
	return mediaRaw(cloudAgentNodeReferenceView(repo, userID, canvasID, mediaObject(doc), mediaObject(node), h))
}
func (h ReadProjection) UsageView(node json.RawMessage) json.RawMessage {
	return MediaNodeUsageView(node)
}
func (h ReadProjection) ReferenceObservation(node json.RawMessage) bool {
	return h.Observed != nil && h.Observed(node)
}
func (h ReadProjection) ReferenceAvailability(repo *repository.Repository, userID, canvasID, kind string, raw json.RawMessage) (json.RawMessage, error) {
	if repo == nil || readProjectionMissing(h.Characters) {
		return nil, errors.New("canvas: read projection is unavailable")
	}
	node := mediaObject(raw)
	id := stringValue(node["id"])
	if !cloudAgentCharacterNode(node) {
		_, _, err := MediaPlainReference(repo, userID, raw)
		return mediaRaw(readReferenceStatus("referenceReady", err)), nil
	}
	character, err := ResolveMediaCharacter(repo, userID, raw, h.Characters)
	if err != nil {
		return nil, err
	}
	if character == nil {
		return nil, errors.New("canvas: character is unavailable")
	}
	if kind == "audio" {
		_, err = projectagent.AudioReference(repo, userID, id, character)
	} else {
		_, err = projectagent.ImageReference(repo, userID, id, character)
	}
	value := readReferenceStatus("referenceReady", err)
	value["assetId"], value["versionId"], value["versionPolicy"] = character.AssetID, character.Card.VersionID, character.VersionPolicy
	value["version"], value["visualStatus"], value["voiceStatus"] = character.Card.Version, character.Card.VisualStatus, character.Card.VoiceStatus
	return mediaRaw(value), nil
}

func readProjectionMissing(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
