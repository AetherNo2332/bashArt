package adapters

import (
	"encoding/json"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
)

// OriginReader is the minimal canvas read port the origin validator needs. It
// deliberately avoids the full repository surface so the project runtime only
// depends on the two reads it actually performs.
type OriginReader interface {
	CanvasProjectForUser(userID, canvasID string) (*model.CanvasProject, error)
	CanvasDocumentJSON(project *model.CanvasProject) (json.RawMessage, error)
}

// ClientAssetPayload keeps the canvas asset wire shape owned by the canvas
// package instead of copying it into the project ports.
func (h Host) ClientAssetPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetPayload(asset)
}

// ValidateCharacterRepresentationOrigin checks the origin node against the
// canvas document, so no canvas document enters the project ports.
func (h Host) ValidateCharacterRepresentationOrigin(userID, canvasID, nodeID, resourceID string) error {
	if h.options.Origin == nil {
		return projectapp.ErrUnavailable
	}
	canvasProject, err := h.options.Origin.CanvasProjectForUser(userID, canvasID)
	if err != nil || nodeID == "" {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	raw, err := h.options.Origin.CanvasDocumentJSON(canvasProject)
	if err != nil {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	var document struct {
		Nodes []struct {
			ID       string `json:"id"`
			Metadata struct {
				StorageKey string `json:"storageKey"`
			} `json:"metadata"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	for _, node := range document.Nodes {
		if node.ID == nodeID {
			if node.Metadata.StorageKey == "resource:"+resourceID {
				return nil
			}
			break
		}
	}
	return kernel.BadAuthRequest("角色形象来源节点与资源不一致")
}
