package application

import (
	"encoding/json"
	"yingce/backend/internal/model"
)

func ValidateSubmissionScope(run *model.CreationRun, version int64, req TaskRequest) error {
	var input map[string]any
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return err
	}
	return validateCreationSubmissionScope(run, version, taskIntent{TaskRequest: req, Input: input})
}
func decodeCanvasOperations(ops []CreationCanvasOp) ([]creationCanvasOp, error) {
	raw, err := json.Marshal(ops)
	if err != nil {
		return nil, err
	}
	var value []creationCanvasOp
	err = json.Unmarshal(raw, &value)
	return value, err
}
func ApprovalBaseline(raw json.RawMessage, ops []CreationCanvasOp) (string, error) {
	value, err := decodeCanvasOperations(ops)
	if err != nil {
		return "", err
	}
	return creationApprovalBaseline(string(raw), value)
}
func ValidateCanvasDiff(repo RunTx, user string, run *model.CreationRun, before, after json.RawMessage, ops []CreationCanvasOp) error {
	old, err := creationDocument(string(before))
	if err != nil {
		return err
	}
	next, err := creationDocument(string(after))
	if err != nil {
		return err
	}
	value, err := decodeCanvasOperations(ops)
	if err != nil {
		return err
	}
	return validateCreationCanvasDiff(repo, user, run, old, next, value)
}
func ValidateResultMetadata(repo RunTx, user, run, node string, before, after json.RawMessage) error {
	var old, next map[string]any
	if err := json.Unmarshal(before, &old); err != nil {
		return err
	}
	if err := json.Unmarshal(after, &next); err != nil {
		return err
	}
	return validateCreationResultMetadata(repo, user, run, node, old, next)
}

func ValidateOperations(ops []CreationCanvasOp) error {
	value, err := decodeCanvasOperations(ops)
	if err != nil {
		return err
	}
	return validateCreationOps(value)
}
