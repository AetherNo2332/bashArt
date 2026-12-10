package runops

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	projectagent "yingce/backend/internal/project/agentadapter"
)

type MediaLibraryWrite struct {
	Result    json.RawMessage
	Mutations []canvasruntime.Mutation
}
type MediaLibraryPreview struct {
	Document           json.RawMessage
	BeforeJSON         string
	BeforeSnapshotHash string
	Canvas             json.RawMessage
	Preview            agentadapter.MutationPreview
}

// MediaLibrary is bound to the caller's actual transaction by the composition
// root. Its ports expose no repository, Service, mutable map or storage driver.
type MediaLibrary interface {
	ResolveCharacter(userID string, node json.RawMessage) (*projectagent.Character, error)
	CharacterReference(userID, nodeID, kind string, character *projectagent.Character) (json.RawMessage, error)
	Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error)
	PrepareCharacter(userID, canvasID string, call canvasruntime.Call) (json.RawMessage, error)
	CreateCharacter(userID, canvasID string, call canvasruntime.Call) (MediaLibraryWrite, error)
	ListAssets(userID string, scope canvasruntime.MediaAssetScope, call canvasruntime.Call) (json.RawMessage, error)
	PrepareAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (MediaLibraryPreview, error)
	BindAsset(userID, canvasID string, call canvasruntime.Call, isolated bool) (MediaLibraryWrite, error)
}

func PreviewMediaLibrary(owner MediaLibrary, userID, canvasID string, call canvasruntime.Call, isolated bool) (agentadapter.MutationPreview, error) {
	if missing(owner) {
		return agentadapter.MutationPreview{}, ErrUnavailable
	}
	if call.Function.Name == "canvas_bind_asset" {
		plan, err := owner.PrepareAsset(userID, canvasID, call, isolated)
		return plan.Preview, err
	}
	raw, err := owner.PrepareCharacter(userID, canvasID, call)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	var plan struct{ Preview agentadapter.MutationPreview }
	err = json.Unmarshal(raw, &plan)
	return plan.Preview, err
}
