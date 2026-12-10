package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/service"
)

// agentTestExecutionAdapter serializes legacy service values at the HTTP port boundary.
// Embedding retains the unchanged, strongly typed authorization and write ports.
type agentTestExecutionAdapter struct {
	*bootstrap.Host
}

func (a agentTestExecutionAdapter) SubmitCloudAgentDirectorPreview(userID, runID, requestID, resourceID, message string) error {
	if a.Host == nil {
		return runops.ErrUnavailable
	}
	return runops.SubmitDirectorOperation(a.Host.AgentCanvasDirector, userID, runID, requestID, resourceID, message)
}

var (
	_ AgentConversationPort     = agentTestExecutionAdapter{}
	_ AgentSettingsPort         = agentTestExecutionAdapter{}
	_ AgentRunCreationPort      = agentTestExecutionAdapter{}
	_ AgentRunControlPort       = agentTestExecutionAdapter{}
	_ AgentRunStatePort         = agentTestExecutionAdapter{}
	_ AgentApprovalPort         = agentTestExecutionAdapter{}
	_ AgentEventStreamPort      = agentTestExecutionAdapter{}
	_ AgentWorkerLeasePort      = agentTestExecutionAdapter{}
	_ AgentWorkerRunPort        = agentTestExecutionAdapter{}
	_ AgentWorkerCompactionPort = agentTestExecutionAdapter{}
	_ AgentWorkerModelPort      = agentTestExecutionAdapter{}
	_ AgentWorkerToolPort       = agentTestExecutionAdapter{}
)

func agentTestExecutionJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("serialize Agent execution response: %w", err)
	}
	return raw, nil
}

func (a agentTestExecutionAdapter) ScopedCloudAgentConversations(userID string, selector service.AgentConversationSelector, before string, limit int) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.ScopedCloudAgentConversations(userID, selector, before, limit))
}

func (a agentTestExecutionAdapter) PendingCloudAgentDirectorPreviews(userID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PendingCloudAgentDirectorPreviews(userID))
}

func (a agentTestExecutionAdapter) CloudAgentConversationRuns(userID, conversationID, after string, limit int) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.CloudAgentConversationRuns(userID, conversationID, after, limit))
}

func (a agentTestExecutionAdapter) AgentSkillDefaultsForBusiness(userID, businessType, definitionID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.AgentSkillDefaultsForBusiness(userID, businessType, definitionID))
}

func (a agentTestExecutionAdapter) AgentCapabilities(userID string, scope service.AgentBusinessScope, definitionID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.AgentCapabilities(userID, scope, definitionID))
}

func (a agentTestExecutionAdapter) CloudAgentSkillUsage(userID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.CloudAgentSkillUsage(userID))
}

func (a agentTestExecutionAdapter) CreateCloudAgentRun(ctx context.Context, userID string, request service.CloudAgentRequest, parentID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.CreateCloudAgentRun(ctx, userID, request, parentID))
}

func (a agentTestExecutionAdapter) CloudAgentRun(userID, id string, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.CloudAgentRun(userID, id, options...))
}

func (a agentTestExecutionAdapter) CloudAgentRunIfChanged(userID, id string, revision int64, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	value, err := a.Host.CloudAgentRunIfChanged(userID, id, revision, options...)
	if err != nil || value == nil {
		return nil, err
	}
	return agentTestExecutionJSON(value, nil)
}

func (a agentTestExecutionAdapter) ChangeCloudAgentPermission(userID, id, mode, requestID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.ChangeCloudAgentPermission(userID, id, mode, requestID))
}

func (a agentTestExecutionAdapter) UndoCloudAgentRun(userID, runID, reason string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.UndoCloudAgentRun(userID, runID, reason))
}

func (a agentTestExecutionAdapter) PiControl(userID, runID, owner string) (json.RawMessage, error) {
	return a.Host.PiControl(userID, runID, owner)
}

func (a agentTestExecutionAdapter) ClaimPiAgentForWorker(owner, userScope string) (json.RawMessage, error) {
	value, err := a.Host.ClaimPiAgentForWorker(owner, userScope)
	if err != nil || value == nil {
		return nil, err
	}
	return agentTestExecutionJSON(value, nil)
}

func (a agentTestExecutionAdapter) PiAgentSnapshot(userID, runID, owner string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiAgentSnapshot(userID, runID, owner))
}

func (a agentTestExecutionAdapter) PiSkillFile(userID, runID, owner string, request service.PiSkillFileRequest) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiSkillFile(userID, runID, owner, request))
}

func (a agentTestExecutionAdapter) PiCheckpointMessageOutcome(userID, runID, owner string, input service.PiMessageCheckpoint) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiCheckpointMessageOutcome(userID, runID, owner, input))
}

func (a agentTestExecutionAdapter) PiBeginContextCompaction(userID, runID, owner string, input service.PiContextCompactionStart) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiBeginContextCompaction(userID, runID, owner, input))
}

func (a agentTestExecutionAdapter) PiContextCompaction(userID, runID, owner, operationID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiContextCompaction(userID, runID, owner, operationID))
}

func (a agentTestExecutionAdapter) PiNativeContextCompactionModel(userID, runID, owner, operationID string, input service.PiNativeCompactionModelRequest) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiNativeContextCompactionModel(userID, runID, owner, operationID, input))
}

func (a agentTestExecutionAdapter) PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input service.PiNativeCompactionComplete) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiFinishNativeContextCompaction(userID, runID, owner, operationID, input))
}

func (a agentTestExecutionAdapter) PiNoToolTurn(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiNoToolTurn(userID, runID, owner, taskID))
}

func decodeAgentTestModelRequest(raw json.RawMessage) (service.PiModelStepRequest, error) {
	var request service.PiModelStepRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, fmt.Errorf("decode Agent model request: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return request, fmt.Errorf("Agent model request must contain one JSON object")
	}
	return request, nil
}

func (a agentTestExecutionAdapter) PiModelPreflight(userID, runID, owner string, raw json.RawMessage) (json.RawMessage, error) {
	request, err := decodeAgentTestModelRequest(raw)
	if err != nil {
		return nil, err
	}
	return agentTestExecutionJSON(a.Host.PiModelPreflight(userID, runID, owner, request))
}

func (a agentTestExecutionAdapter) PiModelStep(userID, runID, owner string, raw json.RawMessage) (json.RawMessage, error) {
	request, err := decodeAgentTestModelRequest(raw)
	if err != nil {
		return nil, err
	}
	return agentTestExecutionJSON(a.Host.PiModelStep(userID, runID, owner, request))
}

func (a agentTestExecutionAdapter) PiModelStepView(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiModelStepView(userID, runID, owner, taskID))
}

func (a agentTestExecutionAdapter) PiFailModelStepResult(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiFailModelStepResult(userID, runID, owner, taskID))
}

func (a agentTestExecutionAdapter) PiWorkerRecovery(userID, runID, owner string, input service.PiWorkerRecoveryRequest) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiWorkerRecovery(userID, runID, owner, input))
}

func (a agentTestExecutionAdapter) PiToolAdvanceAsync(userID, runID, owner, taskID, callID string) (json.RawMessage, error) {
	return agentTestExecutionJSON(a.Host.PiToolAdvanceAsync(userID, runID, owner, taskID, callID))
}
