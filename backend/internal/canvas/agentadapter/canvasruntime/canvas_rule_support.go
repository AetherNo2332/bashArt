package canvasruntime

import (
	"encoding/json"
	"fmt"
	"slices"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var validateCloudAgentID = agentruntime.ValidateIdentifier
var cloudAgentContainsString = slices.Contains[[]string, string]

var firstNonEmpty = kernel.FirstNonEmpty

// Shared by canvas and media planners; keeps the exact authorized read snapshot.
func canvasDocumentMapWithJSON(repo *repository.Repository, userID, canvasID string) (*model.CanvasProject, map[string]any, string, error) {
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, nil, "", err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, "", err
	}
	return canvas, doc, string(raw), nil
}

var canvasRuleID = agentruntime.ExecutionID

func canvasRuleJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode canvas rule value: %w", err))
	}
	return raw
}

func canvasRuleObject(raw json.RawMessage) (map[string]any, error) {
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	if value == nil {
		return nil, BadAuthRequest("画布规则需要 JSON 对象")
	}
	return value, nil
}

func saveCanvasRuleDocument(writer DocumentWriter, repo *repository.Repository, canvas *model.CanvasProject, doc map[string]any) error {
	if writer == nil {
		return fmt.Errorf("canvas rule requires document writer")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return writer.SaveDocument(repo, canvas, raw)
}

func canvasRuleReferenceError(err error) error {
	if typed, ok := err.(*references.Error); ok {
		return cloudAgentFieldError(typed.Field, typed.Reason, typed.Message)
	}
	return err
}

func reconcileCanvasRuleReferences(doc map[string]any, beforeJSON string) error {
	if !references.Enabled(doc) {
		return nil
	}
	before, err := creationDocument(beforeJSON)
	if err != nil {
		return err
	}
	result, err := references.Reconcile(before, doc, canvasCapabilityRegistry, func() string { return "ref-" + kernel.NewID() })
	if err != nil {
		return canvasRuleReferenceError(err)
	}
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range result.Document {
		doc[key] = value
	}
	return nil
}

// The construction shape is private; external callers submit the canvas codec.
type canvasRuleCreateNode struct {
	Type, ID, NodeType, Title string
	X, Y, Width, Height       *float64
	Position, Metadata        map[string]any
}

func creationAddedNode(op canvasRuleCreateNode) map[string]any {
	descriptor, known := cloudAgentNodeCapabilityForType(op.NodeType)
	width, height, title := 340.0, 240.0, "Note"
	if known {
		width, height, title = descriptor.DefaultWidth, descriptor.DefaultHeight, descriptor.Label
	}
	metadata := map[string]any{"content": "", "status": "idle"}
	if known && op.Metadata == nil {
		metadata = descriptor.Metadata("")
	}
	if op.Width != nil {
		width = *op.Width
	}
	if op.Height != nil {
		height = *op.Height
	}
	if op.Title != "" {
		title = op.Title
	}
	position := op.Position
	if position == nil {
		position = map[string]any{"x": float64(0), "y": float64(0)}
		if op.X != nil {
			position["x"] = *op.X
		}
		if op.Y != nil {
			position["y"] = *op.Y
		}
	}
	merged := map[string]any{}
	for key, value := range metadata {
		merged[key] = value
	}
	for key, value := range op.Metadata {
		merged[key] = value
	}
	return map[string]any{"id": op.ID, "type": op.NodeType, "title": title, "position": position, "width": width, "height": height, "metadata": merged}
}
