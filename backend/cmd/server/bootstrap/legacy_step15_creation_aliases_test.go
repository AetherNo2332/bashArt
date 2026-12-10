package bootstrap

import (
	"context"
	"encoding/json"
	canvasapp "yingce/backend/internal/canvas/application"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CreationGuard = cpapp.CreationGuard
type CreationCanvasOp = cpapp.CreationCanvasOp
type CreationRunOutput = cpapp.CreationRunOutput
type CreationSubmissionOutput = cpapp.CreationSubmissionOutput
type CreationDetail = cpapp.CreationDetail
type CreationQuote = cpapp.CreationQuote
type CanvasStoryboardSplitRequest = canvasapp.StoryboardSplitRequest
type CanvasStoryboardSplitResult = canvasapp.StoryboardSplitResult
type CreationRequest struct {
	CreationGuard
	ClientKey            string             `json:"clientKey"`
	CanvasID             string             `json:"canvasId"`
	Revision             int64              `json:"revision"`
	ExpectedEpoch        int64              `json:"expectedEpoch"`
	State                map[string]any     `json:"state"`
	Status               string             `json:"status"`
	ProposalVersion      int64              `json:"proposalVersion"`
	Proposal             json.RawMessage    `json:"proposal"`
	Ops                  []CreationCanvasOp `json:"ops"`
	ItemKey              string             `json:"itemKey"`
	Request              CreateTaskRequest  `json:"request"`
	SubmissionIDs        []string           `json:"submissionIds"`
	SubmissionID         string             `json:"submissionId"`
	ExpectedSnapshotHash string             `json:"expectedSnapshotHash"`
	Document             json.RawMessage    `json:"document"`
}

func creationTestRequest(req CreationRequest) (cpapp.CreationRequest, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return cpapp.CreationRequest{}, err
	}
	var value cpapp.CreationRequest
	err = json.Unmarshal(raw, &value)
	value.Request.TraceID, value.Request.RequestID = req.Request.TraceID, req.Request.RequestID
	return value, err
}
func (s *Host) CreateCreationRun(user string, req CreationRequest) (*CreationDetail, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return s.CreationApplication.CreateCreationRun(user, value)
}
func (s *Host) ChangeCreationRun(user, id, action string, req CreationRequest) (map[string]any, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return creationTestMap(s.CreationApplication.ChangeCreationRun(user, id, action, value))
}
func (s *Host) PrepareCreationSubmission(user, id string, req CreationRequest) (*CreationSubmissionOutput, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return s.CreationApplication.PrepareCreationSubmission(user, id, value)
}
func (s *Host) RefreshCreationSubmission(user, id string, req CreationRequest) (*CreationSubmissionOutput, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return s.CreationApplication.RefreshCreationSubmission(user, id, value)
}
func (s *Host) ApproveCreationSubmissions(user, id string, req CreationRequest) (map[string]any, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return creationTestMap(s.CreationApplication.ApproveCreationSubmissions(user, id, value))
}
func (s *Host) ExecuteCreationSubmission(user, id string, req CreationRequest) (*model.Task, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return s.CreationApplication.ExecuteCreationSubmission(user, id, value)
}
func (s *Host) CreateRunCanvas(user, id string, req CreationRequest) (map[string]any, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return creationTestMap(s.CreationApplication.CreateRunCanvas(user, id, value))
}
func (s *Host) CommitCreationCanvas(user, id string, req CreationRequest) (map[string]any, error) {
	value, err := creationTestRequest(req)
	if err != nil {
		return nil, err
	}
	return creationTestMap(s.CreationApplication.CommitCreationCanvas(user, id, value))
}
func (s *Host) CreationCanvasSnapshot(user, id string) (map[string]any, error) {
	return creationTestMap(s.CreationApplication.CreationCanvasSnapshot(user, id))
}
func validateCreationSubmissionScope(run *model.CreationRun, version int64, req CreateTaskRequest) error {
	return cpapp.ValidateSubmissionScope(run, version, creationTestTask(req))
}
func creationApprovalBaseline(raw string, ops []CreationCanvasOp) (string, error) {
	return cpapp.ApprovalBaseline(json.RawMessage(raw), ops)
}
func validateCreationCanvasDiff(repo *repository.Repository, user string, run *model.CreationRun, before, after map[string]any, ops []CreationCanvasOp) error {
	var tx cpapp.RunTx
	if repo != nil {
		tx = legacyFixtureStep15CreationStore{repo, nil}
	}
	return cpapp.ValidateCanvasDiff(tx, user, run, creationTestRaw(before), creationTestRaw(after), ops)
}
func validateCreationResultMetadata(repo *repository.Repository, user, run, node string, before, after map[string]any) error {
	return cpapp.ValidateResultMetadata(legacyFixtureStep15CreationStore{repo, nil}, user, run, node, creationTestRaw(before), creationTestRaw(after))
}
func mergeCreationMaps(left, right map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range left {
		out[k] = v
	}
	for k, v := range right {
		out[k] = v
	}
	return out
}

var _ context.Context

var creationConflict = cpapp.CreationConflict
var creationHash = cpapp.CreationHash

var validateCreationOps = cpapp.ValidateOperations
