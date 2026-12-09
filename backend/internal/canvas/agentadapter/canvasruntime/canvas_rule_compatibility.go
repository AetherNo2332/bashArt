package canvasruntime

import (
	"encoding/json"
	"sort"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/repository"
)

// These narrow entries retain callers of the legacy rule surfaces while all
// validation and mutation remain in the authoritative canvas implementation.
func CanvasApprovalPreview(items []agentadapter.MutationPreviewItem) agentadapter.MutationPreview {
	return cloudAgentCanvasApprovalPreview(items)
}

func TextSource(document, arguments json.RawMessage) (string, string, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return "", "", err
	}
	var args cloudAgentTextReadArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", "", err
	}
	return cloudAgentTextSource(doc, args)
}

func ValidateBatchRowPatch(document, input json.RawMessage, maxInputs int, tables ...json.RawMessage) (json.RawMessage, []string, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return nil, nil, err
	}
	patch, err := canvasRuleObject(input)
	if err != nil {
		return nil, nil, err
	}
	decoded := make([]map[string]any, len(tables))
	for i, raw := range tables {
		if err := json.Unmarshal(raw, &decoded[i]); err != nil {
			return nil, nil, err
		}
	}
	result, labels, err := validateCloudAgentBatchRowPatch(doc, patch, maxInputs, decoded...)
	if err != nil {
		return nil, nil, err
	}
	return canvasRuleJSON(result), labels, nil
}

func AttachConnection(nodesRaw, operation json.RawMessage) (json.RawMessage, []string, error) {
	var nodes []map[string]any
	if err := json.Unmarshal(nodesRaw, &nodes); err != nil {
		return nil, nil, err
	}
	var op CanvasOp
	if err := json.Unmarshal(operation, &op); err != nil {
		return nil, nil, err
	}
	notes := attachCloudAgentConnection(nodes, op)
	return canvasRuleJSON(nodes), notes, nil
}

func ValidateDrawingValue(raw json.RawMessage, depth int) error {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	return validateCloudAgentDrawingValue(value, depth)
}

func EditDrawingDocument(document, arguments json.RawMessage) (json.RawMessage, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return nil, err
	}
	var args cloudAgentDrawingArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return nil, err
	}
	if err := editCloudAgentDrawingDocument(doc, args); err != nil {
		return nil, err
	}
	return canvasRuleJSON(doc), nil
}

func ReadDrawing(repo *repository.Repository, userID, canvasID string, call Call) (json.RawMessage, error) {
	result, err := cloudAgentReadDrawing(repo, userID, canvasID, call)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func ValidateTldrawRecords(raw json.RawMessage) error {
	var records map[string]map[string]any
	if err := json.Unmarshal(raw, &records); err != nil {
		return err
	}
	return validateCloudAgentTldrawRecords(records)
}

func PatchCommonFieldNames() []string {
	names := make([]string, 0, len(cloudAgentPatchCommonFields))
	for name, common := range cloudAgentPatchCommonFields {
		if common {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

var PrevisError = cloudAgentPrevisError
