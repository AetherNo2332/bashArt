package adapters

import (
	"encoding/json"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// ClientAssetPayload keeps the canvas asset wire shape owned by the canvas
// package instead of copying it into the project ports.
func (h Host) ClientAssetPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetPayload(asset)
}

// ValidateCharacterRepresentationOrigin checks the origin node against the
// canvas document, so no canvas document enters the project ports.
func (h Host) ValidateCharacterRepresentationOrigin(userID, canvasID, nodeID, resourceID string) error {
	canvasProject, err := h.options.Repo.CanvasProjectForUser(userID, canvasID)
	if err != nil || nodeID == "" {
		return kernel.WrapAppError(400, "角色形象来源画布不可访问或缺少节点标识", err)
	}
	raw, err := h.options.Repo.CanvasDocumentJSON(canvasProject)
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
