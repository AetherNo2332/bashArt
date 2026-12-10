package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/canvas/agentadapter/runops"

	"yingce/backend/internal/handler"
	"yingce/backend/internal/service"
)

// SubmitCloudAgentDirectorPreview keeps handler.AgentApprovalPort satisfied now
// that the bootstrap Host no longer owns the director submission method.
func (a agentExecutionAdapter) SubmitCloudAgentDirectorPreview(userID, runID, requestID, resourceID, message string) error {
	if a.Host == nil {
		return runops.ErrUnavailable
	}
	return runops.SubmitDirectorOperation(a.Host.AgentCanvasDirector, userID, runID, requestID, resourceID, message)
}

// agentExecutionAdapter serializes legacy service values at the HTTP port boundary.
// Embedding retains the unchanged, strongly typed authorization and write ports.
type agentExecutionAdapter struct {
	*bootstrap.Host
}

var (
	_ handler.AgentConversationPort     = agentExecutionAdapter{}
	_ handler.AgentSettingsPort         = agentExecutionAdapter{}
	_ handler.AgentRunCreationPort      = agentExecutionAdapter{}
	_ handler.AgentRunControlPort       = agentExecutionAdapter{}
	_ handler.AgentRunStatePort         = agentExecutionAdapter{}
	_ handler.AgentApprovalPort         = agentExecutionAdapter{}
	_ handler.AgentEventStreamPort      = agentExecutionAdapter{}
	_ handler.AgentWorkerLeasePort      = agentExecutionAdapter{}
	_ handler.AgentWorkerRunPort        = agentExecutionAdapter{}
	_ handler.AgentWorkerCompactionPort = agentExecutionAdapter{}
	_ handler.AgentWorkerModelPort      = agentExecutionAdapter{}
	_ handler.AgentWorkerToolPort       = agentExecutionAdapter{}
)

func agentExecutionJSON[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("serialize Agent execution response: %w", err)
	}
	return raw, nil
}

func (a agentExecutionAdapter) ScopedCloudAgentConversations(userID string, selector service.AgentConversationSelector, before string, limit int) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.ScopedCloudAgentConversations(userID, selector, before, limit))
}

func (a agentExecutionAdapter) PendingCloudAgentDirectorPreviews(userID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PendingCloudAgentDirectorPreviews(userID))
}

func (a agentExecutionAdapter) CloudAgentConversationRuns(userID, conversationID, after string, limit int) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.CloudAgentConversationRuns(userID, conversationID, after, limit))
}

func (a agentExecutionAdapter) AgentSkillDefaultsForBusiness(userID, businessType, definitionID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.AgentSkillDefaultsForBusiness(userID, businessType, definitionID))
}

func (a agentExecutionAdapter) AgentCapabilities(userID string, scope service.AgentBusinessScope, definitionID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.AgentCapabilities(userID, scope, definitionID))
}

func (a agentExecutionAdapter) CloudAgentSkillUsage(userID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.CloudAgentSkillUsage(userID))
}

func (a agentExecutionAdapter) CreateCloudAgentRun(ctx context.Context, userID string, request service.CloudAgentRequest, parentID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.CreateCloudAgentRun(ctx, userID, request, parentID))
}

func (a agentExecutionAdapter) CloudAgentRun(userID, id string, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.CloudAgentRun(userID, id, options...))
}

func (a agentExecutionAdapter) CloudAgentRunIfChanged(userID, id string, revision int64, options ...service.CloudAgentRunViewOptions) (json.RawMessage, error) {
	value, err := a.Host.CloudAgentRunIfChanged(userID, id, revision, options...)
	if err != nil || value == nil {
		return nil, err
	}
	return agentExecutionJSON(value, nil)
}

func (a agentExecutionAdapter) ChangeCloudAgentPermission(userID, id, mode, requestID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.ChangeCloudAgentPermission(userID, id, mode, requestID))
}

func (a agentExecutionAdapter) UndoCloudAgentRun(userID, runID, reason string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.UndoCloudAgentRun(userID, runID, reason))
}

func (a agentExecutionAdapter) PiControl(userID, runID, owner string) (json.RawMessage, error) {
	return a.Host.PiControl(userID, runID, owner)
}

func (a agentExecutionAdapter) ClaimPiAgentForWorker(owner, userScope string) (json.RawMessage, error) {
	value, err := a.Host.ClaimPiAgentForWorker(owner, userScope)
	if err != nil || value == nil {
		return nil, err
	}
	return agentExecutionJSON(value, nil)
}

func (a agentExecutionAdapter) PiAgentSnapshot(userID, runID, owner string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiAgentSnapshot(userID, runID, owner))
}

func (a agentExecutionAdapter) PiSkillFile(userID, runID, owner string, request service.PiSkillFileRequest) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiSkillFile(userID, runID, owner, request))
}

func (a agentExecutionAdapter) PiCheckpointMessageOutcome(userID, runID, owner string, input service.PiMessageCheckpoint) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiCheckpointMessageOutcome(userID, runID, owner, input))
}

func (a agentExecutionAdapter) PiBeginContextCompaction(userID, runID, owner string, input service.PiContextCompactionStart) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiBeginContextCompaction(userID, runID, owner, input))
}

func (a agentExecutionAdapter) PiContextCompaction(userID, runID, owner, operationID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiContextCompaction(userID, runID, owner, operationID))
}

func (a agentExecutionAdapter) PiNativeContextCompactionModel(userID, runID, owner, operationID string, input service.PiNativeCompactionModelRequest) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiNativeContextCompactionModel(userID, runID, owner, operationID, input))
}

func (a agentExecutionAdapter) PiFinishNativeContextCompaction(userID, runID, owner, operationID string, input service.PiNativeCompactionComplete) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiFinishNativeContextCompaction(userID, runID, owner, operationID, input))
}

func (a agentExecutionAdapter) PiNoToolTurn(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiNoToolTurn(userID, runID, owner, taskID))
}

func decodeAgentModelRequest(raw json.RawMessage) (service.PiModelStepRequest, error) {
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

func (a agentExecutionAdapter) PiModelPreflight(userID, runID, owner string, raw json.RawMessage) (json.RawMessage, error) {
	request, err := decodeAgentModelRequest(raw)
	if err != nil {
		return nil, err
	}
	return agentExecutionJSON(a.Host.PiModelPreflight(userID, runID, owner, request))
}

func (a agentExecutionAdapter) PiModelStep(userID, runID, owner string, raw json.RawMessage) (json.RawMessage, error) {
	request, err := decodeAgentModelRequest(raw)
	if err != nil {
		return nil, err
	}
	return agentExecutionJSON(a.Host.PiModelStep(userID, runID, owner, request))
}

func (a agentExecutionAdapter) PiModelStepView(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiModelStepView(userID, runID, owner, taskID))
}

func (a agentExecutionAdapter) PiFailModelStepResult(userID, runID, owner, taskID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiFailModelStepResult(userID, runID, owner, taskID))
}

func (a agentExecutionAdapter) PiWorkerRecovery(userID, runID, owner string, input service.PiWorkerRecoveryRequest) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiWorkerRecovery(userID, runID, owner, input))
}

func (a agentExecutionAdapter) PiToolAdvanceAsync(userID, runID, owner, taskID, callID string) (json.RawMessage, error) {
	return agentExecutionJSON(a.Host.PiToolAdvanceAsync(userID, runID, owner, taskID, callID))
}
