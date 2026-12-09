package canvasruntime

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/layout"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/repository"
)

var ApprovalCallHash = cloudAgentApprovalCallHash
var LayoutLane = cloudAgentLayoutLane
var AddedNodeSize = cloudAgentAddedNodeSize
var GenerationModeNames = cloudAgentGenerationModeNames
var GenerationModeSupported = cloudAgentGenerationModeSupported
var CapabilitySetHash = canvasCapabilityRegistry.Hash
var SnapshotConflict = cloudAgentSnapshotConflict
var SnapshotConflictError = cloudAgentSnapshotConflictError

func NodeIndex(raw json.RawMessage, id string) (int, error) {
	var nodes []map[string]any
	if err := json.Unmarshal(raw, &nodes); err != nil {
		return -1, err
	}
	return cloudAgentNodeIndex(nodes, id), nil
}

func ValidateOwnedReferences(repo *repository.Repository, userID string, raw json.RawMessage) error {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return err
	}
	return validateCloudAgentOwnedReferences(repo, userID, doc)
}

func ValidateConnection(nodesRaw json.RawMessage, fromID, toID string, connectionsRaw json.RawMessage) error {
	var nodes, edges []map[string]any
	if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
		return err
	}
	if len(connectionsRaw) > 0 {
		if err := json.Unmarshal(connectionsRaw, &edges); err != nil {
			return err
		}
	}
	return validateCloudAgentConnection(nodes, fromID, toID, edges)
}

func LayoutNodes(raw json.RawMessage) ([]layout.Node, error) {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	return cloudAgentLayoutNodes(doc), nil
}

func ArrangeAddNodePosition(raw json.RawMessage, pending []layout.Node, operation json.RawMessage, hint *layout.Position) (layout.Position, bool, error) {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return layout.Position{}, false, err
	}
	var op CanvasOp
	if err := json.Unmarshal(operation, &op); err != nil {
		return layout.Position{}, false, err
	}
	position, ok := cloudAgentArrangeAddNodePosition(doc, pending, op, hint)
	return position, ok, nil
}

func ConnectionComposer(scriptRaw, rowRaw, nodesRaw json.RawMessage, prompt string) (string, error) {
	script, err := canvasRuleObject(scriptRaw)
	if err != nil {
		return "", err
	}
	row, err := canvasRuleObject(rowRaw)
	if err != nil {
		return "", err
	}
	var nodes []map[string]any
	if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
		return "", err
	}
	return cloudAgentConnectionComposer(script, row, nodes, prompt), nil
}

func BatchTableNode(raw json.RawMessage, nodeID string) (json.RawMessage, error) {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	node, table, rows, columns, err := batchTableNodeFromDocument(doc, nodeID)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(struct {
		Node, Table   map[string]any
		Rows, Columns []map[string]any
	}{node, table, rows, columns}), nil
}

func BatchTableReadResult(raw json.RawMessage, nodeID string) (json.RawMessage, error) {
	view, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	result, err := cloudAgentBatchTableReadResult(view, nodeID)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func ApplyCanvasPlan(document, operations json.RawMessage, models ...*NodeModels) (json.RawMessage, []agentadapter.MutationPreviewItem, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return nil, nil, err
	}
	var ops []CanvasOp
	if err := json.Unmarshal(operations, &ops); err != nil {
		return nil, nil, err
	}
	items, err := applyCloudAgentCanvasPlan(doc, ops, models...)
	if err != nil {
		return nil, nil, err
	}
	return canvasRuleJSON(doc), items, nil
}

func SearchNodes(repo *repository.Repository, userID, canvasID string, raw json.RawMessage, call Call, host ReferenceAvailabilityHost) (json.RawMessage, error) {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	result, err := cloudAgentSearchNodes(repo, userID, canvasID, doc, call, host)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

type ReferenceReader struct{ reader *cloudAgentReferenceReader }

func NewReferenceReader(repo *repository.Repository, userID, canvasID string, raw json.RawMessage, host ReferenceAvailabilityHost) (*ReferenceReader, error) {
	doc, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	return &ReferenceReader{reader: newCloudAgentReferenceReader(repo, userID, canvasID, doc, host)}, nil
}

func (reader *ReferenceReader) Resolve(scope references.Scope) json.RawMessage {
	return canvasRuleJSON(reader.reader.resolve(scope))
}

func StoryboardState(raw json.RawMessage, offset int, mode CloudAgentProjectionMode, rows ...int) (json.RawMessage, error) {
	board, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(cloudAgentStoryboardState(board, offset, mode, rows...)), nil
}
