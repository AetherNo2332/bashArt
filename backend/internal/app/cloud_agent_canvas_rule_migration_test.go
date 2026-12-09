package app

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	"yingce/backend/internal/repository"
)

// Migration adapters preserve the old in-process test shapes. They never
// duplicate the rule implementation or publish compatibility names in app.
func applyCloudAgentCanvasPlan(doc map[string]any, ops []agentCanvasOp, models ...*cloudAgentNodeModels) ([]cloudAgentApprovalPreviewItem, error) {
	document, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	operations, err := json.Marshal(ops)
	if err != nil {
		return nil, err
	}
	raw, items, err := canvasruntime.ApplyCanvasPlan(document, operations, models...)
	if err != nil {
		return nil, err
	}
	var next map[string]any
	if err := json.Unmarshal(raw, &next); err != nil {
		return nil, err
	}
	// The original planner stores typed node/edge slices after a successful plan.
	next["nodes"], next["connections"] = creationMaps(next["nodes"]), creationMaps(next["connections"])
	clear(doc)
	for key, value := range next {
		doc[key] = value
	}
	return items, nil
}

var cloudAgentCanvasApprovalPreview = canvasruntime.CanvasApprovalPreview
var errCloudAgentSnapshotConflict = canvasruntime.ErrCloudAgentSnapshotConflict
var cloudAgentBatchTableState = canvasruntime.CloudAgentBatchTableState
var cloudAgentPatchSchema = canvasruntime.CloudAgentPatchSchema

const cloudAgentArrangeMaxNodes = 50

var cloudAgentPatchCommonFields = func() map[string]bool {
	fields := map[string]bool{}
	for _, name := range canvasruntime.PatchCommonFieldNames() {
		fields[name] = true
	}
	return fields
}()

type cloudAgentTextReadArgs struct {
	NodeID string `json:"nodeId"`
	RowID  string `json:"rowId"`
	Field  string `json:"field"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

func cloudAgentTextSource(doc map[string]any, args cloudAgentTextReadArgs) (string, string, error) {
	document, err := json.Marshal(doc)
	if err != nil {
		return "", "", err
	}
	arguments, err := json.Marshal(args)
	if err != nil {
		return "", "", err
	}
	return canvasruntime.TextSource(document, arguments)
}

func validateCloudAgentBatchRowPatch(doc, input map[string]any, maxInputs int, tables ...map[string]any) (map[string]any, []string, error) {
	document, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, err
	}
	patch, err := json.Marshal(input)
	if err != nil {
		return nil, nil, err
	}
	encodedTables := make([]json.RawMessage, len(tables))
	for i, table := range tables {
		encodedTables[i], err = json.Marshal(table)
		if err != nil {
			return nil, nil, err
		}
	}
	raw, labels, err := canvasruntime.ValidateBatchRowPatch(document, patch, maxInputs, encodedTables...)
	if err != nil {
		return nil, nil, err
	}
	var result map[string]any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, nil, err
	}
	return result, labels, nil
}

func attachCloudAgentConnection(nodes []map[string]any, op agentCanvasOp) []string {
	raw, notes, err := canvasruntime.AttachConnection(canvasReadPortJSON(nodes), canvasReadPortJSON(op))
	if err != nil {
		panic(err)
	}
	var next []map[string]any
	if err := json.Unmarshal(raw, &next); err != nil {
		panic(err)
	}
	for i, node := range next {
		clear(nodes[i])
		for key, value := range node {
			nodes[i][key] = value
		}
	}
	return notes
}

type cloudAgentDrawingOp struct {
	Type   string         `json:"type"`
	ID     string         `json:"id"`
	Record map[string]any `json:"record,omitempty"`
}

type cloudAgentDrawingArgs struct {
	SnapshotHash string                `json:"snapshotHash"`
	NodeID       string                `json:"nodeId"`
	Engine       string                `json:"engine"`
	Operations   []cloudAgentDrawingOp `json:"operations"`
}

func editCloudAgentDrawingDocument(doc map[string]any, args cloudAgentDrawingArgs) error {
	document, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	arguments, err := json.Marshal(args)
	if err != nil {
		return err
	}
	raw, err := canvasruntime.EditDrawingDocument(document, arguments)
	if err != nil {
		return err
	}
	var next map[string]any
	if err := json.Unmarshal(raw, &next); err != nil {
		return err
	}
	// Restore only counters authored as ints by the drawing commit. Other
	// document numbers retain the codec's original float64 representation.
	for _, node := range creationMaps(next["nodes"]) {
		if stringValue(node["id"]) != args.NodeID {
			continue
		}
		meta := cloudAgentNodeMetadata(node)
		for _, key := range []string{"drawingRevision", "drawingShapeCount", "drawingPageCount"} {
			if number, ok := meta[key].(float64); ok {
				meta[key] = int(number)
			}
		}
		wrapper, _ := meta["drawingDocument"].(map[string]any)
		for _, key := range []string{"revision", "shapeCount", "pageCount"} {
			if number, ok := wrapper[key].(float64); ok {
				wrapper[key] = int(number)
			}
		}
	}
	clear(doc)
	for key, value := range next {
		doc[key] = value
	}
	return nil
}

func validateCloudAgentDrawingValue(value any, depth int) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return canvasruntime.ValidateDrawingValue(raw, depth)
}

func validateCloudAgentTldrawRecords(records map[string]map[string]any) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	return canvasruntime.ValidateTldrawRecords(raw)
}

func cloudAgentReadDrawing(repo *repository.Repository, userID, canvasID string, call cloudAgentCall) (any, error) {
	return canvasRuleResult(canvasruntime.ReadDrawing(repo, userID, canvasID, call))
}

var cloudAgentPrevisAdapter = func() *previsagent.Adapter {
	adapter, err := previsagent.New(previsagent.Host{
		CanvasHash: cloudAgentCanvasHash,
		AdaptError: canvasruntime.PrevisError,
		ResolveCharacterVersion: func(repo *repository.Repository, userID string, node map[string]any) (string, error) {
			return (canvasDirectorHost{}).CharacterVersion(repo, userID, canvasReadPortJSON(node))
		},
	})
	if err != nil {
		panic(err)
	}
	return adapter
}()
